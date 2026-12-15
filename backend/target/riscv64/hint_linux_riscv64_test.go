//go:build linux && riscv64

package riscv64

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestHintExecutes runs f() uintptr { hint; r = 42; hint; hint; return r }
// for each kind, natively or under QEMU user mode.
func TestHintExecutes(t *testing.T) {

	result := NewPolicy(abi.C, abi.StackPlatform).ResultRegister()
	for _, c := range hintCases {
		b := NewByteAssembler(abi.StackPlatform, 0)
		pc := 0
		visit := func(i machine.Instruction) {
			b.SetPC(pc)
			if err := machine.Visit(i, b); err != nil {
				t.Fatal(err)
			}
			pc += PhysicalSize(i, abi.StackPlatform, 0)
		}
		hint := machine.Instruction{Op: machine.OpHint, Imm: uint64(c.kind)}
		visit(hint)
		visit(machine.Instruction{Op: machine.OpConst, A: result, Imm: 42})
		visit(hint)
		visit(hint)
		visit(machine.Instruction{Op: machine.OpReturn})
		if err := b.Err(); err != nil {
			t.Fatal(err)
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
