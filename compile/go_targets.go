package compile

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// goTargetSource exposes just the values that can preserve a fixed set of
// Go entries. Both adapters read validated, unoptimized records: arithmetic,
// loads, parameters and label parameters deliberately have no provenance.
type goTargetSource interface {
	targetValue(int) goTargetValue
	targetVariable(int, []int) ([]int, bool)
}

type goTargetValue struct {
	op     ir.Opcode
	bits   uint8
	a, b   int
	target execution.GoCallTarget
}

type goTargetProof struct {
	source goTargetSource
	// pointerBits is the target's pointer width: a cast to it or wider
	// keeps a target address.
	pointerBits uint8
	values      map[int]bool
	variables   map[int]bool
	seen        map[execution.GoCallTarget]bool
	targets     []execution.GoCallTarget
	work        []int
}

// add visits each nonconstant value and Var once across all call sites.
// Mutable Vars include their initializer and every assignment, even ones
// after this call or in unreachable code. Their validated initializer always
// precedes the declaration, so cycles through loop assignments cannot hide
// an uninitialized or dynamic target. Bind validates every collected entry.
func (p *goTargetProof) add(root int) error {
	p.work = append(p.work[:0], root)
	for len(p.work) != 0 {
		n := len(p.work) - 1
		id := p.work[n]
		p.work = p.work[:n]
		v := p.source.targetValue(id)
		if v.op == ir.OpConst {
			if p.seen == nil {
				p.seen = make(map[execution.GoCallTarget]bool)
			}
			if !p.seen[v.target] {
				p.seen[v.target] = true
				p.targets = append(p.targets, v.target)
			}
			continue
		}
		if p.values[id] {
			continue
		}
		if p.values == nil {
			p.values = make(map[int]bool)
		}
		p.values[id] = true
		switch v.op {
		case ir.OpCastUnsigned:
			if v.bits >= p.pointerBits {
				p.work = append(p.work, v.a)
				continue
			}
		case ir.OpSelect:
			// Both alternatives must be fixed, regardless of the condition.
			p.work = append(p.work, v.b, v.a)
			continue
		case ir.OpGet:
			if p.variables[v.a] {
				continue
			}
			var ok bool
			p.work, ok = p.source.targetVariable(v.a, p.work)
			if ok {
				if p.variables == nil {
					p.variables = make(map[int]bool)
				}
				p.variables[v.a] = true
				continue
			}
		}
		return fmt.Errorf("CallGo target value %d (%s) requires a fixed set of Go function constants or symbols; dynamic targets are forbidden: %w", id, v.op, ErrInvalidFunction)
	}
	return nil
}

type irGoTargetSource struct {
	program *ir.Program
	writes  [][]int
}

func (s *irGoTargetSource) targetValue(id int) goTargetValue {
	if id < 0 || id >= len(s.program.Instructions) {
		return goTargetValue{op: ir.OpParam}
	}
	i := &s.program.Instructions[id]
	v := goTargetValue{op: i.Op, bits: selectedInstructionBits(*i), a: i.A, b: i.B}
	switch i.Op {
	case ir.OpConst:
		v.target = execution.GoCallTarget{Address: i.Imm, Symbol: i.Symbol}
	case ir.OpSelect:
		v.a, v.b = i.B, i.C
	case ir.OpGet:
		if i.Variable < 0 || i.Variable >= len(s.program.Variables) || s.program.Variables[i.Variable].Declaration >= id {
			return goTargetValue{op: ir.OpParam}
		}
		v.a = i.Variable
	}
	return v
}

func (s *irGoTargetSource) targetVariable(id int, work []int) ([]int, bool) {
	if id < 0 || id >= len(s.program.Variables) {
		return work, false
	}
	v := &s.program.Variables[id]
	if v.Type.Kind != ir.ScalarKind || v.Type.Lanes != 1 || len(v.Initial) != 1 || v.Initial[0] < 0 || v.Initial[0] >= v.Declaration {
		return work, false
	}
	if !v.Immutable && s.writes == nil {
		s.writes = make([][]int, len(s.program.Variables))
		for _, ins := range s.program.Instructions {
			if ins.Op == ir.OpSet {
				if ins.Variable < 0 || ins.Variable >= len(s.writes) {
					return work, false
				}
				s.writes[ins.Variable] = append(s.writes[ins.Variable], ins.A)
			}
		}
	}
	if !v.Immutable {
		work = append(work, s.writes[id]...)
	}
	return append(work, v.Initial[0]), true
}

