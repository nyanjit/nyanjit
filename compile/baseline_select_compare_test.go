package compile_test

import (
	"github.com/moriyoshi/nyanjit/backend/abi"
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// selectCompareShape is f(x, y, p, q) = (x cond y) ? p : q at bits bits,
// with y a constant when imm is set. In the variant twice the compare value
// is also added to the result, and in the variant clobber an add runs
// between the compare and the select, which ends the flags' reuse.
type selectCompareShape struct {
	bits           uint8
	cond           ir.BranchCondition
	imm            bool
	twice, clobber bool
}

// selectCompareConstant is the constant y of an immediate shape.
const selectCompareConstant = 91

// selectCompareShapes lists every shape the tests run.
func selectCompareShapes() []selectCompareShape {
	var shapes []selectCompareShape
	for _, bits := range []uint8{32, 64} {
		for _, cond := range wordCompareConditions {
			for _, imm := range []bool{false, true} {
				for _, v := range [][2]bool{{false, false}, {true, false}, {false, true}} {
					shapes = append(shapes, selectCompareShape{bits, cond, imm, v[0], v[1]})
				}
			}
		}
	}
	return shapes
}

// selectCompareBuild builds the shape, which returns its result at its own
// width (on 386 a 64-bit value would put the function in pairs).
func selectCompareBuild(s selectCompareShape) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: s.bits}), pb.Param(e, abi.Word{Bits: s.bits})
	p, q := pb.Param(e, abi.Word{Bits: s.bits}), pb.Param(e, abi.Word{Bits: s.bits})
	if s.imm {
		y = pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: s.bits, Imm: selectCompareConstant})
	}
	c := pb.Append(e, ir.Instruction{Op: ir.OpCompare, Bits: s.bits, A: x, B: y, Imm: uint64(s.cond)})
	if s.clobber {
		p = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: s.bits, A: p, B: q})
	}
	r := pb.Append(e, ir.Instruction{Op: ir.OpSelect, Bits: s.bits, A: c, B: p, C: q})
	if s.twice {
		r = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: s.bits, A: r, B: c})
	}
	if s.bits == 64 {
		r = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: r})
	}
	pb.Return(e, r)
	return pb.Seal()
}

// selectCompareModel is selectCompareBuild in Go.
func selectCompareModel(s selectCompareShape, x, y, p, q uint64) uint64 {
	if s.imm {
		y = selectCompareConstant
	}
	c := setConditionModel(setConditionShape{s.bits, s.cond, y}, x)
	if s.clobber {
		p += q
	}
	r := q
	if c != 0 {
		r = p
	}
	if s.twice {
		r += c
	}
	if s.bits == 32 {
		r = uint64(uint32(r))
	}
	return r
}

// TestBaselineSelectCompareListing checks that a compare read only as the
// condition of the next select sets no register: arm64 CMP then CSEL with
// no CSET, amd64 and 386 CMP then CMOV with no SETcc; and that it still
// sets one when its value is read again or the flags are not kept.
func TestBaselineSelectCompareListing(t *testing.T) {
	sets := map[string]*regexp.Regexp{
		"arm64": regexp.MustCompile(`(?m)\scset `),
		"amd64": regexp.MustCompile(`(?m)\sset[a-z]+ `),
		"386":   regexp.MustCompile(`(?m)\sset[a-z]+ `),
	}
	for arch, re := range sets {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range selectCompareShapes() {
			if arch == "386" && s.bits == 64 {
				continue
			}
			p, err := selectCompareBuild(s)
			if err != nil {
				t.Fatal(err)
			}
			l := edgeHoistListing(t, target, p)
			if set, want := re.MatchString(l), s.twice || s.clobber; set != want {
				t.Errorf("%s %+v: compare sets a register %v, want %v:\n%s", arch, s, set, want, l)
			}
		}
	}
}
