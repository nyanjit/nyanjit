//go:build linux && ppc64le

package ppc64

import (
	"math/bits"
	"math/rand"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func TestReverseBytesExecutes(t *testing.T) {
	host, err := HostCPU()
	if err != nil {
		t.Fatal(err)
	}
	for _, cpu := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		if host < cpu {
			continue
		}
		for _, w := range []uint8{16, 32, 64} {
			for _, alias := range []bool{false, true} {
				e := testFlagEmitter(t, cpu)
				b := NewByteAssembler()
				source := machine.Instruction{Op: machine.OpMove, A: 4, B: 3}
				if alias {
					source.A = 3
				}
				for _, ins := range []machine.Instruction{
					source, {Op: machine.OpReverseBytes, Bits: w, A: 3, B: source.A}, {Op: machine.OpReturn},
				} {
					seq, err := e.Expand(ins, b.AssembledSize())
					if err != nil {
						t.Fatal(err)
					}
					for _, native := range seq {
						if err := b.Visit(native); err != nil {
							t.Fatal(err)
						}
					}
				}
				code, err := execution.NewCode(b.Bytes(), execution.CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: slices.Repeat([]abi.Word{{Bits: 64}}, 1)}}, nil)
				if err != nil {
					t.Fatal(err)
				}
				random := rand.New(rand.NewSource(7))
				for i := 0; i < 1024; i++ {
					x := random.Uint64()
					want := bits.ReverseBytes64(x)
					if w == 32 {
						want = uint64(bits.ReverseBytes32(uint32(x)))
					}
					if w == 16 {
						want = uint64(bits.ReverseBytes16(uint16(x)))
					}
					got, err := code.Call(uintptr(x))
					if err != nil || uint64(got) != want {
						t.Fatalf("CPU %s width %d alias %v input %#x: %#x, %v; want %#x", cpu, w, alias, x, got, err, want)
					}
				}
				if err := code.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestReverseBytesPOWER10LanesExecute(t *testing.T) {
	host, err := HostCPU()
	if err != nil {
		t.Fatal(err)
	}
	if host < abi.PPC64Power10 {
		t.Skip("POWER10 required")
	}
	for _, test := range []struct {
		op    Opcode
		width uint8
	}{
		{Brd, 64}, {Brw, 32}, {Brh, 16},
	} {
		b := NewByteAssembler()
		for _, ins := range []Instruction{{Op: test.op, A: 3, B: 3}, {Op: Blr}} {
			if err := b.Visit(ins); err != nil {
				t.Fatal(err)
			}
		}
		code, err := execution.NewCode(b.Bytes(), execution.CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: slices.Repeat([]abi.Word{{Bits: 64}}, 1)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		random := rand.New(rand.NewSource(9))
		for i := 0; i < 256; i++ {
			x := random.Uint64()
			var want uint64
			// Independently reverse each lane, including upper lanes that
			// the portable operation clears.
			for start := uint8(0); start < 64; start += test.width {
				for byteIndex := uint8(0); byteIndex < test.width/8; byteIndex++ {
					v := (x >> (start + 8*byteIndex)) & 255
					want |= v << (start + test.width - 8 - 8*byteIndex)
				}
			}
			got, err := code.Call(uintptr(x))
			if err != nil || uint64(got) != want {
				t.Fatalf("width %d input %#x: %#x, %v; want %#x", test.width, x, got, err, want)
			}
		}
		if err := code.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