func callableGoTargets(b *loweringInput, pointerBits uint8) ([]execution.GoCallTarget, [][][]uint64, error) {
	// Prove the bound, validated source before promotion/threading replace
	// snapshots with label parameters. The finite-entry property survives
	// those semantics-preserving rewrites; their incidental SSA shape does not.
	source := b.origin
	if source == nil {
		source = b.source
	}
	if source == nil {
		return nil, nil, ErrInvalidFunction
	}
	var sites []goCallSite
	for i := range source.Instructions {
		if ins := &source.Instructions[i]; ins.Op == ir.OpCallGo {
			sig := effectiveCallSignature(ins, func(id int) uint8 { return instructionBits(source.Instructions[id]) })
			sites = append(sites, goCallSite{target: ins.Args[0], signature: goCallSignature(sig)})
		}
	}
	if len(sites) == 0 {
		return nil, nil, nil
	}
	return proveGoCallTargets(&irGoTargetSource{program: source}, sites, pointerBits)
}

// goCallSite is one OpCallGo: its target operand and its signature.
type goCallSite struct {
	target    int
	signature []uint64
}

// effectiveCallSignature returns the Signature of OpCallC or OpCallGo ins:
// its own, or for none WordUnsigned arguments of their widths (width gives a
// value's) and one WordUnsigned result of the call's width.
func effectiveCallSignature(ins *ir.Instruction, width func(int) uint8) abi.Signature {
	if ins.Signature != nil {
		return *ins.Signature
	}
	sig := abi.Signature{Params: make([]abi.Word, len(ins.Args)-1), Results: []abi.Word{{Bits: instructionBits(*ins)}}}
	for k, id := range ins.Args[1:] {
		sig.Params[k] = abi.Word{Bits: width(id)}
	}
	return sig
}

// goCallSignature encodes a Go call's Signature as Bind compares it with a
// generated callee's, exactly as backend/execution's callSignature does,
// which this must match: a header word with the parameter and result word
// counts (bits 0-7 and 8-15; bit 16, a callee's pointer parameter live
// across a call, is never set for a call), then four bits per word, the
// parameters and then the results, sixteen to a uint64: the kind in the low
// two bits and the width (8, 16, 32, 64 bits as 0-3) above them.
func goCallSignature(sig abi.Signature) []uint64 {
	n := len(sig.Params) + len(sig.Results)
	encoded := make([]uint64, 1+(n+15)/16)
	encoded[0] = uint64(len(sig.Params))&0xff | uint64(len(sig.Results))&0xff<<8
	k := 0
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			width := uint64(0)
			switch w.Bits {
			case 16:
				width = 1
			case 32:
				width = 2
			case 64:
				width = 3
			}
			encoded[1+k/16] |= (uint64(w.Kind)&3 | width<<2) << (4 * (k % 16))
			k++
		}
	}
	return encoded
}

// callArgumentWords is the native words an argument of bits takes on a
// target with registers of registerBits: two for a 64-bit value on 386.
func callArgumentWords(registerBits, bits uint8) int {
	if registerBits == 32 && bits > 32 {
		return 2
	}
	return 1
}

// proveGoCallTargets proves the targets of sites, on a target with
// pointerBits, and returns them with, for
// each, the signatures of the calls that may reach it, which Bind checks
// against a generated target's (goCallSignatureBindings). When every site
// has one signature, one proof serves them all.
func proveGoCallTargets(source goTargetSource, sites []goCallSite, pointerBits uint8) ([]execution.GoCallTarget, [][][]uint64, error) {
	uniform := true
	for _, site := range sites {
		uniform = uniform && slices.Equal(site.signature, sites[0].signature)
	}
	if uniform {
		proof := goTargetProof{source: source, pointerBits: pointerBits}
		for _, site := range sites {
			if err := proof.add(site.target); err != nil {
				return nil, nil, err
			}
		}
		signatures := make([][][]uint64, len(proof.targets))
		for k := range signatures {
			signatures[k] = [][]uint64{sites[0].signature}
		}
		return proof.targets, signatures, nil
	}
	var targets []execution.GoCallTarget
	var signatures [][][]uint64
	index := make(map[execution.GoCallTarget]int)
	for _, site := range sites {
		proof := goTargetProof{source: source, pointerBits: pointerBits}
		if err := proof.add(site.target); err != nil {
			return nil, nil, err
		}
		for _, target := range proof.targets {
			k, ok := index[target]
			if !ok {
				k = len(targets)
				index[target] = k
				targets = append(targets, target)
				signatures = append(signatures, nil)
			}
			if !slices.ContainsFunc(signatures[k], func(s []uint64) bool { return slices.Equal(s, site.signature) }) {
				signatures[k] = append(signatures[k], site.signature)
			}
		}
	}
	return targets, signatures, nil
}

