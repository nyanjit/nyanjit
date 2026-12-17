package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

type byteThresholdCase struct {
	view      string
	limit     uint64
	cond      ir.BranchCondition
	immediate bool
}

func byteThresholdCases(t *testing.T, check func(*testing.T, byteThresholdCase)) {
	for _, view := range []string{"raw", "cast32", "extend32", "cast64", "signed8", "signed8cast32", "signed8extend32", "load16", "load16cast64", "otherLimit"} {
		limit := uint64(128)
		if view == "otherLimit" {
			limit = 129
		}
		for _, cond := range []ir.BranchCondition{ir.BranchLess, ir.BranchGreaterEqual} {
			for _, imm := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/cond%d/imm%t", view, cond, imm), func(t *testing.T) { check(t, byteThresholdCase{view, limit, cond, imm}) })
			}
		}
	}
}

func (c byteThresholdCase) halfword() bool { return c.view == "load16" || c.view == "load16cast64" }

func (c byteThresholdCase) program(t *testing.T, side bool) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	p, out := b.Param(), b.Param()
	var x n.Value
	bits := uint8(8)
	if c.halfword() {
		x = b.Load16(p)
		bits = 16
	} else {
		x = b.Load8(p)
	}
	if side {
		b.Store64(out, b.SignExtend(x, bits))
	}
	v := x
	switch c.view {
	case "cast32":
		v = b.CastUnsigned(x, 32)
		bits = 32
	case "extend32":
		v = b.SignExtend(b.CastUnsigned(x, 32), 32)
		bits = 64
	case "cast64", "load16cast64":
		v = b.CastUnsigned(x, 64)
		bits = 64
	case "signed8":
		v = b.SignExtend(x, 8)
		bits = 64
	case "signed8cast32":
		v = b.CastUnsigned(b.SignExtend(x, 8), 32)
		bits = 32
	case "signed8extend32":
		v = b.SignExtend(b.CastUnsigned(b.SignExtend(x, 8), 32), 32)
		bits = 64
	}

	var pred n.Predicate
	if c.immediate {
		pred = b.CompareImmediate(v, c.cond, int64(c.limit))
	} else {
		if bits == 8 {
			pred = b.Compare(v, c.cond, b.Const(c.limit))
		} else {
			pred = b.Compare(v, c.cond, b.ConstBits(bits, c.limit))
		}
	}
	taken := b.NewLabel()
	b.Branch(pred, taken)
	result := func(tag uint64) {
		r := b.Const(tag)
		if side {
			r = b.Add(r, b.ShiftLeft(b.CastUnsigned(x, 64), 8))
		}
		b.Return(r)
	}
	result(1)
	b.Bind(taken)
	result(2)
	prog, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

func TestARM64ByteThresholdListing(t *testing.T) {
	branch := regexp.MustCompile(`\b(tb[n]?z) [WX][0-9]+, #([0-9]+),`)
	byteThresholdCases(t, func(t *testing.T, c byteThresholdCase) {
		l, err := lowerListing(c.program(t, false), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		m := branch.FindStringSubmatch(l)
		switch c.view {
		case "raw", "cast32", "extend32", "cast64":
			want := "tbz"
			if c.cond == ir.BranchGreaterEqual {
				want = "tbnz"
			}
			if m == nil || m[1] != want || m[2] != "7" {
				t.Fatalf("want %s on bit 7:\n%s", want, l)
			}
		default:
			if m != nil {
				t.Fatalf("unexpected bit test:\n%s", l)
			}
		}
	})
}
