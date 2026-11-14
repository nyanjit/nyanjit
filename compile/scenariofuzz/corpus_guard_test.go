package scenariofuzz

import (
	"fmt"
	"math"

	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

type corpusRange struct{ start, end uint64 }

type corpusGuardSite struct {
	kind   byte
	bytes  int
	atomic bool
	offset int
	edge   int
	index  int
}

// runCorpusReference checks a private interpreter-only clone. Every memory
// access is immediately preceded by a callback that validates its complete
// range. Native compilation still receives the original captured program.
// The callback state belongs to this invocation, including interpreter-owned
// stack regions, so an ordinary Options.Call may re-enter irinterp.Run.
func runCorpusReference(program *ir.Program, args []uint64, options *irinterp.Options, regions []corpusRange) (irinterp.Result, error) {
	if _, err := ir.Seal(program); err != nil {
		return irinterp.Result{}, err
	}
	p := program.Clone()
	old := p.Instructions
	const target = uint64(0xffffffffffefff00)
	code := []ir.Instruction{{Op: ir.OpConst, Bits: 64, Imm: target}}
	sites := map[int]corpusGuardSite{}
	appendGuard := func(site corpusGuardSite, operands ...int) {
		sites[len(code)] = site
		code = append(code, ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: append([]int{0}, operands...)})
	}
	for i, area := range p.StackAreas {
		address := len(code)
		code = append(code, ir.Instruction{Op: ir.OpStackAddress, Bits: 64, Imm: uint64(i)})
		appendGuard(corpusGuardSite{kind: 's', bytes: area.Bytes}, address)
	}
	prefix := len(code)
	ids := make([]int, len(old))
	original := map[int]int{}
	remap := func(id int) int { return ids[id] }
	process := func(start, end, edge int) {
		// Builder scope-entry jumps must still end immediately after
		// ScopeEnter, before any inner Var declaration. Charge that pure
		// final instruction and its edge just before entering the scope.
		entryEnd := end > start && old[end-1].Op == ir.OpScopeEnter
		for i := start; i < end; i++ {
			if entryEnd && i == end-1 {
				appendGuard(corpusGuardSite{kind: 'e', offset: end - start, edge: edge})
			}
			ins := old[i].Clone()
			// Probe Inputs rather than duplicating the IR's operand-field table.
			probe := ins
			probe.A, probe.B, probe.C, probe.Args = -1, -2, -3, []int{-4}
			for _, field := range probe.Inputs() {
				switch field {
				case -1:
					ins.A = remap(ins.A)
				case -2:
					ins.B = remap(ins.B)
				case -3:
					ins.C = remap(ins.C)
				case -4:
					for n, id := range ins.Args {
						ins.Args[n] = remap(id)
					}
				}
			}
			if size, atomic := corpusMemorySize(ins); size != 0 {
				appendGuard(corpusGuardSite{kind: 'm', bytes: size, atomic: atomic, offset: i - start + 1, index: i}, ins.A)
			} else if ins.Op == ir.OpCallC || ins.Op == ir.OpCallGo || ins.Op == ir.OpSyscall {
				appendGuard(corpusGuardSite{kind: 'c', offset: i - start + 1, index: i})
			}
			ids[i] = len(code)
			original[len(code)] = i
			code = append(code, ins)
		}
		if !entryEnd {
			appendGuard(corpusGuardSite{kind: 'e', offset: end - start, edge: edge})
		}
	}
	if p.Control == nil {
		process(0, len(old), 0)
	} else {
		first := true
		for i := range p.Control.Steps {
			step := &p.Control.Steps[i]
			if step.IsLabel {
				continue
			}
			start := len(code)
			if first {
				start, first = 0, false
			}
			edge := 1
			if step.Term == ir.TermReturn || step.Term == ir.TermTailCall {
				edge = 0
			}
			process(step.Start, step.End, edge)
			step.Start, step.End = start, len(code)
		}
	}
	p.Instructions = code
	remapAll := func(values []int) {
		for i, id := range values {
			values[i] = remap(id)
		}
	}
	for i := range p.Variables {
		v := &p.Variables[i]
		v.Declaration = remap(v.Declaration)
		remapAll(v.Initial)
	}
	for i := range p.ScopeExits {
		s := &p.ScopeExits[i]
		s.Enter, s.Position = remap(s.Enter), remap(s.Position-1)+1
		remapAll(s.Hidden)
		remapAll(s.Exports)
	}
	if p.Result >= 0 {
		p.Result = remap(p.Result)
	}
	remapAll(p.ResultParts)
	if p.Control != nil {
		seen := map[*ir.PredicateExpr]bool{}
		var predicates []*ir.PredicateExpr
		for i := range p.Control.Steps {
			s := &p.Control.Steps[i]
			remapAll(s.Args)
			remapAll(s.OtherArgs)
			remapAll(s.Values)
			remapAll(s.ResultParts)
			if (s.Term == ir.TermReturn || s.Term == ir.TermBranch) && !s.IsLabel {
				s.Result = remap(s.Result)
			}
			if s.Term == ir.TermSwitch {
				s.Selector = remap(s.Selector)
			}
			if s.Predicate != nil {
				predicates = append(predicates, s.Predicate)
			}
		}
		for len(predicates) != 0 {
			n := predicates[len(predicates)-1]
			predicates = predicates[:len(predicates)-1]
			if n == nil || seen[n] {
				continue
			}
			seen[n] = true
			if n.Kind == ir.PredicateCompare {
				n.Value = remap(n.Value)
				if n.WithValue {
					n.Other = remap(n.Other)
				}
				if n.HasAnchor {
					n.Anchor = remap(n.Anchor)
				}
			}
			predicates = append(predicates, n.Left, n.Right)
		}
	}
	sealed, err := ir.Seal(p)
	if err != nil {
		return irinterp.Result{}, fmt.Errorf("corpus guard rewrite: %w", err)
	}
	var opts irinterp.Options
	if options != nil {
		opts = *options
	}
	limit := opts.MaxSteps
	if limit == 0 {
		limit = irinterp.DefaultMaxSteps
	}
	// End-of-segment checkpoints charge original instructions and edges.
	// Access/call checkpoints enforce that budget before external effects.
	// The interpreter's own bound also covers the injected callback work.
	if limit > (math.MaxInt-prefix-16)/4 {
		return irinterp.Result{}, fmt.Errorf("corpus guard step budget is too large")
	}
	opts.MaxSteps = limit*4 + prefix + 16
	consumed := 0
	ranges := append([]corpusRange(nil), regions...)
	contains := func(address uint64, size int) bool {
		for _, region := range ranges {
			if size >= 0 && address >= region.start && address <= region.end && uint64(size) <= region.end-address {
				return true
			}
		}
		return false
	}
	call := opts.Call
	opts.Call = func(c irinterp.Call) (uint64, error) {
		if site, ok := sites[c.Index]; ok {
			if c.Target != target {
				return 0, fmt.Errorf("corpus guard callback identity changed")
			}
			if site.kind == 's' {
				address := c.Args[0]
				if uint64(site.bytes) > ^uint64(0)-address {
					return 0, fmt.Errorf("corpus memory stack range overflow")
				}
				ranges = append(ranges, corpusRange{address, address + uint64(site.bytes)})
				return address, nil
			}
			if consumed+site.offset > limit {
				return 0, irinterp.ErrStepLimit
			}
			if site.kind == 'e' {
				consumed += site.offset + site.edge
				if consumed > limit {
					return 0, irinterp.ErrStepLimit
				}
			}
			if site.kind == 'm' {
				address := c.Args[0]
				if !contains(address, site.bytes) || site.atomic && site.bytes < 8 && !contains(address&^3, 4) {
					return 0, fmt.Errorf("corpus memory at instruction%d address%#x size%d is outside supplied world", site.index, address, site.bytes)
				}
			}
			return 0, nil
		}
		if call == nil {
			return 0, fmt.Errorf("corpus guard has no callee for %#x", c.Target)
		}
		if i, ok := original[c.Index]; ok {
			c.Index = i
		}
		return call(c)
	}
	return irinterp.Run(sealed, args, &opts)
}

func corpusMemorySize(ins ir.Instruction) (int, bool) {
	switch ins.Op {
	case ir.OpLoad8, ir.OpStore8:
		return 1, false
	case ir.OpLoad16, ir.OpStore16:
		return 2, false
	case ir.OpLoad32, ir.OpStore32:
		return 4, false
	case ir.OpLoad64, ir.OpStore64:
		return 8, false
	case ir.OpVLoad, ir.OpVStore:
		t := ins.ValueType()
		return int(t.Lanes) * int(t.LaneBits) / 8, false
	case ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
		bits := ins.Bits
		if bits == 0 {
			bits = 64
		}
		return int(bits / 8), true
	}
	return 0, false
}
