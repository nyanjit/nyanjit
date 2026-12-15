//go:build linux && ppc64le

package ppc64

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestHintExecutes runs f() uintptr { hint; r = 42; hint; hint; return r }
// for each kind, under QEMU user mode on the CPU model it is given.
func TestHintExecutes(t *testing.T) {

	emitter := hintEmitter(t, abi.PPC64Power8)
	profile, _ := abi.NewPPC64Profile("ppc64le", abi.C)
	policy, err := NewPolicy(profile, abi.StackPlatform)
	if err != nil {
		t.Fatal(err)
	}
	result := policy.ResultRegister()
	for _, c := range hintCases {
		var natives []Instruction
		expand := func(i machine.Instruction) {
			sequence, err := emitter.Expand(i, 4*len(natives))
			if err != nil {
				t.Fatal(err)
			}
			natives = append(natives, sequence...)
		}
		hint := machine.Instruction{Op: machine.OpHint, Imm: uint64(c.kind)}
		expand(hint)
		expand(machine.Instruction{Op: machine.OpConst, A: result, Imm: 42})
		expand(hint)
		expand(hint)
		expand(machine.Instruction{Op: machine.OpReturn})
		b := NewByteAssembler()
		for _, n := range natives {
			if err := b.Visit(n); err != nil {
				t.Fatal(err)
			}
		}
		code, err := execution.NewCode(b.Bytes(), execution.CodeOptions{ABI: abi.C, Foreign: true}, nil)
		if errors.Is(err, execution.ErrUnsupported) {
			t.Skip("no C-call provider")
		}
		if err != nil {
			t.Fatal(err)
		}
		for range 1000 {
			got, err := code.Call()
			if err != nil || got != 42 {
				t.Fatalf("kind %d: got %d, %v", c.kind, got, err)
			}
		}
		code.Close()
	}
}
