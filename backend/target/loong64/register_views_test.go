package loong64

import (
	"bytes"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

func TestRegisterViews(t *testing.T) {
	for n := range uint32(32) {
		for _, f := range []registerField{fieldVR, fieldXR} {
			a, b := registerViews[fieldFP][n], registerViews[f][n]
			if a.file != b.file || a.index != b.index || a.name == b.name {
				t.Fatalf("alias %d/%d", f, n)
			}
		}
		if !validRegister(fieldGP, n) {
			t.Fatal(n)
		}
	}
	if registerViews[fieldGP][0].file != 2 {
		t.Fatal("r0 is fixed zero")
	}
}

func TestByteEmissionNamesDoNotAllocate(t *testing.T) {
	e := NewByteAssembler(abi.StackPlatform, 0)
	e.plan = make([]concrete, 0, 1)
	if n := testing.AllocsPerRun(1000, func() { e.plan = e.plan[:0]; e.rrr(0x00108000, "add.d", 3, 4, 5) }); n > 2 {
		t.Fatalf("byte emission boxed register names: %g allocations", n)
	}
	before := append([]byte(nil), e.Bytes()...)
	first, second := e.Text(), e.Text()
	if first != second || !strings.Contains(first, "add.d r3, r4, r5") || !bytes.Equal(before, e.Bytes()) {
		t.Fatal("rendering changed retained code or text")
	}
}
