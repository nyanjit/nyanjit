package compile_test

import (
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irconform"
	"github.com/nyanjit/nyanjit/ir"
)

// checkedStream feeds segs, copied, to a TierBaseline Stream for target
// with Func.CheckSegments and returns its error, or a panic as one.
func checkedStream(target compile.Target, f compile.Func, segs []ir.Segment, check bool) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	f.CheckSegments = check
	s, err := compile.NewStream(target, f)
	if err != nil {
		return err
	}
	for i := range segs {
		seg := copySegment(&segs[i])
		if err := s.Segment(&seg); err != nil {
			return err
		}
	}
	_, err = s.Unit()
	return err
}

// checkAgainstSeal reports how a TierBaseline Stream with CheckSegments
// fed segs disagrees with sealing their concatenation, or nil.
func checkAgainstSeal(target compile.Target, f compile.Func, segs []ir.Segment) error {
	// Sealing and resolving at the target's pointer width: a native
	// constant beyond 32 bits is valid IR but invalid for 386.
	pointerBits := uint8(64)
	if target.Architecture() == "386" {
		pointerBits = 32
	}
	sealed := compile.SealSegmentsAt(copySegments(segs), pointerBits)
	got := checkedStream(target, f, segs, true)
	var bad string
	switch {
	case got != nil && strings.HasPrefix(got.Error(), "panic"):
		bad = "panics"
	case sealed != nil && got == nil:
		bad = "accepts what sealing rejects"
	case sealed != nil && !errors.Is(got, compile.ErrInvalidFunction) && !errors.Is(got, compile.ErrUnsupported) && !errors.Is(got, compile.ErrBackendLimit):
		bad = "rejects with an unexpected error"
	case sealed == nil && errors.Is(got, compile.ErrInvalidFunction):
		bad = "rejects what sealing accepts"
	default:
		return nil
	}
	return fmt.Errorf("the Stream %s: %v (sealing: %v)", bad, got, sealed)
}

