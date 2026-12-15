package arm64_test

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/arm64"
)

// TestScaledInstructionGNUAssemblerWords checks OpScaled's 32- and 64-bit
// forms against words assembled with GNU as on the arm64 host, through
// machine's dispatch, and the forms it rejects.
func TestScaledInstructionGNUAssemblerWords(t *testing.T) {
	for _, test := range []struct {
		ins  machine.Instruction
		word uint32
		text string
	}{
		{machine.Instruction{Op: machine.OpScaled, Bits: 64, B: 1, C: 2, Imm: 4, SignedIndex: true}, 0x8b22c820, "add x0, x1, w2, sxtw #2"},
		{machine.Instruction{Op: machine.OpLoadAddress, Bits: 16, B: 1, C: 2, Imm: 1, SignedIndex: true}, 0x7862c820, "ldrh w0, [x1, w2, sxtw]"},
		{machine.Instruction{Op: machine.OpLoadAddress, Bits: 32, B: 1, C: 2, Imm: 4, SignedIndex: true}, 0xb862d820, "ldr w0, [x1, w2, sxtw #2]"},
		{machine.Instruction{Op: machine.OpLoadAddress, Bits: 64, B: 1, C: 2, Imm: 8, SignedIndex: true}, 0xf862d820, "ldr x0, [x1, w2, sxtw #3]"},
		{machine.Instruction{Op: machine.OpScaled, Bits: 32, A: 1, B: 2, C: 3, Imm: 4}, 0x0b030841, "add w1, w2, w3, lsl #2"},
		{machine.Instruction{Op: machine.OpScaled, Bits: 32, A: 0, B: 30, C: 31, Imm: 1 << 31}, 0x0b1f7fc0, "add w0, w30, wzr, lsl #31"},
		{machine.Instruction{Op: machine.OpScaled, Bits: 32, A: 5, B: 6, C: 7, Imm: 1}, 0x0b0700c5, "add w5, w6, w7, lsl #0"},
		{machine.Instruction{Op: machine.OpScaled, Bits: 64, A: 1, B: 2, C: 3, Imm: 8}, 0x8b030c41, "add x1, x2, x3, lsl #3"},
		{machine.Instruction{Op: machine.OpScaled, A: 1, B: 2, C: 3, Imm: 8}, 0x8b030c41, "add x1, x2, x3, lsl #3"},
	} {
		bytes := arm64.NewByteAssembler(abi.StackNoUse, 0)
		text := arm64.NewTextAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(test.ins, bytes); err != nil {
			t.Fatalf("%+v: %v", test.ins, err)
		}
		if err := machine.Visit(test.ins, text); err != nil {
			t.Fatalf("%+v: %v", test.ins, err)
		}
		if len(bytes.Bytes()) != 4 || binary.LittleEndian.Uint32(bytes.Bytes()) != test.word {
			t.Errorf("%+v: got %x, want %#x", test.ins, bytes.Bytes(), test.word)
		}
		if got := strings.TrimSpace(text.Text()); !strings.EqualFold(got, "0000  "+test.text) {
			t.Errorf("%+v: text %q, want %q", test.ins, got, test.text)
		}
	}
	for _, ins := range []machine.Instruction{
		{Op: machine.OpScaled, Bits: 64, A: 31, Imm: 4, SignedIndex: true},
		{Op: machine.OpScaled, Bits: 64, B: 31, Imm: 4, SignedIndex: true},
		{Op: machine.OpScaled, Bits: 64, Imm: 32, SignedIndex: true},
		{Op: machine.OpLoadAddress, Bits: 16, Imm: 2, SignedIndex: true},
		{Op: machine.OpLoadAddress, Bits: 64, Imm: 4, SignedIndex: true},
		{Op: machine.OpLoadAddress, Bits: 32, Imm: 8, SignedIndex: true},
		{Op: machine.OpScaled, Bits: 32, A: 1, B: 2, C: 3, Imm: 1 << 32},
		{Op: machine.OpScaled, Bits: 16, A: 1, B: 2, C: 3, Imm: 4},
		{Op: machine.OpScaled, Bits: 32, A: 1, B: 2, C: 3, Imm: 3},
	} {
		bytes := arm64.NewByteAssembler(abi.StackNoUse, 0)
		if err := machine.Visit(ins, bytes); err == nil && bytes.Err() == nil {
			t.Errorf("%+v: accepted", ins)
		}
	}
}
