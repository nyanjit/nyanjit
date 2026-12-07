package compile_test

import (
	"github.com/moriyoshi/nyanjit/backend/abi"
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// setConditionShape is an OpCompare value of the parameter x (bits wide)
// with constant c.
type setConditionShape struct {
	bits uint8
	cond ir.BranchCondition
	c    uint64
}

// setConditionConstants are the constants compared with, at 64 bits; at 32
// bits their low words.
var setConditionConstants = []uint64{0, 1, 2, 91, 4095, 4096, 0x5000, 4097, 0xffff, 1 << 31, 1<<32 - 1, 1<<64 - 1, 1<<64 - 4095, 1<<64 - 4096<<4, 1 << 40}

// setConditionShapes lists every shape the tests run.
func setConditionShapes() []setConditionShape {
	var shapes []setConditionShape
	for _, bits := range []uint8{32, 64} {
		for _, cond := range wordCompareConditions {
			for _, c := range setConditionConstants {
				if bits == 32 {
					c = uint64(uint32(c))
				}
				shapes = append(shapes, setConditionShape{bits, cond, c})
			}
		}
	}
	return shapes
}

// setConditionBuild builds f(x) = (x cond c), the compare value widened to
// 64 bits.
func setConditionBuild(s setConditionShape) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x := pb.Param(e, abi.Word{Bits: s.bits})
	k := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: s.bits, Imm: s.c})
	c := pb.Append(e, ir.Instruction{Op: ir.OpCompare, Bits: s.bits, A: x, B: k, Imm: uint64(s.cond)})
	pb.Return(e, pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: c}))
	return pb.Seal()
}

// setConditionModel is setConditionBuild in Go, at the shape's width.
func setConditionModel(s setConditionShape, x uint64) uint64 {
	a, b := x, s.c
	sa, sb := int64(a), int64(b)
	if s.bits == 32 {
		a, b = uint64(uint32(a)), uint64(uint32(b))
		sa, sb = int64(int32(a)), int64(int32(b))
	}
	var ok bool
	switch s.cond {
	case ir.BranchEqual:
		ok = a == b
	case ir.BranchNotEqual:
		ok = a != b
	case ir.BranchLess:
		ok = sa < sb
	case ir.BranchGreaterEqual:
		ok = sa >= sb
	case ir.BranchLessEqual:
		ok = sa <= sb
	case ir.BranchGreater:
		ok = sa > sb
	case ir.BranchBelow:
		ok = a < b
	case ir.BranchAboveEqual:
		ok = a >= b
	case ir.BranchBelowEqual:
		ok = a <= b
	case ir.BranchAbove:
		ok = a > b
	}
	if ok {
		return 1
	}
	return 0
}

// setConditionFolds reports whether the target compares with s.c as an
// immediate: arm64 CMP or CMN with a 12-bit immediate, shifted or not;
// amd64 any 32-bit constant, or a 64-bit one in the signed 32-bit range.
func setConditionFolds(arch string, s setConditionShape) bool {
	v := int64(s.c)
	if s.bits == 32 {
		v = int64(int32(s.c))
	}
	if arch == "amd64" {
		return s.bits == 32 || v >= -1<<31 && v <= 1<<31-1
	}
	if v < 0 {
		v = -v
	}
	return v <= 4095 || v&4095 == 0 && v <= 4095<<12
}

// TestBaselineSetConditionListing checks that a compare value with a
// constant the target encodes compares with an immediate and sets the
// result from the flags (arm64 CSET, amd64 SETcc and MOVZX), with no
// constant in a register, and that other constants are loaded as before.
func TestBaselineSetConditionListing(t *testing.T) {
	immediate := map[string]*regexp.Regexp{
		"arm64": regexp.MustCompile(`(?m)\s(cmp|cmn) [WX]\d+, #\d+(, lsl #12)?\n\s*[0-9a-f]+  cset W\d+, \w+$`),
		"amd64": regexp.MustCompile(`(?m)\scmp [A-Z0-9]+, -?\d+\n\s*[0-9a-f]+  set\w+ [A-Z0-9]+\n\s*[0-9a-f]+  movzx `),
	}
	for arch, re := range immediate {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range setConditionShapes() {
			p, err := setConditionBuild(s)
			if err != nil {
				t.Fatal(err)
			}
			l := edgeHoistListing(t, target, p)
			if got, want := re.MatchString(l), setConditionFolds(arch, s); got != want {
				t.Errorf("%s %+v: immediate compare %v, want %v:\n%s", arch, s, got, want, l)
			}
		}
	}
}

// setConditionManyBuild builds f(x), the sum of (x cond c) over every
// constant c at the given width: the compare values are live together, so
// their results take registers from the whole set (amd64 R8 to R15 need
// REX in SETcc and MOVZX).
func setConditionManyBuild(bits uint8, cond ir.BranchCondition) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x := pb.Param(e, abi.Word{Bits: bits})
	var cs []int
	for _, c := range setConditionConstants {
		k := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: setConditionWidth(bits, c)})
		cmp := pb.Append(e, ir.Instruction{Op: ir.OpCompare, Bits: bits, A: x, B: k, Imm: uint64(cond)})
		cs = append(cs, pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: cmp}))
	}
	sum := cs[0]
	for _, c := range cs[1:] {
		sum = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: c})
	}
	pb.Return(e, sum)
	return pb.Seal()
}

// setConditionWidth returns c's low bits bits.
func setConditionWidth(bits uint8, c uint64) uint64 {
	if bits == 32 {
		return uint64(uint32(c))
	}
	return c
}