// TestStreamCheckSegmentsCaptures points each capture of the scalar stream
// corpus programs, and its scope entry's Args, at every earlier value:
// whether its type fits only the capture rules decide, which the mutations
// of TestStreamCheckSegmentsMatchesSeal rarely reach.
func TestStreamCheckSegmentsCaptures(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	// A capture whose initial value could be a narrower one.
	narrow := finished(t, func(b *nyanjit.Builder) {
		x, y := b.Param(), b.Param()
		low := b.CastUnsigned(x, 32)
		b.Enter()
		shifted := b.Add(x, b.CastUnsigned(low, 64))
		b.Enter()
		inner := b.Var(b.Mul(shifted, y))
		loop, done := b.NewLabel(), b.NewLabel()
		k := b.Var(b.Const(3))
		b.Jump(loop)
		b.Bind(loop)
		b.Branch(b.IsZero(b.Get(k)), done)
		b.Set(inner, b.Xor(b.Get(inner), shifted))
		b.Set(k, b.Sub(b.Get(k), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		result := b.Get(inner)
		b.Leave(result)
		b.Leave(result)
		b.Return(result)
	})
	cases := append(streamCorpus(t), streamCase{"narrow-capture", narrow, compile.Func{ABI: abi.C}})
	tried := 0
	for _, c := range cases {
		if strings.Contains(c.name, "vector") {
			continue
		}
		var segs []ir.Segment
		if err := compile.ProgramSegments(sealedView(c.program), func(s *ir.Segment) error {
			segs = append(segs, copySegment(s))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for si := range segs {
			for k, v := range segs[si].Variables {
				if !v.Immutable {
					continue
				}
				for x := 0; x < v.Declaration; x++ {
					mut := copySegments(segs)
					old := v.Initial[0]
					mut[si].Variables[k].Initial[0] = x
					for j := range mut {
						if d := v.Declaration - mut[j].Base; d >= 0 && d < len(mut[j].Code) {
							for n, a := range mut[j].Code[d].Args {
								if a == old {
									mut[j].Code[d].Args[n] = x
								}
							}
						}
					}
					if err := checkAgainstSeal(target, c.f, mut); err != nil {
						t.Errorf("%s: capture %d of value %d: %v", c.name, k, x, err)
					}
					tried++
				}
			}
		}
	}
	if tried == 0 {
		t.Fatal("no captures in the stream corpus")
	}
}

// TestStreamCheckSegmentsMatchesSeal mutates the segments of every stream
// corpus program and checks that a TierBaseline Stream with CheckSegments,
// and a TierOptimized Stream, which checks while its engine lowers, reject
// each stream that sealing its concatenation rejects, and return
// ErrInvalidFunction for no stream that sealing accepts. A rejected stream
// may report ErrUnsupported or a backend limit first: the engine meets a
// gap before the checker reaches the violation.
func TestStreamCheckSegmentsMatchesSeal(t *testing.T) {
	t.Run("label bounds", checkStreamLabelBounds)
	t.Run("late mutable", checkLateMutable)
	t.Run("recorded late mutable", func(t *testing.T) { compile.WithSSAPipeline(t); checkLateMutable(t) })
	t.Run("recorded label bounds", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		checkStreamLabelBounds(t)
	})
	t.Run("unspecified call result", checkUnspecifiedCallResult)
	t.Run("scope exports", checkScopeCallExports)
	t.Run("result signatures", checkStreamResultSignatures)
	mutations := 4
	if testing.Short() {
		mutations = 1
	}
	cases := streamCorpus(t)
	for _, config := range []struct {
		arch string
		tier compile.Tier
	}{{"arm64", compile.TierBaseline}, {"386", compile.TierBaseline}, {"arm64", compile.TierOptimized}} {
		arch := config.arch
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: config.tier})
		if err != nil {
			t.Fatal(err)
		}
		failures := 0
		for ci, c := range cases {
			var segs []ir.Segment
			if err := compile.ProgramSegments(sealedView(c.program), func(s *ir.Segment) error {
				segs = append(segs, copySegment(s))
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			rng := rand.New(rand.NewSource(int64(ci*7919 + len(arch))))
			for m := -1; m < 2*mutations; m++ {
				mut, desc := copySegments(segs), "unchanged"
				switch {
				case m >= mutations:
					mut, desc = mutateShape(rng, mut)
				case m >= 0:
					mut, desc = mutateOperands(rng, mut)
				}
				if err := checkAgainstSeal(target, c.f, mut); err != nil {
					if failures++; failures <= 10 {
						t.Errorf("%s %v %s (%s): %v", arch, config.tier, c.name, desc, err)
					}
				}
			}
		}
	}
}

// TestStreamVectorVarListedEarly streams programs whose vector Vars ride on
// the first segment, ahead of the segments that declare them, at
// TierBaseline. The engine does not scalarize them there (ErrUnsupported),
// and they are valid: no ErrInvalidFunction, with or without
// CheckSegments. Lower lowers them.
func TestStreamVectorVarListedEarly(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range irconform.Cases() {
		if !strings.HasPrefix(c.Name, "control/vector-var-scopes-") {
			continue
		}
		p, err := c.Build()
		if err != nil {
			t.Fatal(err)
		}
		var segs []ir.Segment
		if err := compile.ProgramSegments(sealedView(p), func(s *ir.Segment) error {
			segs = append(segs, copySegment(s))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		f := compile.Func{ABI: abi.C}
		for _, check := range []bool{false, true} {
			if err := checkedStream(target, f, segs, check); !errors.Is(err, compile.ErrUnsupported) || errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("%s check=%v: %v, want ErrUnsupported", c.Name, check, err)
			}
		}
		if _, err := compile.Lower(target, p, f); err != nil {
			t.Errorf("%s: Lower: %v", c.Name, err)
		}
		n++
	}
	if n == 0 {
		t.Fatal("no vector-var-scopes cases")
	}
}

func copySegment(s *ir.Segment) ir.Segment {
	c := *s
	c.Labels = slices.Clone(s.Labels)
	c.Code = slices.Clone(s.Code)
	for i := range c.Code {
		c.Code[i].Args = slices.Clone(c.Code[i].Args)
		c.Code[i].Data = slices.Clone(c.Code[i].Data)
	}
	c.Variables = slices.Clone(s.Variables)
	for i := range c.Variables {
		c.Variables[i].Initial = slices.Clone(c.Variables[i].Initial)
	}
	c.ScopeExits = slices.Clone(s.ScopeExits)
	for i := range c.ScopeExits {
		c.ScopeExits[i].Hidden = slices.Clone(c.ScopeExits[i].Hidden)
		c.ScopeExits[i].Exports = slices.Clone(c.ScopeExits[i].Exports)
	}
	c.Step.Values = slices.Clone(s.Step.Values)
	c.Step.Args = slices.Clone(s.Step.Args)
	c.Step.OtherArgs = slices.Clone(s.Step.OtherArgs)
	c.Step.ResultParts = slices.Clone(s.Step.ResultParts)
	c.Step.Cases = slices.Clone(s.Step.Cases)
	c.ParameterTypes = slices.Clone(s.ParameterTypes)
	c.StackAreas = slices.Clone(s.StackAreas)
	return c
}

func copySegments(segs []ir.Segment) []ir.Segment {
	out := make([]ir.Segment, len(segs))
	for i := range segs {
		out[i] = copySegment(&segs[i])
	}
	return out
}

var mutationBits = []uint8{0, 1, 8, 16, 32, 64, 128}

// mutateOperands changes one operand, opcode, width, Var, edge or label
// field of segs and returns what it changed. A third of its calls change
// another field instead (mutateFields).
func mutateOperands(rng *rand.Rand, segs []ir.Segment) ([]ir.Segment, string) {
	total := 0
	for i := range segs {
		total += len(segs[i].Code)
	}
	id := func() int { return rng.Intn(total+4) - 2 }
	si := rng.Intn(len(segs))
	s := &segs[si]
	kind := rng.Intn(14)
	if rng.Intn(3) == 0 {
		return mutateFields(rng, segs)
	}
	if len(s.Code) == 0 && kind < 8 {
		kind = 8 + rng.Intn(6)
	}
	switch kind {
	case 0, 1:
		k := rng.Intn(len(s.Code))
		s.Code[k].A = id()
		return segs, fmt.Sprintf("seg%d ins%d A", si, k)
	case 2:
		k := rng.Intn(len(s.Code))
		s.Code[k].B = id()
		return segs, fmt.Sprintf("seg%d ins%d B", si, k)
	case 3:
		k := rng.Intn(len(s.Code))
		o := &segs[rng.Intn(len(segs))]
		if len(o.Code) > 0 {
			s.Code[k].Op = o.Code[rng.Intn(len(o.Code))].Op
		}
		return segs, fmt.Sprintf("seg%d ins%d Op", si, k)
	case 4:
		k := rng.Intn(len(s.Code))
		s.Code[k].Bits = mutationBits[rng.Intn(len(mutationBits))]
		return segs, fmt.Sprintf("seg%d ins%d Bits", si, k)
	case 5:
		k := rng.Intn(len(s.Code))
		s.Code[k].Variable = rng.Intn(6) - 1
		return segs, fmt.Sprintf("seg%d ins%d Variable", si, k)
	case 6:
		k := rng.Intn(len(s.Code))
		s.Code[k].C = id()
		return segs, fmt.Sprintf("seg%d ins%d C", si, k)
	case 7:
		k := rng.Intn(len(s.Code))
		if len(s.Code[k].Args) > 0 {
			s.Code[k].Args[rng.Intn(len(s.Code[k].Args))] = id()
		} else {
			s.Code[k].Args = append(s.Code[k].Args, id())
		}
		return segs, fmt.Sprintf("seg%d ins%d Args", si, k)
	case 8:
		s.Step.To = rng.Intn(8) - 1
		return segs, fmt.Sprintf("seg%d To", si)
	case 9:
		s.Step.Result = id()
		return segs, fmt.Sprintf("seg%d Result", si)
	case 10:
		if len(s.Step.Args) > 0 {
			s.Step.Args[rng.Intn(len(s.Step.Args))] = id()
		} else if len(s.Step.Values) > 0 {
			s.Step.Values[rng.Intn(len(s.Step.Values))] = id()
		} else {
			s.Step.Term = ir.ControlTerm(rng.Intn(8))
		}
		return segs, fmt.Sprintf("seg%d step operand", si)
	case 11:
		s.Step.Term = ir.ControlTerm(rng.Intn(8))
		return segs, fmt.Sprintf("seg%d Term", si)
	case 12:
		if len(segs) > 2 && si > 0 && si < len(segs)-1 {
			// Drop a segment and rebase the rest.
			n := len(s.Code)
			out := append(segs[:si:si], segs[si+1:]...)
			for i := si; i < len(out); i++ {
				out[i].Base -= n
				out[i].Step.Start -= n
				out[i].Step.End -= n
			}
			return out, fmt.Sprintf("drop seg%d", si)
		}
		s.Step.Other = rng.Intn(8) - 1
		return segs, fmt.Sprintf("seg%d Other", si)
	default:
		if len(s.Labels) > 0 {
			s.Labels[0] = ir.Label(rng.Intn(8))
		}
		return segs, fmt.Sprintf("seg%d label", si)
	}
}

// mutateFields changes an instruction field, a Var, a scope exit, a
// predicate, a switch or a step field.
func mutateFields(rng *rand.Rand, segs []ir.Segment) ([]ir.Segment, string) {
	si := rng.Intn(len(segs))
	s := &segs[si]
	small := func() int { return rng.Intn(9) - 2 }
	switch k := rng.Intn(16); {
	case k < 8 && len(s.Code) > 0:
		i := rng.Intn(len(s.Code))
		ins := &s.Code[i]
		switch k {
		case 0:
			ins.Imm = []uint64{0, 1, 7, 63, 64, 255, 256, 1 << 32, ^uint64(0)}[rng.Intn(9)]
		case 1:
			ins.Type = []ir.Type{{}, ir.Scalar(8), ir.Scalar(32), ir.Scalar(64), ir.Scalar(128), {Kind: ir.ScalarKind, Lanes: 2, LaneBits: 32}, {Kind: ir.VectorKind, Lanes: 4, LaneBits: 32}}[rng.Intn(7)]
		case 2:
			ins.Data = append(ins.Data, byte(rng.Intn(256)))
		case 3:
			ins.Symbol = "x"
		case 4:
			ins.EntryReg = small()
		case 5:
			ins.ByteOrder = ir.ByteOrder(rng.Intn(3))
		case 6:
			ins.Aligned = !ins.Aligned
		default:
			ins.Contract = !ins.Contract
		}
		return segs, fmt.Sprintf("seg%d ins%d more%d", si, i, k)
	case k == 8 && len(s.Variables) > 0:
		v := &s.Variables[rng.Intn(len(s.Variables))]
		switch rng.Intn(5) {
		case 0:
			v.Type = []ir.Type{ir.Scalar(8), ir.Scalar(32), ir.Scalar(64), ir.Scalar(128), {}}[rng.Intn(5)]
		case 1:
			if len(v.Initial) > 0 {
				v.Initial[0] += small()
			}
		case 2:
			v.Region += small()
		case 3:
			v.Declaration += small()
		default:
			v.Immutable = !v.Immutable
		}
		return segs, fmt.Sprintf("seg%d var", si)
	case k == 9 && len(s.ScopeExits) > 0:
		x := &s.ScopeExits[rng.Intn(len(s.ScopeExits))]
		switch rng.Intn(4) {
		case 0:
			x.Parent += small()
		case 1:
			x.Enter += small()
		case 2:
			if len(x.Exports) > 0 {
				x.Exports[0] += small()
			} else {
				x.Exports = append(x.Exports, small())
			}
		default:
			if len(x.Hidden) > 0 {
				x.Hidden[0] += small()
			} else {
				x.Hidden = append(x.Hidden, small())
			}
		}
		return segs, fmt.Sprintf("seg%d exit", si)
	case k == 10:
		if p := s.Step.Predicate; p != nil {
			p.Condition = ir.BranchCondition(rng.Intn(14))
			if rng.Intn(2) == 0 {
				p.Immediate = int64(small())
			}
			if rng.Intn(3) == 0 {
				p.WithValue = !p.WithValue
			}
		} else {
			s.Step.Predicate = &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: s.Step.Result}
		}
		return segs, fmt.Sprintf("seg%d pred", si)
	case k == 11:
		if len(s.Step.Cases) > 0 {
			s.Step.Cases[0] = small()
		} else if rng.Intn(2) == 0 {
			s.Step.Cases = append(s.Step.Cases, 0)
		} else {
			s.Step.Selector = small()
		}
		return segs, fmt.Sprintf("seg%d cases", si)
	case k == 12:
		if len(s.Step.Values) > 0 {
			s.Step.Values = s.Step.Values[:len(s.Step.Values)-1]
		} else {
			s.Step.Values = append(s.Step.Values, small())
		}
		return segs, fmt.Sprintf("seg%d values", si)
	case k == 13:
		s.Step.OtherArgs = append(s.Step.OtherArgs, small())
		return segs, fmt.Sprintf("seg%d otherargs", si)
	case k == 14 && len(s.Step.Args) > 0:
		s.Step.Args = s.Step.Args[:len(s.Step.Args)-1]
		return segs, fmt.Sprintf("seg%d args-", si)
	default:
		s.Step.Arity = small()
		return segs, fmt.Sprintf("seg%d stepbits", si)
	}
}

// mutateShape makes structural changes: operands moved across blocks or
// forward, instructions transplanted or dropped, labels, OpParams, scope
// markers and exits, terminators, edges and Var types.
func mutateShape(rng *rand.Rand, segs []ir.Segment) ([]ir.Segment, string) {
	total := 0
	for i := range segs {
		total += len(segs[i].Code)
	}
	si := rng.Intn(len(segs))
	s := &segs[si]
	pickIns := func() (*ir.Segment, int, bool) {
		for range 8 {
			o := &segs[rng.Intn(len(segs))]
			if len(o.Code) > 0 {
				return o, rng.Intn(len(o.Code)), true
			}
		}
		return nil, 0, false
	}
	kind := rng.Intn(20)
	switch kind {
	case 0: // swap operands
		if o, k, ok := pickIns(); ok {
			ins := &o.Code[k]
			ins.A, ins.B = ins.B, ins.A
			return segs, "swapAB"
		}
	case 1: // transplant another instruction's shape, keeping operands
		if o, k, ok := pickIns(); ok {
			if p, j, ok := pickIns(); ok {
				src := p.Code[j]
				dst := &o.Code[k]
				a, b, c := dst.A, dst.B, dst.C
				*dst = src
				dst.Args = append([]int(nil), src.Args...)
				dst.A, dst.B, dst.C = a, b, c
				return segs, "transplant"
			}
		}
	case 2: // operand from a later value
		if o, k, ok := pickIns(); ok {
			id := o.Base + k + 1 + rng.Intn(3)
			if id < total {
				o.Code[k].A = id
			}
			return segs, "forward"
		}
	case 3: // operand from another segment's value
		if o, k, ok := pickIns(); ok {
			if p, j, ok := pickIns(); ok && p.Base+j < o.Base+k {
				if rng.Intn(2) == 0 {
					o.Code[k].A = p.Base + j
				} else {
					o.Code[k].B = p.Base + j
				}
			}
			return segs, "crossblock"
		}
	case 4: // move a label
		if si > 0 && len(s.Labels) > 0 {
			o := &segs[rng.Intn(len(segs))]
			o.Labels = append(o.Labels, s.Labels[0])
			s.Labels = s.Labels[1:]
			return segs, "movelabel"
		}
	case 5: // OpParam into a later segment
		if si > 0 && len(s.Code) > 0 {
			s.Code[rng.Intn(len(s.Code))] = ir.Instruction{Op: ir.OpParam, Bits: 64}
			return segs, "lateparam"
		}
	case 6: // a Var's region or scope
		for i := range segs {
			if len(segs[i].Variables) > 0 {
				v := &segs[i].Variables[rng.Intn(len(segs[i].Variables))]
				if rng.Intn(2) == 0 {
					v.Region = rng.Intn(4)
				} else {
					v.Scope = rng.Intn(4)
				}
				return segs, "varscope"
			}
		}
	case 7: // scope markers
		for i := range segs {
			for k := range segs[i].Code {
				ins := &segs[i].Code[k]
				if (ins.Op == ir.OpScopeEnter || ins.Op == ir.OpScopeLeave) && rng.Intn(3) == 0 {
					ins.Imm = uint64(rng.Intn(5))
					return segs, "scopeimm"
				}
			}
		}
	case 8: // exits
		for i := range segs {
			if n := len(segs[i].ScopeExits); n > 0 {
				x := &segs[i].ScopeExits[rng.Intn(n)]
				switch rng.Intn(3) {
				case 0:
					x.Position += rng.Intn(3) - 1
				case 1:
					x.ID = rng.Intn(5)
				default:
					if n > 1 {
						segs[i].ScopeExits[0], segs[i].ScopeExits[n-1] = segs[i].ScopeExits[n-1], segs[i].ScopeExits[0]
					}
				}
				return segs, "exits"
			}
		}
	case 9: // terminator kind
		s.Step.Term = []ir.ControlTerm{ir.TermJump, ir.TermBranch, ir.TermReturn, ir.TermTailCall, ir.TermSwitch}[rng.Intn(5)]
		return segs, "term"
	case 10: // edge arguments
		if len(s.Step.Args) > 1 {
			s.Step.Args[0], s.Step.Args[1] = s.Step.Args[1], s.Step.Args[0]
		} else if s.Base+len(s.Code) > 0 {
			s.Step.Args = append(s.Step.Args, rng.Intn(s.Base+len(s.Code)))
		}
		return segs, "edgeargs"
	case 11: // predicate operand shape
		if p := s.Step.Predicate; p != nil {
			if p.Kind == ir.PredicateCompare {
				p.WithValue, p.Other = true, rng.Intn(s.Base+len(s.Code)+1)
				if rng.Intn(2) == 0 {
					p.HasAnchor, p.Anchor = true, rng.Intn(s.Base+len(s.Code)+1)
				}
			} else if p.Left != nil {
				p.Left.Kind = ir.PredicateKind(rng.Intn(5))
			}
			return segs, "predshape"
		}
	case 12: // a label parameter's width or type
		for i := range segs {
			for k := range segs[i].Code {
				ins := &segs[i].Code[k]
				if ins.Op == ir.OpLabelParam && rng.Intn(2) == 0 {
					if rng.Intn(2) == 0 {
						ins.Bits = []uint8{8, 16, 32, 64}[rng.Intn(4)]
					} else {
						ins.Type = ir.Vec(4, 32)
						ins.Bits = 32
					}
					return segs, "lparam"
				}
			}
		}
	case 13: // Var type to vector or mask, or a capture's initial value
		for i := range segs {
			for k := range segs[i].Variables {
				if v := &segs[i].Variables[k]; v.Immutable && v.Declaration > 0 && rng.Intn(2) == 0 {
					// The scope entry's Args carry the new value too.
					old, x := v.Initial[0], rng.Intn(v.Declaration)
					v.Initial[0] = x
					for j := range segs {
						if d := v.Declaration - segs[j].Base; d >= 0 && d < len(segs[j].Code) {
							for n, a := range segs[j].Code[d].Args {
								if a == old {
									segs[j].Code[d].Args[n] = x
								}
							}
						}
					}
					return segs, "capture"
				}
			}
			if len(segs[i].Variables) > 0 {
				v := &segs[i].Variables[rng.Intn(len(segs[i].Variables))]
				v.Type = []ir.Type{ir.Vec(4, 32), ir.Mask(4), ir.Scalar(16)}[rng.Intn(3)]
				return segs, "vartype"
			}
		}
	case 14: // drop an instruction, rebasing
		if len(s.Code) > 1 {
			k := rng.Intn(len(s.Code))
			s.Code = append(s.Code[:k:k], s.Code[k+1:]...)
			s.Step.End--
			for i := si + 1; i < len(segs); i++ {
				segs[i].Base--
				segs[i].Step.Start--
				segs[i].Step.End--
			}
			return segs, "dropins"
		}
	case 15: // swap two segments' steps' destinations
		if len(segs) > 2 {
			o := &segs[rng.Intn(len(segs))]
			s.Step.To, o.Step.To = o.Step.To, s.Step.To
			return segs, "swapto"
		}
	case 16: // Bits on a value used elsewhere
		if o, k, ok := pickIns(); ok {
			o.Code[k].Bits = []uint8{0, 8, 16, 32, 64}[rng.Intn(5)]
			return segs, "bits2"
		}
	case 17: // call arguments
		for i := range segs {
			for k := range segs[i].Code {
				ins := &segs[i].Code[k]
				if len(ins.Args) > 0 && rng.Intn(2) == 0 {
					ins.Args = ins.Args[:rng.Intn(len(ins.Args))]
					return segs, "callargs"
				}
			}
		}
	case 18: // ResultParts
		if s.Step.Term == ir.TermReturn {
			s.Step.ResultParts = []int{s.Step.Result, rng.Intn(s.Base + len(s.Code) + 1)}
			return segs, "parts"
		}
	default: // Arity
		s.Step.Arity++
		return segs, "arity"
	}
	return segs, fmt.Sprintf("noop%d", kind)
}

// An explicit empty signature leaves the call's value unspecified. A nil
// signature still describes the ordinary single-word result.
func checkUnspecifiedCallResult(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name   string
			use    *ir.Instruction
			result int
			parts  []int
		}{
			{"unused", nil, 0, nil},
			{"direct", nil, 1, nil},
			{"second word", nil, 0, []int{0, 1}},
			{"add", &ir.Instruction{Op: ir.OpAdd, A: 1, B: 0}, 2, nil},
			{"select", &ir.Instruction{Op: ir.OpSelect, A: 0, B: 0, C: 1}, 2, nil},
			{"capture", &ir.Instruction{Op: ir.OpScopeEnter, Imm: 1, Args: []int{1}}, 0, nil},
			{"initializer", &ir.Instruction{Op: ir.OpSet, A: 1, Bits: 64}, 0, nil},
		} {
			for _, sig := range []*abi.Signature{nil, {}} {
				code := []ir.Instruction{{Op: ir.OpConst, Imm: 1234, Bits: 64}, {Op: ir.OpCallC, Args: []int{0}, Signature: sig, Bits: 64}}
				if tc.use != nil {
					code = append(code, *tc.use)
				}
				seg := ir.Segment{Code: code, Step: ir.ControlStep{End: len(code), Term: ir.TermReturn, Result: tc.result, ResultParts: tc.parts}}
				if tc.use != nil && tc.use.Op == ir.OpSet {
					seg.Variables = []ir.Variable{{Type: ir.Scalar(64), Declaration: 2, Initial: []int{1}}}
				}
				if tc.use != nil && tc.use.Op == ir.OpScopeEnter {
					seg.Code = append(seg.Code, ir.Instruction{Op: ir.OpScopeLeave, Imm: 1})
					seg.Step.End = len(seg.Code)
					seg.Variables = []ir.Variable{{Type: ir.Scalar(64), Declaration: 2, Region: 1, Immutable: true, Initial: []int{1}}}
					seg.ScopeExits = []ir.ScopeExit{{ID: 1, Enter: 2, Position: 4}}
					seg.Step.LeaveEnd = len(seg.ScopeExits)
				}
				segs := []ir.Segment{seg}
				sealed := compile.SealSegmentsAt(copySegments(segs), 64)
				got := checkedStream(target, f, segs, true)
				if sig != nil && (tc.use != nil || tc.result == 1 || len(tc.parts) != 0) {
					if !unspecifiedCallError(sealed, 1) {
						t.Fatalf("%s: expected Seal to reject the call use, got %v", tc.name, sealed)
					}
					if !unspecifiedCallError(got, 1) {
						t.Errorf("tier %v %s: expected invalid function, got %v", tier, tc.name, got)
					}
				} else if sealed != nil || got != nil {
					t.Errorf("tier %v %s signature %v: Seal %v, Stream %v", tier, tc.name, sig, sealed, got)
				}
			}
		}
	}
}

// Only the exit names the call. In particular, OpScopeLeave.Args is empty.
func checkScopeCallExports(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, labels := range [][]ir.Label{nil, {0}} {
			for _, tc := range []struct {
				name            string
				sig             *abi.Signature
				hidden, exports []int
				reject          bool
			}{
				{"hidden", &abi.Signature{}, []int{2}, nil, false},
				{"word", nil, nil, []int{2}, false},
				{"unspecified", &abi.Signature{}, nil, []int{2}, true},
			} {
				segs := []ir.Segment{{
					Labels: labels,
					Code: []ir.Instruction{
						{Op: ir.OpConst, Bits: 64, Imm: 1234},
						{Op: ir.OpScopeEnter, Imm: 1},
						{Op: ir.OpCallC, Args: []int{0}, Signature: tc.sig, Bits: 64},
						{Op: ir.OpScopeLeave, Imm: 1},
					},
					ScopeExits: []ir.ScopeExit{{ID: 1, Enter: 1, Position: 4, Hidden: tc.hidden, Exports: tc.exports}},
					Step:       ir.ControlStep{End: 4, LeaveEnd: 1, Term: ir.TermReturn, Result: 0},
				}}
				sealed := compile.SealSegmentsAt(copySegments(segs), 64)
				got := checkedStream(target, f, segs, true)
				for path, err := range map[string]error{"Seal": sealed, "Stream": got} {
					if tc.reject {
						if unspecifiedCallError(err, 2) {
							continue
						}
					} else if err == nil {
						continue
					}
					t.Errorf("%s tier %v labels %v %s: reject=%t, got %v", path, tier, labels, tc.name, tc.reject, err)
				}
			}
		}
	}
}

