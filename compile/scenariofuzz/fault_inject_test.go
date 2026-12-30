//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

// Fault injection: injectFaults splits a program at random points of its
// root scope with guarded accesses (ir.TermAccess) to a readable page or
// to the inaccessible page after it. Each access's handler returns a hash
// of values live at the access and of the root Vars, so a native run that
// faults (through the test signal handler) and the interpreter, whose
// Options.Fault decides by address, return the same result only if the
// fault edge saw the state at the access.

import (
	"math/rand"
	"slices"

	"github.com/nyanjit/nyanjit/ir"
)

// faultSite is one injected access; atomic marks an atomic operation.
type faultSite struct {
	bytes         int
	write, atomic bool
	bad           bool
}

// faultInjector holds the program being rewritten and the page addresses.
type faultInjector struct {
	p           *ir.Program
	rng         *rand.Rand
	good, guard uint64
	sites       []faultSite
	// addressed marks, for the current injection, the values and Vars that
	// carry a frame-chosen address (addresses).
	addressed, addressedVars []bool
}

// faultFaults reports whether an access of bytes at address touches the
// guard page.
func faultFaults(address uint64, bytes int, guard uint64) bool {
	return address+uint64(bytes) > guard && address < guard+4096
}

// injectFaults returns a copy of p with up to n guarded accesses, and
// whether it injected any.
func injectFaults(p *ir.SealedProgram, rng *rand.Rand, n int, good, guard uint64) (*ir.Program, []faultSite, bool) {
	q := p.Clone()
	if q.Control == nil {
		q.Control = &ir.Control{Labels: []bool{true}, LabelScopes: []int{0}, Params: []int{0}, ParamBits: [][]uint8{nil},
			Steps: []ir.ControlStep{{IsLabel: true}, {Term: ir.TermReturn, End: len(q.Instructions), LeaveEnd: len(q.ScopeExits),
				Result: q.Result, ResultParts: q.ResultParts, Arity: faultArity(q), To: -1, Other: -1}}}
		q.Result, q.ResultParts = -1, nil
	}
	f := &faultInjector{p: q, rng: rng, good: good, guard: guard}
	returns := f.returnTypes()
	if returns == nil {
		return nil, nil, false
	}
	for range n {
		sites := f.candidates()
		if len(sites) == 0 {
			break
		}
		at := sites[rng.Intn(len(sites))]
		f.inject(at[0], at[1], returns)
	}
	return q, f.sites, len(f.sites) != 0
}

func faultArity(p *ir.Program) int {
	n := 0
	for i := range p.Instructions {
		if p.Instructions[i].Op == ir.OpParam {
			n++
		}
	}
	return n
}

// returnTypes returns the types of the first return's values, or nil when a
// handler could not return them.
func (f *faultInjector) returnTypes() []ir.Type {
	for _, s := range f.p.Control.Steps {
		if s.IsLabel || s.Term != ir.TermReturn {
			continue
		}
		ids := s.ResultParts
		if len(ids) == 0 {
			ids = []int{s.Result}
		}
		var types []ir.Type
		for _, id := range ids {
			t := f.p.Instructions[id].ValueType()
			if t.Kind != ir.ScalarKind || t.LaneBits > 64 && t != ir.Native() {
				return nil
			}
			types = append(types, t)
		}
		return types
	}
	return nil
}

// candidates lists the (step, position) pairs where an access may go:
// before an instruction of the step's segment, or at its end, after its
// label parameters and (in the entry) its parameters, not before an
// OpCallResult, and outside every scope.
func (f *faultInjector) candidates() [][2]int {
	p := f.p
	// A root Var is declared before the root scope's first terminator.
	declared := 0
	for _, v := range p.Variables {
		if v.Region == 0 && !v.Immutable {
			declared = max(declared, v.Declaration+len(v.Initial))
		}
	}
	var out [][2]int
	for i, s := range p.Control.Steps {
		if s.IsLabel {
			continue
		}
		first := s.Start
		for k := s.Start; k < s.End; k++ {
			if o := p.Instructions[k].Op; o == ir.OpLabelParam || o == ir.OpParam {
				first = k + 1
			}
		}
		first = max(first, declared)
		last := s.End
		if s.Term == ir.TermAccess {
			// The access stays its segment's last instruction.
			last--
		}
		for q := first; q <= last; q++ {
			if q < s.End && p.Instructions[q].Op == ir.OpCallResult || f.scoped(q) {
				continue
			}
			out = append(out, [2]int{i, q})
		}
	}
	return out
}

