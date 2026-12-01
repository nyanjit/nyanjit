//go:build linux && (arm64 || amd64 || loong64 || ppc64le)

package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestBaselineNativeVectorPressure runs, at the baseline tier, vectors
// that fill the vector registers while one of them is rotated, shifted or
// combined in place, against the IR interpreter: arm64's in-place NEON
// rotation needs V30, which the engine allocates.
func TestBaselineNativeVectorPressure(t *testing.T) {
	t4 := ir.Vec(4, 32)
	for _, last := range []ir.Instruction{
		{Op: ir.OpRotateRight, Type: t4, Bits: 32, Imm: 7},
		{Op: ir.OpRotateLeft, Type: t4, Bits: 32, Imm: 13},
		{Op: ir.OpShiftLeft, Type: t4, Bits: 32, Imm: 3},
		{Op: ir.OpSub, Type: t4, Bits: 32},
	} {
		for _, live := range []int{8, 30, 31, 40} {
			ins := []ir.Instruction{{Op: ir.OpParam, Bits: 32}}
			vectors := make([]int, live)
			for i := range vectors {
				ins = append(ins, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: uint64(0x9e3779b9 * (i + 1) & 0xffffffff)},
					ir.Instruction{Op: ir.OpAdd, Bits: 32, A: 0, B: len(ins)})
				ins = append(ins, ir.Instruction{Op: ir.OpVSplat, Type: t4, Bits: 32, A: len(ins) - 1})
				vectors[i] = len(ins) - 1
			}
			// The operation reads vectors[0] for its last time, while
			// every other vector is still live.
			op := last
			op.A = vectors[0]
			if op.Op == ir.OpSub {
				op.B = vectors[1]
			}
			ins = append(ins, op)
			v := len(ins) - 1
			for _, w := range vectors[1:] {
				ins = append(ins, ir.Instruction{Op: ir.OpXor, Type: t4, Bits: 32, A: v, B: w})
				v = len(ins) - 1
			}
			ins = append(ins, ir.Instruction{Op: ir.OpVExtract, Bits: 32, A: v, Imm: 2})
			ins = append(ins, ir.Instruction{Op: ir.OpCastUnsigned, A: len(ins) - 1})
			p, err := ir.Seal(&ir.Program{Arity: 1, Instructions: ins, Result: len(ins) - 1})
			if err != nil {
				t.Fatal(err)
			}
			code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierBaseline}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%v/%d: %v", last.Op, live, err)
			}
			for _, x := range []uint64{0, 1, 0x80000000, 0xdeadbeef} {
				want, err := irinterp.Run(p, []uint64{x}, nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call(uintptr(x))
				if err != nil {
					t.Fatal(err)
				}
				if uint64(got) != want.Lo {
					t.Errorf("%v/%d (%#x) = %#x, want %#x", last.Op, live, x, got, want.Lo)
				}
			}
			code.Close()
		}
	}
}