func unspecifiedCallError(err error, id int) bool {
	var v *ir.ValidationError
	return errors.Is(err, compile.ErrInvalidFunction) && errors.As(err, &v) &&
		v.Index == id && v.Op == ir.OpCallC && strings.Contains(v.Rule, "lists no result")
}

func checkStreamResultSignatures(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		call := []ir.Instruction{
			{Op: ir.OpConst, Bits: 64, Imm: 1234},
			{Op: ir.OpCallC, Args: []int{0}, Signature: &abi.Signature{}, Bits: 64},
		}
		// Jumps and tail calls ignore Result, even when it names the call.
		for _, term := range []ir.ControlTerm{ir.TermJump, ir.TermTailCall} {
			segs := []ir.Segment{{Code: call, Step: ir.ControlStep{End: 2, Term: term, Result: 1}}}
			if term == ir.TermJump {
				segs = append(segs, ir.Segment{Labels: []ir.Label{0}, Base: 2, Code: []ir.Instruction{{Op: ir.OpConst}}, Step: ir.ControlStep{Start: 2, End: 3, Term: ir.TermReturn, Result: 2}})
			} else {
				segs[0].Step.Args = []int{0}
			}
			if err := compile.SealSegmentsAt(copySegments(segs), 64); err != nil {
				t.Errorf("ignored Result on %v: Seal %v", term, err)
			}
			if err := checkedStream(target, f, segs, true); err != nil {
				t.Errorf("tier %v ignored Result on %v: Stream %v", tier, term, err)
			}
		}
		// Only Result names the call. Predicate and Values read the constant.
		for _, result := range []int{0, 1} {
			segs := []ir.Segment{
				{Code: call,
					Step: ir.ControlStep{End: 2, Term: ir.TermBranch, Result: result, Values: []int{0}, Predicate: &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: 0}, To: 0, Other: 1}},
				{Labels: []ir.Label{0}, Base: 2, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Start: 2, End: 3, Term: ir.TermReturn, Result: 2}},
				{Labels: []ir.Label{1}, Base: 3, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Start: 3, End: 4, Term: ir.TermReturn, Result: 3}},
			}
			sealed := compile.SealSegmentsAt(copySegments(segs), 64)
			got := checkedStream(target, f, segs, true)
			if result == 1 && (!unspecifiedCallError(sealed, 1) || !unspecifiedCallError(got, 1)) || result == 0 && (sealed != nil || got != nil) {
				t.Errorf("tier %v branch result %d: Seal %v, Stream %v", tier, result, sealed, got)
			}
		}
		for _, tc := range []struct {
			name   string
			words  []abi.Word
			bits   uint8
			parts  []int
			reject bool
		}{
			{"implicit", nil, 64, nil, false},
			{"empty", []abi.Word{}, 64, nil, true},
			{"width", []abi.Word{{Bits: 32}}, 64, nil, true},
			{"native", []abi.Word{{Bits: 64}}, ir.NativeWidth, nil, true},
			{"matching", []abi.Word{{Bits: 64}}, 64, nil, false},
			{"pair", []abi.Word{{Bits: 64}, {Bits: 64}}, 64, []int{0, 1}, false},
			{"short signature", []abi.Word{{Bits: 64}}, 64, []int{0, 1}, true},
			{"second width", []abi.Word{{Bits: 64}, {Bits: 32}}, 64, []int{0, 1}, true},
		} {
			for _, labels := range [][]ir.Label{nil, {0}} {
				segs := []ir.Segment{{
					Labels: labels, Signature: abi.Signature{Results: tc.words},
					Code: []ir.Instruction{{Op: ir.OpConst, Bits: tc.bits}, {Op: ir.OpConst, Bits: 64}},
					Step: ir.ControlStep{End: 2, Term: ir.TermReturn, Result: 0, ResultParts: tc.parts},
				}}
				sealed := compile.SealSegmentsAt(copySegments(segs), 64)
				got := checkedStream(target, f, segs, true)
				if tc.reject {
					if errors.Is(sealed, compile.ErrInvalidFunction) && errors.Is(got, compile.ErrInvalidFunction) {
						continue
					}
				} else if sealed == nil && got == nil {
					continue
				}
				t.Errorf("tier %v labels %v %s: Seal %v, Stream %v", tier, labels, tc.name, sealed, got)
			}
		}
		// Converting a lone return to straight-line code must not discard
		// invalid terminator fields.
		for _, step := range []ir.ControlStep{
			{To: 2}, {Other: 2}, {Args: []int{0}}, {OtherArgs: []int{0}},
			{Values: []int{0}}, {Predicate: &ir.PredicateExpr{}}, {Selector: 1},
		} {
			step.Term, step.End = ir.TermReturn, 1
			segs := []ir.Segment{{Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: step}}
			for _, err := range []error{compile.SealSegmentsAt(copySegments(segs), 64), checkedStream(target, f, segs, true)} {
				if !errors.Is(err, compile.ErrInvalidFunction) {
					t.Errorf("tier %v accepted unused return fields %+v: %v", tier, step, err)
				}
			}
		}
		// As in Seal, report a malformed return before checking
		// whether the result is an unspecified call value.
		for _, labels := range [][]ir.Label{nil, {0}} {
			segs := []ir.Segment{{Labels: labels, Signature: abi.Signature{Results: []abi.Word{}}, Code: call, Step: ir.ControlStep{End: 2, Term: ir.TermReturn, Result: 1}}}
			for _, err := range []error{compile.SealSegmentsAt(copySegments(segs), 64), checkedStream(target, f, segs, true)} {
				if !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "does not match the 0 result words") {
					t.Errorf("tier %v labels %v: wrong signature diagnostic: %v", tier, labels, err)
				}
			}
		}
	}
}