// scoped reports whether position q lies in a scope, from its Enter to its
// Position.
func (f *faultInjector) scoped(q int) bool {
	for _, x := range f.p.ScopeExits {
		if x.Enter <= q && q <= x.Position {
			return true
		}
	}
	return false
}

// usable reports whether value id may feed the handler's hash.
func (f *faultInjector) usable(id int) bool {
	ins := &f.p.Instructions[id]
	if f.addressed[id] || !ins.Op.ProducesValue() || ins.Op == ir.OpScopeEnter || ins.Op == ir.OpScopeLeave {
		return false
	}
	if (ins.Op == ir.OpCallC || ins.Op == ir.OpCallGo) && ins.Signature != nil && len(ins.Signature.Results) == 0 {
		return false
	}
	t := ins.ValueType()
	return t.Kind == ir.ScalarKind && (t.LaneBits <= 64 || t == ir.Native())
}

// addresses marks the values that carry an address the compiled frame
// chooses (a stack area's, the frame's or the return address) through
// arithmetic, Vars or label edges, and the Vars set from one. The
// interpreter's stack areas are host buffers, not the native frame, so a
// handler hash of such a value would compare two unrelated numbers. A load
// yields data, not its address; an address stored to memory and loaded back
// is not followed, and the scenario shapes store none.
func (f *faultInjector) addresses() {
	p := f.p
	marked := make([]bool, len(p.Instructions))
	vars := make([]bool, len(p.Variables))
	labels := make([]bool, len(p.Control.Labels))
	// heads[k] are the labels bound just before instruction k's segment.
	heads := make([][]int, len(p.Instructions))
	var bound []int
	for _, s := range p.Control.Steps {
		if s.IsLabel {
			bound = append(bound, s.Label)
			continue
		}
		for k := s.Start; k < s.End; k++ {
			heads[k] = bound
		}
		bound = nil
	}
	carries := func(ids []int) bool {
		for _, id := range ids {
			if id >= 0 && id < len(marked) && marked[id] {
				return true
			}
		}
		return false
	}
	var buffer [4]int
	for changed := true; changed; {
		changed = false
		mark := func(m *bool) {
			if !*m {
				*m, changed = true, true
			}
		}
		for v, decl := range p.Variables {
			if carries(decl.Initial) {
				mark(&vars[v])
			}
		}
		for k := range p.Instructions {
			ins := &p.Instructions[k]
			switch ins.Op {
			case ir.OpStackAddress, ir.OpFrameAddress, ir.OpReturnAddress:
				mark(&marked[k])
			case ir.OpGet:
				if vars[ins.Variable] {
					mark(&marked[k])
				}
			case ir.OpSet:
				if marked[ins.A] {
					mark(&vars[ins.Variable])
				}
			case ir.OpLabelParam:
				for _, l := range heads[k] {
					if labels[l] {
						mark(&marked[k])
					}
				}
			case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpVLoad, ir.OpAtomicLoad, ir.OpAtomicAdd, ir.OpAtomicAnd,
				ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
			default:
				if carries(ins.InputsInto(buffer[:0])) {
					mark(&marked[k])
				}
			}
		}
		for _, s := range p.Control.Steps {
			switch {
			case s.IsLabel:
			case s.Term == ir.TermSwitch:
				if carries(s.Args) {
					for _, l := range s.Cases {
						mark(&labels[l])
					}
				}
			case s.Term == ir.TermJump || s.Term == ir.TermBranch || s.Term == ir.TermAccess:
				if carries(s.Args) {
					mark(&labels[s.To])
				}
				if s.Term != ir.TermJump && carries(s.OtherArgs) {
					mark(&labels[s.Other])
				}
			}
		}
	}
	f.addressed, f.addressedVars = marked, vars
}

