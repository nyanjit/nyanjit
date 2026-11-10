package amd64

import (
	"strings"
	"testing"

	"golang.org/x/arch/x86/x86asm"
)

func TestRegisterViews(t *testing.T) {
	for n := range uint32(16) {
		for _, f := range []registerField{gp32, gp16, gp8rex} {
			a, b := registerViews[gp64][n], registerViews[f][n]
			if a.file != b.file || a.index != b.index || b.offset != 0 {
				t.Fatalf("alias %d/%d", f, n)
			}
		}
	}
	for n := uint32(4); n < 8; n++ {
		v := registerViews[gp8][n]
		if v.valid || v.index != uint8(n-4) || v.offset != 8 || registerViews[gp8rex][n].index != uint8(n) {
			t.Fatal("byte overlay")
		}
	}
	for reg := uint8(0); reg < 16; reg++ {
		for rm := uint8(0); rm < 16; rm++ {
			code := byteRR(reg, rm, 0x38)
			inst, err := x86asm.Decode(code, 64)
			if err != nil {
				t.Fatal(err)
			}
			for i, n := range []uint8{rm, reg} {
				if !strings.EqualFold(strings.NewReplacer("SPB", "SPL", "BPB", "BPL", "SIB", "SIL", "DIB", "DIL").Replace(inst.Args[i].String()), registerName(gp8rex, uint32(n))) {
					t.Fatalf("%x: %v, operand %d wants %s", code, inst, i, registerName(gp8rex, uint32(n)))
				}
			}
		}
	}
}