func checkStreamLabelBounds(t *testing.T) {
	const beyond = 1<<24 + 1
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, check := range []bool{false, true} {
			f := compile.Func{ABI: abi.C, CheckSegments: check, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			s, err := compile.NewStream(target, f)
			if err != nil {
				t.Fatal(err)
			}
			ret := ir.Segment{Labels: []ir.Label{beyond}, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Term: ir.TermReturn, End: 1}}
			err = s.Segment(&ret)
			var detail *ir.ValidationError
			if !errors.Is(err, compile.ErrInvalidFunction) || !errors.As(err, &detail) || detail.Index != -1 || detail.Rule != "label 16777217 out of range" {
				t.Errorf("tier %d check=%v: oversized binding: %v", tier, check, err)
			}
			if err != nil {
				if _, again := s.Unit(); again != err {
					t.Errorf("Unit lost label error: %v", again)
				}
			}
			// Destination zero is valid. On 64-bit hosts also test an ID
			// that becomes zero when truncated to the engine's int32.
			ret.Labels[0] = 0
			ret.Base, ret.Step.Start, ret.Step.End, ret.Step.Result = 1, 1, 2, 1
			// A backedge to 1 is valid only when the entry binds it explicitly.
			entry := ir.Segment{
				Labels: []ir.Label{1}, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}},
				Step: ir.ControlStep{
					Term: ir.TermBranch, End: 1, To: 0, Other: 1,
					Predicate: &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: 0}, Values: []int{0},
				},
			}
			if err := checkedStream(target, f, []ir.Segment{entry, ret}, check); err != nil {
				t.Errorf("explicit backedge tier %v check %v: %v", tier, check, err)
			}
			ids := []int{0, 1, beyond}
			if wide := uint64(1) << 32; uint64(int(wide)) == wide {
				ids = append(ids, int(wide))
			}
			for _, id := range ids {
				for _, step := range []ir.ControlStep{
					{Term: ir.TermJump, To: id},
					{Term: ir.TermBranch, To: 0, Other: id, Predicate: &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: 0}, Values: []int{0}},
					{Term: ir.TermSwitch, To: 0, Cases: []int{id}},
				} {
					step.End = 1
					first := ir.Segment{Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: step}
					err := checkedStream(target, f, []ir.Segment{first, ret}, check)
					if id == 0 && err != nil || id != 0 && !errors.Is(err, compile.ErrInvalidFunction) {
						t.Errorf("tier %d check=%v term=%d target=%d: %v", tier, check, step.Term, id, err)
					}
				}
			}
		}
	}
}

