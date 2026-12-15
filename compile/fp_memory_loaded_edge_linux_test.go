//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"errors"
	"runtime"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// A binary32 value used by FP operations and as integer bits can spill
// in FP format before a branch transfers it to a general-register home.
// The wide form also reads the label parameter's register image, whose
// upper bits must be zero.
func TestLoadedFloat32SlotToGeneralLabelHome(t *testing.T) {
	requireForeign(t)
	cases, badCases := 0, 0
	for _, pressure := range []int{19, 22, 24, 28, 32, 36, 40} {
		for salt := 0; salt < 2; salt++ {
			for _, wide := range []bool{false, true} {
				for _, integer := range []bool{false, true} {
					pb := ir.NewProgramBuilder()
					entry := pb.Entry()
					typ := ir.Scalar(32)
					x := pb.Param(entry, abi.Word{Bits: uint8(unsafe.Sizeof(uintptr(0)) * 8)})
					y := pb.Param(entry, abi.Word{Bits: typ.LaneBits})
					z := pb.Param(entry, abi.Word{Bits: typ.LaneBits})
					con := func(bits uint64) int { return pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: bits}) }
					binary := func(op ir.Opcode, a, b int) int {
						return pb.Append(entry, ir.Instruction{Op: op, Bits: 32, A: a, B: b})
					}
					inp := pb.Append(entry, ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: x, Aligned: true})
					patterns := []uint64{0x3dcccccd, 0x3eaaaaab, 0x3f800001, 0x3f000001, 0x3e4ccccd, 0x3f7fffff}
					cs := make([]int, pressure)
					live := make([]int, pressure)
					for i := range cs {
						cs[i] = con(patterns[(i+salt)%6] + uint64(i/6*2))
						if integer {
							cs[i] = binary(ir.OpXor, z, cs[i])
						}
						live[i] = binary(ir.OpFAdd, inp, cs[i])
					}
					odd := binary(ir.OpAnd, y, con(1))
					a := pb.NewBlock()
					b := pb.NewBlock()
					join := pb.NewBlock(typ)
					pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: odd}, b, nil, a, nil)
					av := pb.Append(a, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: inp, B: cs[0]})
					bv := pb.Append(b, ir.Instruction{Op: ir.OpFSub, Bits: 32, A: inp, B: cs[1]})
					pb.Jump(a, join, av)
					pb.Jump(b, join, bv)
					sum := pb.BlockParam(join, 0)
					for i := range live {
						v := pb.Append(join, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: live[i], B: cs[i]})
						sum = pb.Append(join, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: sum, B: v})
					}
					sum = pb.Append(join, ir.Instruction{Op: ir.OpXor, Bits: 32, A: sum, B: cs[1]})
					if wide {
						sum = foldRegisterImages(pb, join, sum, 1)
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
					for _, hard := range []bool{false, true} {
						u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Harden: hard, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
						if hard && errors.Is(err, compile.ErrUnsupported) && (tg.Architecture() == "riscv64" || tg.Architecture() == "loong64") {
							continue
						}
						if err != nil {
							t.Errorf("pressure %d salt %d integer %v wide %v hard %v: lower: %v", pressure, salt, integer, wide, hard, err)
							continue
						}
						cases++
						tpl, err := u.Template()
						if err != nil {
							t.Fatal(err)
						}
						code, err := tpl.Bind(nil)
						if err != nil {
							t.Fatal(err)
						}
						bad := 0
						for i := 0; i < 8; i++ {
							v := uint32(0x3f000000 + 0x12345*i)
							var pin runtime.Pinner
							pin.Pin(&v)
							in := []uint64{uint64(uintptr(unsafe.Pointer(&v))), uint64(i), 0}
							want, err := irinterp.Run(p, in, nil)
							if err != nil {
								t.Fatal(err)
							}
							lo, hi, err := code.CallPair(execution.Words(uintptr(in[0]), uint32(in[1]), uint32(in[2]))...)
							pin.Unpin()
							if err != nil {
								t.Fatal(err)
							}
							if !want.Matches(resultWord(lo, hi), 0) {
								bad++
								t.Errorf("pressure %d salt %d integer %v wide %v hard %v input %d: got %x want %x", pressure, salt, integer, wide, hard, i, resultWord(lo, hi), want.Lo)
							}
						}
						code.Close()
						if bad > 0 {
							badCases++
						}
						t.Logf("pressure %d salt %d integer %v wide %v hard %v: %d/8 wrong", pressure, salt, integer, wide, hard, bad)
					}
				}
			}
		}
	}
	t.Logf("%d of %d compiled cases wrong", badCases, cases)
}
