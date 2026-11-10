package ppc64

import (
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestRegisterViews(t *testing.T) {
	for n := range uint32(32) {
		f, v, s := registerViews[fpr][n], registerViews[vr][n], registerViews[vsr][n]
		if f.file != s.file || f.index != s.index || f.file != v.file || f.index == v.index || v.index != uint8(n+32) {
			t.Fatalf("bad alias at %d", n)
		}
	}
	if validRegister(raZero, 0) || !validRegister(gpr, 0) {
		t.Fatal("r0 overlay")
	}
	profile, _ := abi.NewPPC64Profile("ppc64le", abi.C)
	emitter, _ := NewEmitter(profile, abi.StackPlatform)
	for _, ins := range []machine.Instruction{
		{Op: machine.OpLoad64, A: 3}, {Op: machine.OpLoadAddress, A: 3, C: 4, Imm: 1},
		{Op: machine.OpStore64, B: 3}, {Op: machine.OpSelect, A: 3, B: 4, C: 5},
		{Op: machine.OpShiftBy, A: 3, B: 4, Bits: 64, Arithmetic: op.OpShiftLeft},
	} {
		if _, err := emitter.Expand(ins, 0); err == nil || !strings.Contains(err.Error(), "overlaid register") || !strings.Contains(err.Error(), "raZero") {
			t.Fatalf("%+v: %v", ins, err)
		}
		if emitter.Size(ins) != 0 {
			t.Fatal("rejected overlay has size")
		}
	}
}

func TestRegisterViewsPreserveIntentionalZero(t *testing.T) {
	profile, _ := abi.NewPPC64Profile("ppc64le", abi.C)
	emitter, _ := NewEmitter(profile, abi.StackPlatform)
	source, err := emitter.Expand(machine.Instruction{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAdd, Bits: 64, A: 3, B: 0, Imm: 1, PreserveFlags: true}, 0)
	if err != nil || len(source) != 1 || source[0].Op != Addic || source[0].B != 0 {
		t.Fatalf("r0 source: %+v, %v", source, err)
	}
	constant, err := emitter.Expand(machine.Instruction{Op: machine.OpConst, A: 3, Imm: 42}, 0)
	if err != nil || len(constant) != 1 || constant[0].Op != Addi || constant[0].B != 0 {
		t.Fatalf("literal zero: %+v, %v", constant, err)
	}
	if _, err = Encode(constant[0]); err != nil {
		t.Fatal(err)
	}
	if text := instructionText(constant[0]); text != "li r3, 42" {
		t.Fatal(text)
	}
}
