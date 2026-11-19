package arm64

import (
	"encoding/binary"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func TestFMOVImmediatePatterns(t *testing.T) {
	for _, width := range []uint8{32, 64} {
		for sign := 0; sign < 2; sign++ {
			for exponent := -3; exponent <= 4; exponent++ {
				for m := 0; m < 16; m++ {
					x := math.Ldexp(float64(16+m)/16, exponent)
					if sign != 0 {
						x = -x
					}
					var value uint64
					if width == 32 {
						value = uint64(math.Float32bits(float32(x)))
					} else {
						value = math.Float64bits(x)
					}
					ins := machine.Instruction{Op: machine.OpConst, A: backend.VectorRegister(1), Bits: width, Imm: value}
					b := NewByteAssembler(abi.StackNoUse, 0)
					txt := NewTextAssembler(abi.StackNoUse, 0)
					if err := machine.Visit(ins, b); err != nil {
						t.Fatalf("width=%d value=%g: %v", width, x, err)
					}
					if err := machine.Visit(ins, txt); err != nil {
						t.Fatal(err)
					}
					if len(b.Bytes()) != 4 || PhysicalSize(ins, abi.StackNoUse, 0) != 4 || txt.AssembledSize() != 4 || !strings.Contains(txt.Text(), "fmov ") {
						t.Fatalf("width=%d value=%g bytes=%x text=%q", width, x, b.Bytes(), txt.Text())
					}
					biased := 127 + exponent
					if width == 64 {
						biased = 1023 + exponent
					}
					imm := uint32(sign<<7 | ((biased>>2)&1)<<6 | (biased&3)<<4 | m)
					want := uint32(0x1e201000) | imm<<13 | 1
					if width == 64 {
						want |= 0x400000
					}
					if ModifiedFlags(ins) != 0 || len(ImplicitWrites(ins)) != 0 {
						t.Fatalf("unexpected flags or implicit writes: %+v", ins)
					}
					if got := binary.LittleEndian.Uint32(b.Bytes()); got != want {
						t.Fatalf("got %08x want %08x", got, want)
					}
					encoded := uint64(binary.LittleEndian.Uint32(b.Bytes())>>13) & 255
					signBit, b6 := encoded>>7, (encoded>>6)&1
					exp := (encoded >> 4) & 3
					var decoded uint64
					if width == 32 {
						exp |= ((b6 ^ 1) << 7) | (b6 * 0x7c)
						decoded = signBit<<31 | exp<<23 | (encoded&15)<<19
					} else {
						exp |= ((b6 ^ 1) << 10) | (b6 * 0x3fc)
						decoded = signBit<<63 | exp<<52 | (encoded&15)<<48
					}
					if decoded != value {
						t.Fatalf("decoded %x want %x", decoded, value)
					}
					// Every bit below the four kept fraction bits must be zero.
					low := 48
					if width == 32 {
						low = 19
					}
					for bit := 0; bit < low; bit++ {
						if _, ok := floatImmediate(width, value^1<<bit); ok {
							t.Fatalf("width=%d value=%g: accepted with bit %d set", width, x, bit)
						}
					}
				}
			}
		}
	}
	for _, v := range []float64{0, math.Copysign(0, -1), 0.0625, 32, math.Inf(1), math.Inf(-1), math.NaN(), math.SmallestNonzeroFloat64, math.Float64frombits(math.Float64bits(15.5) + 1)} {
		rejected := []machine.Instruction{{Op: machine.OpConst, A: backend.VectorRegister(0), Bits: 64, Imm: math.Float64bits(v)}}
		if v != math.SmallestNonzeroFloat64 && math.Float64frombits(math.Float64bits(15.5)+1) != v {
			rejected = append(rejected, machine.Instruction{Op: machine.OpConst, A: backend.VectorRegister(0), Bits: 32, Imm: uint64(math.Float32bits(float32(v)))})
		}
		for _, ins := range rejected {
			b := NewByteAssembler(abi.StackNoUse, 0)
			if err := machine.Visit(ins, b); err == nil || PhysicalSize(ins, abi.StackNoUse, 0) != 0 {
				t.Fatalf("unexpected acceptance %g at %d bits", v, ins.Bits)
			}
		}
	}
}

func TestFMOVImmediateExhaustive32(t *testing.T) {
	if os.Getenv("NYANJIT_EXHAUST_FMOV") != "1" {
		t.Skip("set NYANJIT_EXHAUST_FMOV=1 for the full 2^32 sweep")
	}
	accepted := 0
	for x := uint64(0); x <= math.MaxUint32; x++ {
		if _, ok := floatImmediate(32, x); ok {
			accepted++
		}
	}
	if accepted != 256 {
		t.Fatalf("accepted %d patterns, want 256", accepted)
	}
}

func TestFMOVImmediateRandom64(t *testing.T) {
	expected := make(map[uint64]bool, 256)
	for sign := 0; sign < 2; sign++ {
		for e := -3; e <= 4; e++ {
			for m := 0; m < 16; m++ {
				x := math.Ldexp(float64(16+m)/16, e)
				if sign != 0 {
					x = -x
				}
				expected[math.Float64bits(x)] = true
			}
		}
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 1000000; i++ {
		x := rng.Uint64()
		_, got := floatImmediate(64, x)
		if got != expected[x] {
			t.Fatalf("random pattern %016x: got %v", x, got)
		}
	}
	for x := range expected {
		for _, v := range []uint64{x - 1, x, x + 1} {
			_, got := floatImmediate(64, v)
			if got != expected[v] {
				t.Fatalf("neighbor %016x: got %v", v, got)
			}
		}
	}
}
