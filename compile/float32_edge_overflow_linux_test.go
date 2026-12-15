//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"errors"
	"strconv"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// A shared edge value can have an FP register home on one branch and an
// integer-bits overflow slot on the other. Exercise both paths under pressure.
// The wide form also reads each parameter's register image, whose upper bits
// must be zero.
func TestFloat32EdgeOverflowSlots(t *testing.T) {
	requireForeign(t)
	for _, wide := range []bool{false, true} {
		for _, literal := range []bool{false, true} {
			for _, count := range []int{32, 33, 34, 35, 36, 37} {
				testFloat32EdgeOverflowSlots(t, wide, literal, count)
			}
		}
	}
}

func testFloat32EdgeOverflowSlots(t *testing.T, wide, literal bool, count int) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	typ := ir.Scalar(32)
	x := pb.Param(entry, abi.Word{Bits: typ.LaneBits})
	types := make([]ir.Type, count)
	args := make([]int, count)
	for i := range types {
		types[i] = typ
		c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: uint64(0x3eaaaaab + 2*i)})
		if literal && i%3 == 0 {
			args[i] = c
		} else {
			args[i] = pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: x, B: c})
		}
	}
	join := pb.NewBlock(types...)
	other := make([]int, count)
	for i := range args {
		other[i] = args[count-1-i]
	}
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, join, args, join, other)
	sum := pb.BlockParam(join, 0)
	for i := 1; i < count; i++ {
		sum = pb.Append(join, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: sum, B: pb.BlockParam(join, i)})
	}
	if wide {
		sum = foldRegisterImages(pb, join, sum, count)
	}
	pb.Return(join, sum)
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	tg, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	unit, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
	if err != nil {
		t.Errorf("wide %t literal %t count %d lower %v", wide, literal, count, err)
		return
	}
	tmpl, err := unit.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tmpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, x := range []uint64{0, 0x3f800000, 0x40000000, 0x3dcccccd} {
		want, err := irinterp.Run(p, []uint64{x}, nil)
		if err != nil {
			t.Fatal(err)
		}
		lo, hi, err := code.CallPair(execution.Words(uint32(x))...)
		if err != nil {
			t.Fatal(err)
		}
		if !want.Matches(resultWord(lo, hi), 0) {
			bad++
			t.Errorf("wide %t literal %t count %d x %x got %x want %x", wide, literal, count, x, resultWord(lo, hi), want.Lo)
		}
	}
	t.Logf("wide %t literal %t count %d: %d/4 wrong", wide, literal, count, bad)
	code.Close()
}

// foldRegisterImages returns a 64-bit hash of value and the first count
// parameters of block, each read as its 64-bit register image.
func foldRegisterImages(pb *ir.ProgramBuilder, block ir.Block, value, count int) int {
	k := pb.Append(block, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1000003})
	acc := pb.Append(block, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: value})
	for i := range count {
		w := pb.Append(block, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: pb.BlockParam(block, i)})
		acc = pb.Append(block, ir.Instruction{Op: ir.OpMul, Bits: 64, A: acc, B: k})
		acc = pb.Append(block, ir.Instruction{Op: ir.OpXor, Bits: 64, A: acc, B: w})
	}
	return acc
}

// An edge converting a binary32 FP register source for an overflow slot
// must keep the other sources of the edge, including an integer value in the
// edge scratch register (R10 on ppc64le).
func TestFloat32EdgeOverflowScratchSource(t *testing.T) {
	requireForeign(t)
	cases, badCases := 0, 0
	for _, intsFirst := range []bool{false, true} {
		// Twelve integers keep the edge scratch live on riscv64 and loong64.
		for _, ints := range []int{1, 4, 8, 12} {
			for _, count := range []int{12, 16, 20} {
				pb := ir.NewProgramBuilder()
				entry := pb.Entry()
				x := pb.Param(entry, abi.Word{Bits: 32})
				y := pb.Param(entry, abi.Word{Bits: 64})
				var floats, integers, types []ir.Type
				var fa, ia []int
				for i := range count {
					c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: uint64(0x3eaaaaab + 2*i)})
					fa = append(fa, pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: x, B: c}))
					floats = append(floats, ir.Scalar(32))
				}
				for i := range ints {
					c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 0x9e3779b97f4a7c15 * uint64(i+1)})
					ia = append(ia, pb.Append(entry, ir.Instruction{Op: ir.OpXor, Bits: 64, A: y, B: c}))
					integers = append(integers, ir.Scalar(64))
				}
				// One edge passes the values in order, the other reverses the
				// binary32 values and rotates the integers.
				var args, other []int
				floatArgs := func() {
					args = append(args, fa...)
					for i := range fa {
						other = append(other, fa[count-1-i])
					}
				}
				integerArgs := func() {
					args = append(args, ia...)
					for i := range ia {
						other = append(other, ia[(i+1)%ints])
					}
				}
				if intsFirst {
					types = append(integers, floats...)
					integerArgs()
					floatArgs()
				} else {
					types = append(floats, integers...)
					floatArgs()
					integerArgs()
				}
				join := pb.NewBlock(types...)
				pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, join, args, join, other)
				one := pb.Append(join, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
				pb.Return(join, foldRegisterImages(pb, join, one, len(types)))
				p, err := pb.Seal()
				if err != nil {
					t.Fatal(err)
				}
				tg, err := compile.NewTarget(compile.TargetSpec{})
				if err != nil {
					t.Fatal(err)
				}
				for _, hard := range []bool{false, true} {
					unit, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Harden: hard, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
					if hard && errors.Is(err, compile.ErrUnsupported) && (tg.Architecture() == "riscv64" || tg.Architecture() == "loong64") {
						continue
					}
					if err != nil {
						t.Errorf("intsFirst %t ints %d count %d hard %t: lower: %v", intsFirst, ints, count, hard, err)
						continue
					}
					cases++
					tmpl, err := unit.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := tmpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					bad := 0
					for _, in := range [][2]uint64{{0, 5}, {0, 0xfedcba9876543210}, {0, 1 << 40}, {0x3f800000, 0x123456789}, {0xc0490fdb, 7}, {0x3dcccccd, ^uint64(0)}} {
						want, err := irinterp.Run(p, in[:], nil)
						if err != nil {
							t.Fatal(err)
						}
						lo, hi, err := code.CallPair(execution.Words(uint32(in[0]), in[1])...)
						if err != nil {
							t.Fatal(err)
						}
						if !want.Matches(resultWord(lo, hi), 0) {
							bad++
							t.Errorf("intsFirst %t ints %d count %d hard %t input %x: got %x want %x", intsFirst, ints, count, hard, in, resultWord(lo, hi), want.Lo)
						}
					}
					code.Close()
					if bad > 0 {
						badCases++
					}
					t.Logf("intsFirst %t ints %d count %d hard %t: %d/6 wrong", intsFirst, ints, count, hard, bad)
				}
			}
		}
	}
	t.Logf("%d of %d compiled cases wrong", badCases, cases)
}

// resultWord returns a function result as one word; 386 returns a 64-bit
// result in two.
func resultWord(lo, hi uintptr) uint64 {
	if strconv.IntSize == 32 {
		return execution.Wide(lo, hi)
	}
	return uint64(lo)
}