// goCallSignaturePrefix begins the bindings by which the symbol resolver
// gives Bind the signatures of the calls to each GoCallTarget (see
// backend/execution's takeCallSignatures, which this must match):
// prefix + "<k>.<n>.<w>" is word w of the n-th signature of the k-th
// target, and prefix + "live" marks an entry whose WordPointer parameter is
// live across a call (goCallPointerLive there).
const goCallSignaturePrefix = "nyanjit.gocall."

// goCallSignatureBindings returns resolve with the signatures, and the mark
// of a pointer parameter live across a call, added to the bindings it
// returns.
func goCallSignatureBindings(resolve execution.SymbolResolver, signatures [][][]uint64, pointerLive bool) execution.SymbolResolver {
	if len(signatures) == 0 && !pointerLive {
		return resolve
	}
	return func(relocations []machine.Relocation, bindings map[string]uint64) (map[string]uint64, error) {
		resolved, err := resolve(relocations, bindings)
		if err != nil {
			return nil, err
		}
		out := make(map[string]uint64, len(resolved)+len(signatures))
		for name, value := range resolved {
			out[name] = value
		}
		for k, list := range signatures {
			for n, signature := range list {
				for w, word := range signature {
					out[goCallSignaturePrefix+strconv.Itoa(k)+"."+strconv.Itoa(n)+"."+strconv.Itoa(w)] = word
				}
			}
		}
		if pointerLive {
			out[goCallSignaturePrefix+"live"] = 1
		}
		return out, nil
	}
}

type baselineGoTargetSource struct {
	engine *baselineEngine
	writes [][]int
}

func (s *baselineGoTargetSource) targetValue(id int) goTargetValue {
	e := s.engine
	if id < 0 || id >= len(e.recs) {
		return goTargetValue{op: ir.OpParam}
	}
	r := &e.recs[id]
	v := goTargetValue{op: r.op, bits: r.bits, a: int(r.a), b: int(r.b)}
	switch r.op {
	case ir.OpConst:
		if r.ord == bFoldedConst {
			// The result of a cast or extension, not a bound constant.
			return goTargetValue{op: ir.OpParam}
		}
		v.target = execution.GoCallTarget{Address: r.imm}
		if r.fl&rfSymbol != 0 {
			v.target = execution.GoCallTarget{Symbol: e.symbols[r.imm]}
		}
	case ir.OpSelect:
		v.a, v.b = int(r.b), int(r.c)
	case ir.OpGet:
		if int(r.x) >= len(e.vars) || int(e.vars[r.x].decl) >= id {
			return goTargetValue{op: ir.OpParam}
		}
		v.a = int(r.x)
	}
	return v
}

func (s *baselineGoTargetSource) targetVariable(id int, work []int) ([]int, bool) {
	e := s.engine
	if id < 0 || id >= len(e.vars) || e.vars[id].parts != 1 || int(e.vars[id].initial[0]) >= int(e.vars[id].decl) {
		return work, false
	}
	v := &e.vars[id]
	if !v.immutable && s.writes == nil {
		s.writes = make([][]int, len(e.vars))
		for _, r := range e.recs {
			if r.op == ir.OpSet {
				if int(r.x) >= len(s.writes) {
					return work, false
				}
				s.writes[r.x] = append(s.writes[r.x], int(r.a))
			}
		}
	}
	if !v.immutable {
		work = append(work, s.writes[id]...)
	}
	return append(work, int(v.initial[0])), true
}
