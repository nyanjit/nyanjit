package compile_test

import (
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

var checkedWordCases = []string{
	"add", "sub", "mul", "shared", "shift", "select", "late", "clobber",
	"product", "effect", "compound", "increment", "xor", "negate",
	"branch-not", "branch-swapped", "branch-ordered", "branch-shared", "branch-store", "branch-set",
}

func checkedWord(t *testing.T, kind string) *ir.SealedProgram {
	b := n.NewBuilder()
	p, y := b.Param(), b.Param()
	x := b.Load64(p)
	var v n.Value
	switch kind {
	case "add", "late", "shared", "clobber":
		v = b.Add(x, y)
	case "sub", "increment", "xor", "negate":
		v = b.Sub(x, y)
	default:
		v = b.Mul(x, y)
	}
	if kind == "branch-set" {
		target := b.NewLabel()
		saved := b.Var(x)
		high := b.MulHighSigned(x, y)
		sign := b.ShiftRightArithmetic(v, 63)
		// Set can emit no move, leaving ASR adjacent to CMP even though
		// both successors still need its result through saved.
		b.Set(saved, sign)
		b.Branch(b.Compare(high, ir.BranchNotEqual, sign), target)
		b.Return(b.Get(saved))
		b.Bind(target)
		b.Return(b.Add(b.Get(saved), y))
		return finishBuild(t, b)
	}
	if strings.HasPrefix(kind, "branch-") {
		target := b.NewLabel()
		high := b.MulHighSigned(x, y)
		sign := b.ShiftRightArithmetic(v, 63)
		test := b.Compare(high, ir.BranchNotEqual, sign).Not()
		switch kind {
		case "branch-swapped":
			test = b.Compare(sign, ir.BranchEqual, high)
		case "branch-ordered":
			test = b.Compare(sign, ir.BranchLess, high)
		case "branch-shared":
			test = test.Or(b.CompareImmediate(sign, ir.BranchEqual, 0))
		case "branch-store":
			b.Store64(p, y)
		}
		b.Branch(test, target)
		b.Return(y)
		b.Bind(target)
		b.Store64(p, v)
		b.Return(v)
		return finishBuild(t, b)
	}
	if kind == "product" || kind == "effect" || kind == "compound" {
		target := b.NewLabel()
		test := b.Overflow(v)
		if kind == "compound" {
			test = test.Or(b.CompareImmediate(y, ir.BranchEqual, 1))
		}
		b.Branch(test, target)
		b.Return(v)
		b.Bind(target)
		if kind == "effect" {
			b.Store64(p, y)
		}
		b.Return(y)
		return finishBuild(t, b)
	}
	if kind == "late" {
		b.Store64(p, b.CompareValue(y, ir.BranchLess, x))
	}
	if kind == "shared" {
		a := b.Xor(x, v)
		both := b.And(a, b.Xor(y, v))
		c := b.CompareValue(both, ir.BranchLess, b.Const(0))
		b.Store64(p, a)
		b.Return(c)
	} else if kind == "shift" {
		high := b.MulHighSigned(x, y)
		sign := b.ShiftRightArithmetic(v, 63)
		c := b.CompareValue(high, ir.BranchNotEqual, sign)
		b.Store64(p, sign)
		b.Return(c)
	} else if kind == "increment" || kind == "xor" || kind == "negate" {
		// The instruction after STR computes the return value. It is
		// not a move of the overflow bit into the result register.
		ov := b.PredicateValue(b.Overflow(v), 64)
		b.Store64(p, v)
		switch kind {
		case "increment":
			b.Return(b.Add(ov, b.Const(1)))
		case "xor":
			b.Return(b.Xor(ov, x))
		case "negate":
			b.Return(b.Sub(b.Const(0), ov))
		}
	} else if kind == "clobber" {
		c := b.PredicateValue(b.Overflow(v), 64)
		b.Store64(p, b.CompareValue(x, ir.BranchLess, y))
		b.Return(b.Select(c, y, v))
	} else if kind == "select" {
		c := b.PredicateValue(b.Overflow(v), 64)
		b.Return(b.Select(c, y, v))
	} else {
		c := b.PredicateValue(b.Overflow(v), 8)
		b.Store64(p, v)
		b.Return(b.CastUnsigned(c, 64))
	}
	return finishBuild(t, b)
}

var returnGuardCases = []string{"shift-true", "shift-false", "and", "or"}

func checkedReturn(t *testing.T, kind string) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	x, y, z := b.Param(), b.Param(), b.Param()
	yes := b.NewLabel()
	// Keep both return operands out of X0, so both arms need a move.
	ifTrue, ifFalse := y, z
	switch kind {
	case "shift-true", "shift-false":
		shift := b.ShiftRightArithmetic(y, 3)
		b.Branch(b.Compare(x, ir.BranchLess, shift), yes)
		ifTrue = shift
		if kind == "shift-false" {
			ifTrue, ifFalse = ifFalse, ifTrue
		}
	case "and", "or":
		p := b.Compare(x, ir.BranchLess, y)
		q := b.Compare(z, ir.BranchEqual, x)
		if kind == "and" {
			b.Branch(p.And(q), yes)
		} else {
			b.Branch(p.Or(q), yes)
		}
	}
	b.Return(ifFalse)
	b.Bind(yes)
	b.Return(ifTrue)
	return finishBuild(t, b)
}

