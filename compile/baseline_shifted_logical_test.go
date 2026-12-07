package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// shiftedLogicalShape is f(x, y) = (x << k) op y, or y op (x << k) when
// swapped, at the given width.
type shiftedLogicalShape struct {
	op      ir.Opcode
	bits    uint8
	k       uint64
	swapped bool
}

// shiftedLogicalShapes lists every shape the tests run.
func shiftedLogicalShapes() []shiftedLogicalShape {
	var shapes []shiftedLogicalShape
	for _, o := range []ir.Opcode{ir.OpOr, ir.OpXor, ir.OpAnd, ir.OpAdd} {
		for _, bits := range []uint8{32, 64} {
			for _, k := range []uint64{1, 3, 4, 5, 7, 8, 14, 16, 31, 63} {
				if k >= uint64(bits) {
					continue
				}
				shapes = append(shapes, shiftedLogicalShape{o, bits, k, false}, shiftedLogicalShape{o, bits, k, true})
			}
		}
	}
	return shapes
}

// shiftedLogicalBuild builds the shape as raw IR.
func shiftedLogicalBuild(s shiftedLogicalShape) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: s.bits}), pb.Param(e, abi.Word{Bits: s.bits})
	sh := pb.Append(e, ir.Instruction{Op: ir.OpShiftLeft, Bits: s.bits, A: x, Imm: s.k})
	a, b := sh, y
	if s.swapped {
		a, b = y, sh
	}
	r := pb.Append(e, ir.Instruction{Op: s.op, Bits: s.bits, A: a, B: b})
	if s.bits == 32 {
		r = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: r})
	}
	pb.Return(e, r)
	return pb.Seal()
}

// shiftedLogicalModel is the shape in Go.
func shiftedLogicalModel(s shiftedLogicalShape, x, y uint64) uint64 {
	mask := ^uint64(0)
	if s.bits == 32 {
		mask = 1<<32 - 1
	}
	x, y = x&mask, y&mask
	sh := x << s.k & mask
	var r uint64
	switch s.op {
	case ir.OpOr:
		r = sh | y
	case ir.OpXor:
		r = sh ^ y
	case ir.OpAnd:
		r = sh & y
	case ir.OpAdd:
		r = sh + y
	}
	return r & mask
}

var shiftedMnemonics = map[ir.Opcode]string{ir.OpOr: "orr", ir.OpXor: "eor", ir.OpAnd: "and", ir.OpAdd: "add"}

// shiftedSeparateShift matches a shift left as its own instruction (LSL,
// printed as UBFM); the zero extension of a 32-bit parameter (UBFM #0, #31)
// is not one.
var shiftedSeparateShift = regexp.MustCompile(`(?m)^\s*[0-9a-f]+  (lsl [WX]|ubfm [WX]\d+, [WX]\d+, #([1-9]|#0, #([0-9]|[12][0-9]|30)$))`)

// TestBaselineShiftedLogicalListing checks on arm64 that a left shift by a
// constant read only by the next or, xor, and or add folds into it as a
// shifted register operand: one instruction, no LSL.
func TestBaselineShiftedLogicalListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range shiftedLogicalShapes() {
		p, err := shiftedLogicalBuild(s)
		if err != nil {
			t.Fatal(err)
		}
		l := edgeHoistListing(t, target, p)
		reg := "X"
		if s.bits == 32 {
			reg = "W"
		}
		folded := regexp.MustCompile(fmt.Sprintf(`(?m)\s%s %s\d+, %s\d+, %s\d+, lsl #%d$`, shiftedMnemonics[s.op], reg, reg, reg, s.k))
		if !folded.MatchString(l) || shiftedSeparateShift.MatchString(l) {
			t.Errorf("%+v: no shifted-register %s:\n%s", s, shiftedMnemonics[s.op], l)
		}
	}
}

// byteGatherBuild builds f(p) = load8(p) << 8 | load8(p+1), the
// big-endian halfword assembly wao's sqlite does (get2byte).
func byteGatherBuild() (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	p := pb.Param(e, abi.Word{Bits: 64})
	widen := func(v int) int { return pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: v}) }
	hi := widen(pb.Append(e, ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: p}))
	lo := widen(pb.Append(e, ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: p, B: pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})})}))
	r := pb.Append(e, ir.Instruction{Op: ir.OpOr, Bits: 32, A: pb.Append(e, ir.Instruction{Op: ir.OpShiftLeft, Bits: 32, A: hi, Imm: 8}), B: lo})
	pb.Return(e, pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: r}))
	return pb.Seal()
}

// TestBaselineShiftedByteGather checks that the byte gather is two loads and
// one ORR with LSL #8 on arm64.
func TestBaselineShiftedByteGather(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	p, err := byteGatherBuild()
	if err != nil {
		t.Fatal(err)
	}
	l := edgeHoistListing(t, target, p)
	if !regexp.MustCompile(`(?m)\sorr W\d+, W\d+, W\d+, lsl #8$`).MatchString(l) || shiftedSeparateShift.MatchString(l) {
		t.Errorf("byte gather without ORR LSL #8:\n%s", l)
	}
	_ = abi.C
}
