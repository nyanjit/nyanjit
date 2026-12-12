package compile

import (
	"math/bits"
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

func TestNarrowedExpansionsDoNotRepeatMasks(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: reads the SSA unit's physical code
	for _, arch := range []string{"amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		for _, op := range []ir.Opcode{ir.OpRotateLeftBy, ir.OpShiftRightArithmeticBy, ir.OpCompare, ir.OpRotateLeft} {
			if op == ir.OpRotateLeft && arch != "ppc64le" {
				continue
			}
			p := &ir.Program{Result: 4, Instructions: []ir.Instruction{
				{Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 32},
				{Op: op, Bits: 32, A: 0, B: 1},
				{Op: ir.OpCastUnsigned, Bits: 32, A: 2},
				{Op: ir.OpCastUnsigned, Bits: 64, A: 3},
			}}
			wantMasks := 2 // the two incoming 32-bit parameters
			if op == ir.OpCompare {
				p.Instructions[2].Imm = uint64(ir.BranchBelow)
				p.Instructions[3].Bits = 8 // a boolean already fits in eight bits
				if arch == "amd64" || arch == "arm64" {
					wantMasks = 0 // the comparison reads both parameters as words
				}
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

func TestARM64ImmediateShiftZeroExtension(t *testing.T) {
	for _, op := range []ir.Opcode{ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight} {
		for _, width := range []uint8{8, 16, 32, 64} {
			ins := physicalInsn{Op: pShift, Arithmetic: op, Bits: width, A: 1}
			got := arm64ZeroExtended(ins)
			want := uint8(0)
			if width == 32 {
				want = 32
			}
			if got != want {
				t.Errorf("shift %v width %d: fact %d want %d", op, width, got, want)
			}
		}
	}
	if got := arm64ZeroExtended(physicalInsn{Op: machine.OpFloatCompare, A: 2}); got != 1 {
		t.Errorf("floating compare fact %d, want 1", got)
	}
	if got := arm64ZeroExtended(physicalInsn{Op: machine.OpFloatCompare, A: 31}); got != 0 {
		t.Errorf("discarded floating result fact %d, want 0", got)
	}
}

func TestARM64ImmediateShiftMasks(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: reads the SSA unit's physical code
	for _, op := range []ir.Opcode{ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight} {
		p := &ir.Program{Result: 2, Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: 32},
			{Op: op, Bits: 32, A: 0, Imm: 3},
			{Op: ir.OpCastUnsigned, Bits: 64, A: 1},
		}}
		u, err := lowerUnit(p, TargetSpec{Architecture: "arm64"}, Func{ABI: abi.C, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 16384}})
		if err != nil {
			t.Fatalf("%v: %v", op, err)
		}
		masks := 0
		for n := range u.physical.code.count() {
			if u.physical.code.opAt(n) == machine.OpNarrow {
				masks++
			}
		}
		if masks != 1 {
			listing, _ := u.Listing()
			t.Errorf("%v: %d masks, want one parameter mask:\n%s", op, masks, listing)
		}
		if runtime.GOOS != "linux" || runtime.GOARCH != "arm64" {
			continue
		}
		tmpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tmpl.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range []uint64{0, 1, 0x80000000, 0xffffffff, 0x1234567887654321} {
			v := uint32(x)
			var want uint32
			switch op {
			case ir.OpShiftLeft:
				want = v << 3
			case ir.OpShiftRight:
				want = v >> 3
			case ir.OpShiftRightArithmetic:
				want = uint32(int32(v) >> 3)
			case ir.OpRotateLeft:
				want = bits.RotateLeft32(v, 3)
			case ir.OpRotateRight:
				want = bits.RotateLeft32(v, -3)
			}
			got, err := code.Call(uintptr(x))
			if err != nil || uint64(got) != uint64(want) {
				t.Errorf("%v %x: got %x, %v want %x", op, x, got, err, want)
			}
		}
		code.Close()
	}
}

func TestFPDataLoadsHaveNoIntegerZeroExtensionFact(t *testing.T) {
	for _, ins := range []physicalInsn{
		{Op: pLoad32, A: backend.VectorRegister(1)},
		{Op: pLoadOffset, A: backend.VectorRegister(1), Bits: 32},
		{Op: pLoadAddress, A: backend.VectorRegister(1), Bits: 32},
	} {
		if got := zeroExtended64(ins); got != 0 {
			t.Errorf("%+v: FP fact %d", ins, got)
		}
		ins.A = 1
		if got := zeroExtended64(ins); got != 32 {
			t.Errorf("%+v: GP fact %d", ins, got)
		}
	}
}