// inject inserts an access at position q of step's segment.
func (f *faultInjector) inject(step, q int, returns []ir.Type) {
	p := f.p
	f.addresses()
	seg := p.Control.Steps[step]
	// Values for the handler: entry parameters, values of the segment
	// before q, root Vars declared in the entry segment or before q here.
	entry := -1
	for i, s := range p.Control.Steps {
		if !s.IsLabel {
			entry = i
			break
		}
	}
	var pool []int
	for k := p.Control.Steps[entry].Start; k < p.Control.Steps[entry].End; k++ {
		if p.Instructions[k].Op == ir.OpParam && f.usable(k) {
			pool = append(pool, k)
		}
	}
	for k := seg.Start; k < q; k++ {
		if f.usable(k) {
			pool = append(pool, k)
		}
	}
	var vars []int
	for v, decl := range p.Variables {
		if f.addressedVars[v] || decl.Immutable || decl.Region != 0 || decl.Type.Kind != ir.ScalarKind || decl.Type.LaneBits > 64 && decl.Type != ir.Native() {
			continue
		}
		if d := decl.Declaration; d >= p.Control.Steps[entry].Start && d < p.Control.Steps[entry].End && (step != entry || d < q) || d >= seg.Start && d < q {
			vars = append(vars, v)
		}
	}
	f.rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	if len(pool) > 8 {
		pool = pool[:8]
	}
	// The access: its width, kind and address.
	bytes := []int{1, 2, 4, 8}[f.rng.Intn(4)]
	write := f.rng.Intn(3) == 0
	bad := f.rng.Intn(2) == 0
	address := f.good + uint64(f.rng.Intn(4096/8-1)*8)
	if bad {
		address = f.guard + uint64(f.rng.Intn(64)*8)
		if bytes <= 4 && bytes > 1 && !write && f.rng.Intn(2) == 0 {
			// A narrow load across into the guard page.
			address = f.guard - 1
		}
	} else if bytes < 8 {
		address += uint64(f.rng.Intn(8 - bytes + 1))
	}
	f.sites = append(f.sites, faultSite{bytes: bytes, write: write, bad: bad})
	code := []ir.Instruction{{Op: ir.OpConst, Bits: ir.NativeWidth, Imm: address}}
	load := map[int]ir.Opcode{1: ir.OpLoad8, 2: ir.OpLoad16, 4: ir.OpLoad32, 8: ir.OpLoad64}[bytes]
	store := map[int]ir.Opcode{1: ir.OpStore8, 2: ir.OpStore16, 4: ir.OpStore32, 8: ir.OpStore64}[bytes]
	// An aligned access is sometimes an atomic operation: a load in
	// either order, or one that stores (compare-and-swap included).
	order := uint64(ir.MemoryOrderSequential)
	if address%uint64(bytes) == 0 && f.rng.Intn(3) == 0 {
		if write {
			store = []ir.Opcode{ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap}[f.rng.Intn(7)]
			if store == ir.OpAtomicStore && f.rng.Intn(2) == 0 {
				order = uint64(ir.MemoryOrderRelease)
			}
		} else {
			load = ir.OpAtomicLoad
			if f.rng.Intn(2) == 0 {
				order = uint64(ir.MemoryOrderAcquire)
			}
		}
	}
	if write {
		if len(pool) != 0 {
			code = append(code, ir.Instruction{Op: ir.OpCastUnsigned, A: f.shift(pool[0], q, 0), Bits: uint8(8 * bytes)})
		} else {
			code = append(code, ir.Instruction{Op: ir.OpConst, Bits: uint8(8 * bytes), Imm: 0x5a})
		}
		access := ir.Instruction{Op: store, A: q, B: q + 1, Bits: uint8(8 * bytes), Imm: order}
		if store == ir.OpAtomicCompareSwap {
			code = append(code, ir.Instruction{Op: ir.OpConst, Bits: uint8(8 * bytes), Imm: 0xa5})
			access.C = q + 2
		}
		code = append(code, access)
	} else {
		code = append(code, ir.Instruction{Op: load, A: q, Bits: uint8(8 * bytes), Imm: order})
	}
	f.sites[len(f.sites)-1].atomic = code[len(code)-1].Op >= ir.OpAtomicLoad && code[len(code)-1].Op <= ir.OpAtomicCompareSwap
	k := len(code)
	f.renumber(step, q, k)
	p.Instructions = slices.Insert(p.Instructions, q, code...)
	// The split: the access's block keeps the labels and the leaves before
	// q, the continuation the rest and the terminator.
	labels := len(p.Control.Labels)
	cont, handler := labels, labels+1
	p.Control.Labels = append(p.Control.Labels, true, true)
	p.Control.LabelScopes = append(p.Control.LabelScopes, 0, 0)
	p.Control.Params = append(p.Control.Params, 0, 0)
	p.Control.ParamBits = append(p.Control.ParamBits, nil, nil)
	if p.Control.ParamTypes != nil {
		p.Control.ParamTypes = append(p.Control.ParamTypes, nil, nil)
	}
	s := p.Control.Steps[step]
	leave := s.LeaveStart
	for leave < s.LeaveEnd && p.ScopeExits[leave].Position < q {
		leave++
	}
	head := ir.ControlStep{Term: ir.TermAccess, Start: s.Start, End: q + k, LeaveStart: s.LeaveStart, LeaveEnd: leave, Arity: s.Arity, To: cont, Other: handler, Result: -1}
	tail := s
	tail.Start, tail.LeaveStart, tail.Arity = q+k, leave, 0
	steps := append([]ir.ControlStep(nil), p.Control.Steps[:step]...)
	steps = append(steps, head, ir.ControlStep{IsLabel: true, Label: cont}, tail)
	steps = append(steps, p.Control.Steps[step+1:]...)
	// The handler, at the end: a hash of the pool and the Vars, returned
	// at the return's widths.
	start := len(p.Instructions)
	add := func(ins ir.Instruction) int {
		p.Instructions = append(p.Instructions, ins)
		return len(p.Instructions) - 1
	}
	h := add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(0x1000 + len(f.sites))})
	mix := func(v int) {
		w := add(ir.Instruction{Op: ir.OpCastUnsigned, A: v, Bits: 64})
		m := add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 0x9e3779b97f4a7c15})
		h = add(ir.Instruction{Op: ir.OpAdd, A: add(ir.Instruction{Op: ir.OpMul, A: h, B: m, Bits: 64}), B: w, Bits: 64})
	}
	for _, v := range pool {
		mix(f.shift(v, q, k))
	}
	for _, v := range vars {
		decl := p.Variables[v]
		mix(add(ir.Instruction{Op: ir.OpGet, Variable: v, Bits: decl.Type.LaneBits, Type: decl.Type}))
	}
	var parts []int
	for _, t := range returns {
		parts = append(parts, add(ir.Instruction{Op: ir.OpCastUnsigned, A: h, Bits: t.LaneBits}))
	}
	ret := ir.ControlStep{Term: ir.TermReturn, Start: start, End: len(p.Instructions), LeaveStart: len(p.ScopeExits), LeaveEnd: len(p.ScopeExits), Result: parts[0], To: -1, Other: -1}
	if len(parts) > 1 {
		ret.ResultParts = parts
	}
	steps = append(steps, ir.ControlStep{IsLabel: true, Label: handler}, ret)
	p.Control.Steps = steps
}

