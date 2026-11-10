package compile

import (
	"math/bits"
	"runtime"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestNarrowedExpansionsDoNotRepeatMasks(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		for _, op := range []ir.Opcode{ir.OpRotateLeftBy, ir.OpShiftRightArithmeticBy, ir.OpCompare, ir.OpRotateLeft} {
			if op == ir.OpRotateLeft && arch != "ppc64le" {
				continue
			}
			p := &ir.Program{Arity: 2, Result: 4, Instructions: []ir.Instruction{
				{Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 32},
				{Op: op, Bits: 32, A: 0, B: 1},
				{Op: ir.OpCastUnsigned, Bits: 32, A: 2},
				{Op: ir.OpCastUnsigned, Bits: 64, A: 3},
			}}
			wantMasks := 2 // the two incoming 32-bit parameters
			if op == ir.OpCompare {
				p.Instructions[2].Imm = uint64(ir.BranchBelow)
				p.Instructions[3].Bits = 8 // a boolean already fits in eight bits
			}
			if op == ir.OpRotateLeft {
				p.Instructions[2].B, p.Instructions[2].Imm = 0, 3
				wantMasks = 1 // only the first parameter is used
			}
			f := Func{ABI: abi.C, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 16384}}
			u, err := lowerUnit(p, TargetSpec{Architecture: arch}, f)
			if err != nil {
				t.Fatalf("%s op%d: %v", arch, op, err)
			}
			masks := 0
			for n := range u.physical.code.count() {
				if u.physical.code.opAt(n) == machine.OpNarrow {
					masks++
				}
			}
			if masks != wantMasks {
				listing, _ := u.Listing()
				t.Fatalf("%s op%d: %d masks, want %d parameter masks:\n%s", arch, op, masks, wantMasks, listing)
			}
			if runtime.GOOS != "linux" || runtime.GOARCH != arch {
				continue
			}
			template, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := template.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range []uint64{0, 1, 0x80000000, 0xffffffff, 0x1234567887654321} {
				for _, y := range []uint64{0, 1, 31, 32, 0x100000001, 0xffffffff} {
					a, b := uint32(x), uint32(y)
					var want uint32
					switch op {
					case ir.OpRotateLeftBy:
						want = bits.RotateLeft32(a, int(b%32))
					case ir.OpShiftRightArithmeticBy:
						want = uint32(int32(a) >> b)
					case ir.OpCompare:
						if a < b {
							want = 1
						}
					case ir.OpRotateLeft:
						want = bits.RotateLeft32(a, 3)
					}
					got, err := code.Call(uintptr(x), uintptr(y))
					if err != nil || uint64(got) != uint64(want) {
						t.Fatalf("%s op%d (%x, %x): got %x, %v, want %x", arch, op, x, y, got, err, want)
					}
				}
			}
			code.Close()
		}
	}
}