func TestARM64CheckedWord(t *testing.T) {
	spec := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
	t.Run("options", func(t *testing.T) {
		p := checkedWord(t, "product")
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range []compile.Func{{}, {PreferSelectReturns: true}, {MinValueTableCases: 1, MinJumpTableRanges: 1}, {PreferSelectReturns: true, Harden: true}, {}} {
				u, err := compile.Lower(target, p, f)
				if err != nil {
					t.Fatal(err)
				}
				l, err := u.Listing()
				want := tier == compile.TierOptimized && f.PreferSelectReturns && !f.Harden
				if err != nil || strings.Contains(l, "csel X0,") != want || strings.Contains(l, "b.") == want {
					t.Fatalf("tier %v %+v want select %v: %v\n%s", tier, f, want, err, l)
				}
			}
		}
	})
	for _, kind := range returnGuardCases {
		t.Run(kind, func(t *testing.T) {
			l, err := lowerListing(checkedReturn(t, kind), spec, compile.Func{PreferSelectReturns: true})
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(kind, "shift-") {
				if !strings.Contains(l, "csel ") || !strings.Contains(l, "asr X") {
					t.Fatalf("return arm needs its own shifted value\n%s", l)
				}
			} else if strings.Contains(l, "csel ") {
				t.Fatalf("compound predicate needs both branches\n%s", l)
			}
		})
	}
	for _, kind := range checkedWordCases {
		t.Run(kind, func(t *testing.T) {
			prefer := kind == "product" || kind == "effect" || kind == "compound"
			l, err := lowerListing(checkedWord(t, kind), spec, compile.Func{PreferSelectReturns: prefer})
			if err != nil {
				t.Fatal(err)
			}
			t.Log(l)
			if kind == "add" || kind == "sub" || kind == "mul" {
				if store, set := strings.Index(l, "str X"), strings.Index(l, "cset W0,"); store < 0 || set < store || strings.Contains(l, "mov X0,") {
					t.Error("expected store before CSET to return register")
				}
			}
			switch kind {
			case "branch-not", "branch-swapped":
				if !strings.Contains(l, ", asr #63") || strings.Contains(l, "asr X") || !strings.Contains(l, "b.") {
					t.Error("expected branch on shifted CMP")
				}
			case "branch-ordered", "branch-shared", "branch-store", "branch-set":
				if strings.Contains(l, ", asr #63") || !strings.Contains(l, "asr X") {
					t.Error("unexpected shift fold")
				}
			case "add", "sub":
				if !strings.Contains(l, kind+"s ") || !strings.Contains(l, "cset W0, vs") || strings.Contains(l, "eor ") {
					t.Error("expected flag-setting arithmetic and CSET VS")
				}
			case "mul", "select", "product":
				if !strings.Contains(l, ", asr #63") {
					t.Error("missing shifted comparison")
				}
				if (kind == "select" || kind == "product") && (!strings.Contains(l, "csel ") || strings.Contains(l, "cset ")) {
					t.Error("expected flag select")
				}
			case "xor":
				if !strings.Contains(l, "eor ") {
					t.Error("lost arithmetic on the overflow bit after the store")
				}
			case "effect", "compound":
				if strings.Contains(l, "csel ") {
					t.Error("unexpected if conversion")
				}
			case "shared", "late":
				if strings.Contains(l, ", vs") {
					t.Error("folded shared or interrupted expression")
				}
			case "shift":
				if strings.Contains(l, ", asr #63") {
					t.Error("folded shared shift")
				}
			}
		})
	}
}

func TestARM64BranchShiftEdges(t *testing.T) {
	for _, kind := range []string{"true-arg", "false-arg", "true-live", "false-live"} {
		t.Run(kind, func(t *testing.T) {
			r := newRawIR()
			pb := r.pb
			entry := pb.Entry()
			x, y := pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64})
			low := r.op(entry, ir.OpMul, 64, x, y)
			high := r.op(entry, ir.OpMulHighSigned, 64, x, y)
			sign := pb.Append(entry, ir.Instruction{Op: ir.OpShiftRightArithmetic, Bits: 64, A: low, Imm: 63})
			p := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: high, WithValue: true, Other: sign}
			arm := func(name string) (ir.Block, []int) {
				if kind == name+"-arg" {
					block := pb.NewBlock(ir.Scalar(64))
					pb.Return(block, pb.BlockParam(block, 0))
					return block, []int{sign}
				}
				block := pb.NewBlock()
				if kind == name+"-live" {
					pb.Return(block, sign)
				} else {
					pb.Return(block, low)
				}
				return block, nil
			}
			yes, yesArgs := arm("true")
			no, noArgs := arm("false")
			pb.Branch(entry, p, yes, yesArgs, no, noArgs)
			l, err := lowerListing(r.seal(), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{})
			if err != nil || strings.Contains(l, ", asr #63") || !strings.Contains(l, "asr X") {
				t.Fatalf("expected standalone ASR on live edge: %v\n%s", err, l)
			}
		})
	}
}