func checkLateMutable(t *testing.T) {
	segments := func(build func(*nyanjit.Builder)) []ir.Segment {
		t.Helper()
		p := finished(t, build)
		var segs []ir.Segment
		if err := compile.ProgramSegments(sealedView(p), func(s *ir.Segment) error {
			segs = append(segs, copySegment(s))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(segs) != 2 || len(segs[0].Variables) != 1 {
			t.Fatal("expected a Var in the first of two segments")
		}
		return segs
	}
	segs := segments(func(b *nyanjit.Builder) {
		v := b.Var(b.Const(42))
		done := b.NewLabel()
		b.Jump(done)
		b.Bind(done)
		b.Return(b.Get(v))
	})
	late := copySegments(segs)
	late[1].Variables, late[0].Variables = late[0].Variables, nil
	// ProgramSegments lists even the second block's Var at entry.
	early := segments(func(b *nyanjit.Builder) {
		done := b.NewLabel()
		b.Jump(done)
		b.Bind(done)
		b.Enter()
		v := b.Var(b.Const(42))
		y := b.Get(v)
		b.Leave(y)
		b.Return(y)
	})
	capture := segments(func(b *nyanjit.Builder) {
		x := b.Param()
		b.Enter()
		done := b.NewLabel()
		b.Jump(done)
		b.Bind(done)
		y := b.Add(x, b.Const(1))
		b.Leave(y)
		b.Return(y)
	})
	v := capture[0].Variables[0]
	if !v.Immutable || v.Declaration >= capture[1].Base {
		t.Fatal("expected an entry capture")
	}
	capture[0].Code[v.Declaration].Args = nil
	capture[1].Variables, capture[0].Variables = capture[0].Variables, nil
	// Split off the return so the Get and Leave each have a later
	// segment to which we can move just their metadata.
	last := &capture[1]
	end, leaves := last.Step.End, last.Step.LeaveEnd
	ret := ir.Segment{
		Base: end, Labels: []ir.Label{2},
		Step: ir.ControlStep{Term: ir.TermReturn, Start: end, End: end,
			LeaveStart: leaves, LeaveEnd: leaves, Result: last.Step.Result},
	}
	last.Step.Term, last.Step.To, last.Step.Result = ir.TermJump, 2, -1
	capture = append(capture, ret)
	afterGet := copySegments(capture)
	afterGet[2].Variables, afterGet[1].Variables = afterGet[1].Variables, nil
	earlyExit := copySegments(capture)
	earlyExit[0].ScopeExits, earlyExit[1].ScopeExits = earlyExit[1].ScopeExits, nil
	earlyExit[0].Step.LeaveEnd, earlyExit[1].Step.LeaveStart = leaves, leaves
	delayedExit := copySegments(capture)
	delayedExit[2].ScopeExits, delayedExit[1].ScopeExits = delayedExit[1].ScopeExits, nil
	delayedExit[1].Step.LeaveEnd, delayedExit[2].Step.LeaveStart = 0, 0

	stack := []ir.Segment{
		{StackAreas: []ir.StackArea{{Bytes: 8, Align: 8}}, Code: []ir.Instruction{{Op: ir.OpStackAddress, Bits: 64}},
			Step: ir.ControlStep{Term: ir.TermJump, End: 1}},
		{Base: 1, Labels: []ir.Label{0}, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}},
			Step: ir.ControlStep{Term: ir.TermReturn, Start: 1, End: 2, Result: 1}},
	}
	afterAddress := copySegments(stack)
	afterAddress[1].StackAreas, afterAddress[0].StackAreas = afterAddress[0].StackAreas, nil
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, check := range []bool{false, true} {
			f := compile.Func{ABI: abi.C, CheckSegments: check}
			for name, valid := range map[string][]ir.Segment{"on time": segs, "early": early, "late capture": capture, "stack": stack} {
				if err := checkedStream(target, f, valid, check); err != nil {
					t.Errorf("tier %v check=%v %s: %v", tier, check, name, err)
				}
			}
			if tier == compile.TierOptimized || check {
				// Check at Segment: Seal could reject the moved exports later
				// even if the recorder missed the misplaced exit.
				s, err := compile.NewStream(target, f)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.Segment(&earlyExit[0]); !errors.Is(err, compile.ErrInvalidFunction) {
					t.Errorf("tier %v check=%v early exit: %v", tier, check, err)
				}
				if err := checkedStream(target, f, delayedExit, check); !errors.Is(err, compile.ErrInvalidFunction) {
					t.Errorf("tier %v check=%v delayed exit: %v", tier, check, err)
				}
			}
			for _, tc := range []struct {
				segs []ir.Segment
				op   ir.Opcode
			}{{afterGet, ir.OpGet}, {afterAddress, ir.OpStackAddress}} {
				err := checkedStream(target, f, tc.segs, check)
				var detail *ir.ValidationError
				if !errors.Is(err, compile.ErrInvalidFunction) || !errors.As(err, &detail) || detail.Op != tc.op {
					t.Errorf("tier %v check=%v: use before declaration at %v: %v", tier, check, tc.op, err)
				}
			}
			s, err := compile.NewStream(target, f)
			if err != nil {
				t.Fatal(err)
			}
			err = s.Segment(&late[0])
			want := "Var 0 out of range"
			if tier == compile.TierOptimized {
				if err != nil {
					t.Fatalf("entry before fallback: %v", err)
				}
				err = s.Segment(&late[1])
				want = "Var 0 is declared before its segment"
			}
			var detail *ir.ValidationError
			if !errors.Is(err, compile.ErrInvalidFunction) || !errors.As(err, &detail) || detail.Rule != want {
				t.Errorf("tier %v check=%v: late Var: %v, want %q", tier, check, err, want)
			}
		}
	}
}
