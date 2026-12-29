package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// loopStep is one step of a loopShape: a label bound there (label >= 0) or
// an operation, a branch's target being label to.
type loopStep struct {
	label int
	op    machine.Opcode
	to    int
}

// loopShape is a function's layout and the labels that are loop headers.
type loopShape struct {
	name   string
	steps  []loopStep
	labels int
	want   []bool
}

func loopLabel(l int) loopStep { return loopStep{label: l} }

func loopOp(op machine.Opcode, to int) loopStep { return loopStep{label: -1, op: op, to: to} }

var loopHeaderShapes = []loopShape{
	// NyanVM's rare path: loop, a branch to miss, back, a branch back to
	// loop and a return, then miss placed after the body, jumping back to
	// back. back does not dominate miss, so it is not a header.
	{"rejoin", []loopStep{
		loopLabel(0), loopOp(machine.OpJumpIf, 2),
		loopLabel(1), loopOp(machine.OpMove, 0), loopOp(machine.OpJumpIf, 0), loopOp(machine.OpReturn, 0),
		loopLabel(2), loopOp(machine.OpMove, 0), loopOp(machine.OpJump, 1),
	}, 3, []bool{true, false, false}},
	// An outer and an inner natural loop.
	{"nested", []loopStep{
		loopLabel(0), loopOp(machine.OpMove, 0),
		loopLabel(1), loopOp(machine.OpMove, 0), loopOp(machine.OpJumpIf, 1),
		loopOp(machine.OpJumpIf, 0), loopOp(machine.OpReturn, 0),
	}, 2, []bool{true, true}},
	// Entered at 0 by falling through and at 1 by the branch: neither label
	// dominates the branch back to it.
	{"irreducible", []loopStep{
		loopOp(machine.OpJumpIf, 1),
		loopLabel(0), loopOp(machine.OpMove, 0),
		loopLabel(1), loopOp(machine.OpMove, 0), loopOp(machine.OpJumpIf, 0), loopOp(machine.OpReturn, 0),
	}, 2, []bool{false, false}},
}

// TestLoopAlignmentPadsOnlyNaturalHeaders checks that both tiers pad a label
// only where it dominates a branch back to it: a path placed after the body
// that jumps back into a loop does not make its rejoin label a header.
func TestLoopAlignmentPadsOnlyNaturalHeaders(t *testing.T) {
	for _, shape := range loopHeaderShapes {
		// The baseline engine's records.
		var records []bPhys
		for _, s := range shape.steps {
			switch {
			case s.label >= 0:
				records = append(records, bPhys{k: pkLabel, imm: uint64(s.label)})
			case s.op == machine.OpJump:
				records = append(records, bPhys{k: pkJump, imm: uint64(s.to), sz: 4})
			case s.op == machine.OpJumpIf:
				records = append(records, bPhys{k: pkJumpIf, imm: uint64(s.to), sz: 4})
			case s.op == machine.OpReturn:
				records = append(records, bPhys{k: pkRet, sz: 4})
			default:
				records = append(records, bPhys{k: pkMove, sz: 4})
			}
		}
		records = baselineReserveLoopPadding(records, shape.labels, "arm64", 64)
		got := make([]bool, shape.labels)
		for i, p := range records {
			if p.k == pkLabel && i > 0 && records[i-1].k == pkAlign {
				got[p.imm] = true
			}
		}
		for l := range got {
			if got[l] != shape.want[l] {
				t.Errorf("baseline %s: label %d padded %v, want %v", shape.name, l, got[l], shape.want[l])
			}
		}

		// The SSA pipeline's stream.
		s := machine.NewStream(machine.StreamOptions{Size: func(i machine.Instruction) int {
			if i.Op == machine.OpLiteralData {
				return len(i.Data)
			}
			return 4
		}})
		labels, bound := make([]int, shape.labels), make([]bool, shape.labels)
		for _, st := range shape.steps {
			if st.label >= 0 {
				labels[st.label], bound[st.label] = s.PC(), true
				continue
			}
			s.Append(machine.Instruction{Op: st.op, Imm: uint64(st.to)})
		}
		if _, err := reserveLoopPadding(s, labels, bound, nil, "arm64", 64); err != nil {
			t.Fatalf("ssa %s: %v", shape.name, err)
		}
		// A label is padded when a pad ends where it is.
		code, pc := s.Instructions(), 0
		padEnds := map[int]bool{}
		for i := range code {
			pc += s.SizeAt(i)
			if code[i].Op == machine.OpLiteralData {
				padEnds[pc] = true
			}
		}
		for l := range labels {
			if got := padEnds[labels[l]]; got != shape.want[l] {
				t.Errorf("ssa %s: label %d padded %v, want %v", shape.name, l, got, shape.want[l])
			}
		}
	}
}

// TestLoopAlignmentRejoinListing lowers NyanVM's shape for arm64 at both
// tiers with LoopAlignment 64: the only padding is before the loop, so none
// lands between the loop's header and its branch back.
func TestLoopAlignmentRejoinListing(t *testing.T) {
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	x, count := must(b.Param()), must(b.Param())
	zero := must(b.Const(0))
	i, err := b.Var(zero)
	do(err)
	acc, err := b.Var(zero)
	do(err)
	loop, back, miss := b.NewLabel(), b.NewLabel(), b.NewLabel()
	do(b.Bind(loop))
	iv := must(b.Get(i))
	low := must(b.And(iv, must(b.Const(7))))
	rare, err := b.IsZero(low)
	do(err)
	do(b.Branch(rare, miss))
	do(b.Bind(back))
	next := must(b.Add(must(b.Get(i)), must(b.Const(1))))
	do(b.Set(i, next))
	more, err := b.Compare(must(b.Get(i)), ir.BranchBelow, count)
	do(err)
	do(b.Branch(more, loop))
	do(b.Return(must(b.Get(acc))))
	do(b.Bind(miss))
	do(b.Set(acc, must(b.Add(must(b.Get(acc)), x))))
	do(b.Jump(back))
	p, err := b.Finish()
	do(err)
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		target, err := NewTarget(TargetSpec{Architecture: "arm64", Tier: tier, LoopAlignment: 64})
		do(err)
		u, err := Lower(target, p, Func{})
		do(err)
		listing, err := u.Listing()
		do(err)
		// One pad: the .byte run before the loop.
		if pads := strings.Count(listing, ".byte"); pads != 1 {
			t.Errorf("tier %d: %d pads, want 1:\n%s", tier, pads, listing)
		}
	}
}
