package i386

import (
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
)

func TestRegisterViewsFloatDomain(t *testing.T) {
	for n := range 256 {
		r := backend.Register(n)
		want := n < len(registerViews[gp32]) ||
			backend.IsVectorRegister(r) && int(backend.VectorNumber(r)) < len(registerViews[xmmField])
		if got := validFloatRegisters(r); got != want {
			t.Fatalf("register %d: valid=%v, want %v", n, got, want)
		}
	}
}

func TestRegisterViews(t *testing.T) {
	for n := range uint32(8) {
		a, b := registerViews[gp32][n], registerViews[gp16][n]
		if a.file != b.file || a.index != b.index {
			t.Fatal("word alias")
		}
		if validRegister(gp8rex, n) {
			t.Fatal("386 cannot use REX")
		}
		benc, tenc := NewByteAssembler(abi.StackPlatform), NewTextAssembler(abi.StackPlatform)
		benc.Store8(0, backend.Register(n))
		tenc.Store8(0, backend.Register(n))
		if (benc.Err() == nil) != (n < 4) || (tenc.Err() == nil) != (n < 4) {
			t.Fatalf("byte %d: %v/%v", n, benc.Err(), tenc.Err())
		}
		if n >= 4 && (!strings.Contains(benc.Err().Error(), "overlaid register") || !strings.Contains(tenc.Err().Error(), "gp8")) {
			t.Fatal("missing overlay context")
		}
	}
	if registerViews[x87st][0].file == registerViews[xmmField][0].file || registerName(x87st, 0) != "ST(0)" {
		t.Fatal("x87 is not XMM storage")
	}
}
