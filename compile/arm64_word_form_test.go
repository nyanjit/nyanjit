package compile

import (
	"runtime"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestARM64MulAddResultWidth(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline until the baseline engine has arm64 MADD W fusion (TODO.md)
	for _, width := range []uint8{32, 64} {
		p := &ir.Program{Arity: 3, Result: 5, Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: width}, {Op: ir.OpParam, Bits: width}, {Op: ir.OpParam, Bits: width},
			{Op: ir.OpMul, Bits: width, A: 0, B: 1}, {Op: ir.OpAdd, Bits: width, A: 3, B: 2}, {Op: ir.OpCastUnsigned, Bits: 64, A: 4},
		}}
		u, err := lowerUnit(p, TargetSpec{Architecture: "arm64"}, Func{ABI: abi.C, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		reg := "madd W"
		if width == 64 {
			reg = "madd X"
		}
		if !strings.Contains(listing, reg) {
			t.Errorf("width %d missing %s:\n%s", width, reg, listing)
		}
		found := false
		for i := range u.physical.code.count() {
			if u.physical.code.opAt(i) == machine.OpMulAdd {
				found = true
			}
		}
		if !found {
			t.Fatal("multiply-add not selected")
		}
		if runtime.GOARCH != "arm64" || runtime.GOOS != "linux" {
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
		for _, in := range [][3]uint32{{0xffffffff, 2, 1}, {0x80000000, 3, 5}, {123456789, 97, 37}, {7, 9, 1}} {
			got, e := code.Call(uintptr(in[0]), uintptr(in[1]), uintptr(in[2]))
			want := uint64(in[0])*uint64(in[1]) + uint64(in[2])
			if width == 32 {
				want = uint64(uint32(want))
			}
			if e != nil || uint64(got) != want {
				t.Errorf("width %d input %x: got %x, %v, want %x", width, in, got, e, want)
			}
		}
		code.Close()
	}
}

func TestARM64WordSignResultWidth(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline until the baseline engine has arm64 W-form sign extensions (TODO.md)
	for _, from := range []uint64{8, 16} {
		for _, result := range []uint8{32, 64} {
			p := &ir.Program{Arity: 1, Result: 2, Instructions: []ir.Instruction{
				{Op: ir.OpParam, Bits: 32}, {Op: ir.OpSignExtend, Bits: result, A: 0, Imm: from}, {Op: ir.OpCastUnsigned, Bits: 64, A: 1},
			}}
			u, err := lowerUnit(p, TargetSpec{Architecture: "arm64"}, Func{ABI: abi.C, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			view := "sbfm W"
			if result == 64 {
				view = "sbfm X"
			}
			if !strings.Contains(listing, view) {
				t.Errorf("from %d result %d: missing %s:\n%s", from, result, view, listing)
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
			for _, x := range []uint64{0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0xffffffff, 0xdeadbeef80000081} {
				shift := 64 - from
				signed := uint64(int64(x<<shift) >> shift)
				want := signed
				if result == 32 {
					want = uint64(uint32(signed))
				}
				got, e := code.Call(uintptr(x))
				if e != nil || uint64(got) != want {
					t.Errorf("from %d result %d input %x: got %x, %v, want %x", from, result, x, got, e, want)
				}
			}
			code.Close()
		}
	}
}
