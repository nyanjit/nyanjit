package loong64

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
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
	if n := testing.AllocsPerRun(1000, func() { e.plan = e.plan[:0]; e.rrr(0x00108000, "add.d", 3, 4, 5) }); n != 0 {
		t.Fatalf("byte emission boxed register names: %g allocations", n)
	}
	before := append([]byte(nil), e.Bytes()...)
	if e.plan[0].text != nil {
		t.Fatal("byte assembler retained listing operands")
	}
	x := NewTextAssembler(abi.StackPlatform, 0)
	x.rrr(0x00108000, "add.d", 3, 4, 5)
	first, second := x.Text(), x.Text()
	if first != second || !strings.Contains(first, "add.d r3, r4, r5") || !bytes.Equal(before, x.Bytes()) {
		t.Fatal("rendering changed retained code or text")
	}
}

func TestAssemblerRecordingAfterReset(t *testing.T) {
	b := NewByteAssembler(abi.StackPlatform, 0)
	x := NewTextAssembler(abi.StackPlatform, 0)
	for _, a := range []*ByteAssembler{b, x.ByteAssembler} {
		a.Jump(3)
		if a.Err() == nil || len(a.Bytes()) != 0 {
			t.Fatal("accepted unaligned branch")
		}
		a.Reset()
		a.Constant(4, 0x123456789abcdef0)
		a.Reset()
		a.Ret()
		if a.Err() != nil || len(a.plan) != 1 || (a.plan[0].text != nil) != (a != b) {
			t.Fatal("reset changed recording mode")
		}
	}
	if !bytes.Equal(b.Bytes(), x.Bytes()) || strings.Count(x.Text(), "\n") != 1 {
		t.Fatalf("after reset: %x %x %q", b.Bytes(), x.Bytes(), x.Text())
	}
}