// shift renumbers value id for k instructions inserted at q.
func (f *faultInjector) shift(id, q, k int) int {
	if id >= q {
		return id + k
	}
	return id
}

// renumber shifts every reference at or past q by k, for k instructions
// inserted at q in step's segment.
func (f *faultInjector) renumber(step, q, k int) {
	p := f.p
	s := func(id *int) {
		if *id >= q {
			*id += k
		}
	}
	all := func(ids []int) {
		for i := range ids {
			s(&ids[i])
		}
	}
	var buffer [4]int
	for i := range p.Instructions {
		ins := &p.Instructions[i]
		switch ins.Op {
		case ir.OpIntrinsic, ir.OpSyscall, ir.OpCallC, ir.OpCallGo, ir.OpCheckpointStart, ir.OpScopeEnter, ir.OpScopeLeave:
			all(ins.Args)
			continue
		}
		switch len(ins.InputsInto(buffer[:0])) {
		case 3:
			s(&ins.C)
			fallthrough
		case 2:
			s(&ins.B)
			fallthrough
		case 1:
			s(&ins.A)
		}
	}
	for i := range p.Variables {
		s(&p.Variables[i].Declaration)
		all(p.Variables[i].Initial)
	}
	for i := range p.ScopeExits {
		x := &p.ScopeExits[i]
		s(&x.Enter)
		s(&x.Position)
		all(x.Hidden)
		all(x.Exports)
	}
	seen := map[*ir.PredicateExpr]bool{}
	var walk func(n *ir.PredicateExpr)
	walk = func(n *ir.PredicateExpr) {
		if n == nil || seen[n] {
			return
		}
		seen[n] = true
		if n.Kind == ir.PredicateCompare {
			s(&n.Value)
			if n.WithValue {
				s(&n.Other)
			}
			if n.HasAnchor {
				s(&n.Anchor)
			}
		}
		walk(n.Left)
		walk(n.Right)
	}
	for i := range p.Control.Steps {
		st := &p.Control.Steps[i]
		if st.IsLabel {
			continue
		}
		switch {
		case i == step:
			st.End += k
		case i > step:
			st.Start += k
			st.End += k
		}
		if st.Result >= 0 && (st.Term == ir.TermReturn || st.Term == ir.TermBranch) {
			s(&st.Result)
		}
		all(st.ResultParts)
		all(st.Values)
		all(st.Args)
		all(st.OtherArgs)
		if st.Term == ir.TermSwitch {
			s(&st.Selector)
		}
		walk(st.Predicate)
	}
}
