package amd64_test

import (
	"bytes"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/amd64"
)

func TestPackedEncodings(t *testing.T) {
	avx, err := (abi.CPUProfile{Extensions: []string{"avx"}}).Resolved("amd64")
	if err != nil {
		t.Fatal(err)
	}
	v := backend.VectorRegister
	for _, tc := range []struct {
		ins  machine.Instruction
		code []byte
	}{
		{machine.Instruction{Op: machine.OpIntrinsic, Imm: uint64(intrinsic.RCPPS), Bits: 32, A: v(3), B: v(4)}, []byte{0x0f, 0x53, 0xdc}},
		{machine.Instruction{Op: machine.OpIntrinsic, Imm: uint64(intrinsic.RSQRTPS), Bits: 32, A: v(9), B: v(12)}, []byte{0x45, 0x0f, 0x52, 0xcc}},
		{machine.Instruction{Op: machine.OpVZeroUpper}, []byte{0xc5, 0xf8, 0x77}},
		{machine.Instruction{Op: machine.OpVZeroAll}, []byte{0xc5, 0xfc, 0x77}},
	} {
		i := tc.ins
		a := amd64.NewByteAssembler(abi.StackPlatform, 0).WithCPU(avx)
		text := amd64.NewTextAssembler(abi.StackPlatform, 0).WithCPU(avx)
		if err := a.Vector(i); err != nil || !bytes.Equal(a.Bytes(), tc.code) {
			t.Fatalf("%v: %x %v", i, a.Bytes(), err)
		}
		if err := text.Vector(i); err != nil || text.AssembledSize() != len(tc.code) || amd64.PhysicalSizeWithCPU(i, abi.StackPlatform, avx, 0) != len(tc.code) {
			t.Fatal(i, err)
		}
		if i.Op == machine.OpIntrinsic {
			if amd64.VectorSize(i, abi.StackPlatform, 0) != len(tc.code) {
				t.Fatal(i)
			}
			i.Bits = 64
		}
		if amd64.NewByteAssembler(abi.StackPlatform, 0).Vector(i) == nil || amd64.PhysicalSize(i, abi.StackPlatform, 0) != 0 {
			t.Fatal("accepted invalid or unavailable form", i)
		}
	}
}
