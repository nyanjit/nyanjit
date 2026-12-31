//go:build nyanjit_crypto

package arm64

import (
	"encoding/binary"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestAESForms checks each AES word against GNU as (as
// -march=armv8-a+crypto), its listing and arm64asm's reading, and that a
// profile without "aes", a destructive form whose destination is not its
// state, and a lane width other than 8 are rejected.
func TestAESForms(t *testing.T) {
	v := func(n int) backend.Register { return backend.Register(64 + n) }
	aes, err := (abi.CPUProfile{Extensions: []string{"aes"}}).Resolved("arm64")
	if err != nil {
		t.Fatal(err)
	}
	sha, err := (abi.CPUProfile{Extensions: []string{"sha1", "sha2", "pmull"}}).Resolved("arm64")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ins    machine.Instruction
		word   uint32
		text   string
		decode string
	}{
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(3), B: v(3), C: v(4), Imm: uint64(intrinsic.AESE)}, 0x4e284883, "aese v3.16b, v4.16b", "AESE V3.16B, V4.16B"},
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(3), B: v(3), C: v(4), Imm: uint64(intrinsic.AESD)}, 0x4e285883, "aesd v3.16b, v4.16b", "AESD V3.16B, V4.16B"},
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(3), B: v(4), Imm: uint64(intrinsic.AESMC)}, 0x4e286883, "aesmc v3.16b, v4.16b", "AESMC V3.16B, V4.16B"},
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(3), B: v(4), Imm: uint64(intrinsic.AESIMC)}, 0x4e287883, "aesimc v3.16b, v4.16b", "AESIMC V3.16B, V4.16B"},
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(0), B: v(0), C: v(31), Imm: uint64(intrinsic.AESE)}, 0x4e284be0, "aese v0.16b, v31.16b", "AESE V0.16B, V31.16B"},
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(31), B: v(0), Imm: uint64(intrinsic.AESMC)}, 0x4e28681f, "aesmc v31.16b, v0.16b", "AESMC V31.16B, V0.16B"},
		// The fused pair: AESMC in place.
		{machine.Instruction{Op: machine.OpIntrinsic, Bits: 8, A: v(7), B: v(7), Imm: uint64(intrinsic.AESIMC)}, 0x4e2878e7, "aesimc v7.16b, v7.16b", "AESIMC V7.16B, V7.16B"},
	} {
		b := NewByteAssembler(abi.StackNoUse, 0).WithCPU(aes)
		if err := machine.Visit(tc.ins, b); err != nil || b.Err() != nil {
			t.Fatalf("%s: %v %v", tc.text, err, b.Err())
		}
		code := b.Bytes()
		if len(code) != 4 || binary.LittleEndian.Uint32(code) != tc.word {
			t.Errorf("%s: % x, want %#08x", tc.text, code, tc.word)
			continue
		}
		if got := wordFormsDecode(t, code); got != tc.decode {
			t.Errorf("%s: arm64asm %q, want %q", tc.text, got, tc.decode)
		}
		x := NewTextAssembler(abi.StackNoUse, 0).WithCPU(aes)
		if err := machine.Visit(tc.ins, x); err != nil || x.Text() != "0000  "+tc.text+"\n" {
			t.Errorf("listing %q, %v; want %q", x.Text(), err, tc.text)
		}
		if n := PhysicalSizeWithCPU(tc.ins, abi.StackNoUse, aes, 0); n != 4 {
			t.Errorf("%s: size %d", tc.text, n)
		}
		if n := PhysicalSizeWithCPU(tc.ins, abi.StackNoUse, sha, 0); n != 0 {
			t.Errorf("%s without aes: size %d", tc.text, n)
		}
		b = NewByteAssembler(abi.StackNoUse, 0).WithCPU(sha)
		if machine.Visit(tc.ins, b) == nil && b.Err() == nil {
			t.Errorf("%s assembled without aes", tc.text)
		}
	}
	for _, ins := range []machine.Instruction{
		{Op: machine.OpIntrinsic, Bits: 8, A: v(3), B: v(4), C: v(5), Imm: uint64(intrinsic.AESE)},
		{Op: machine.OpIntrinsic, Bits: 8, A: v(3), B: v(4), C: v(5), Imm: uint64(intrinsic.AESD)},
		{Op: machine.OpIntrinsic, Bits: 32, A: v(3), B: v(3), C: v(4), Imm: uint64(intrinsic.AESE)},
		{Op: machine.OpIntrinsic, Bits: 32, A: v(3), B: v(4), Imm: uint64(intrinsic.AESMC)},
		{Op: machine.OpIntrinsic, Bits: 8, A: 3, B: 3, C: v(4), Imm: uint64(intrinsic.AESE)},
	} {
		if n := PhysicalSizeWithCPU(ins, abi.StackNoUse, aes, 0); n != 0 {
			t.Errorf("%+v: size %d, want rejected", ins, n)
		}
	}
}
