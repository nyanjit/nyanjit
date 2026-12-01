//go:build linux && amd64

package amd64

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// floatLaneEdges are binary64 values every float lane test mixes in: zeros
// of both signs, infinities, NaN, integer range limits and fractions.
var floatLaneEdges = []float64{0, math.Copysign(0, -1), math.Inf(1), math.Inf(-1), math.NaN(), 1, -1, 0.5, -2.5, 2147483647, 2147483648, -2147483649, 4294967296, 9.3e18, 1.9e19, -9.3e18, 1e-40, 3.4e38}

// floatLane is the reference for float lane operation o on one lane of
// bits bits (x, y as raw lane bits): the result's bits.
func floatLane(o op.Opcode, bits uint8, x, y uint64) uint64 {
	f := func(v uint64) float64 {
		if bits == 32 {
			return float64(math.Float32frombits(uint32(v)))
		}
		return math.Float64frombits(v)
	}
	out := func(v float64) uint64 {
		if bits == 32 {
			return uint64(math.Float32bits(float32(v)))
		}
		return math.Float64bits(v)
	}
	a, b := f(x), f(y)
	if bits == 32 {
		// Arithmetic on binary32 rounds once, as float32.
		fa, fb := float32(a), float32(b)
		switch o {
		case op.OpFAdd:
			return uint64(math.Float32bits(fa + fb))
		case op.OpFSub:
			return uint64(math.Float32bits(fa - fb))
		case op.OpFMul:
			return uint64(math.Float32bits(fa * fb))
		case op.OpFDiv:
			return uint64(math.Float32bits(fa / fb))
		}
	}
	switch o {
	case op.OpFAdd:
		return out(a + b)
	case op.OpFSub:
		return out(a - b)
	case op.OpFMul:
		return out(a * b)
	case op.OpFDiv:
		return out(a / b)
	case op.OpFSqrt:
		return out(math.Sqrt(a))
	case op.OpFMin, op.OpFMax:
		switch {
		case a != a || b != b:
			return out(math.NaN())
		case a == b:
			// -0 orders below +0.
			if (o == op.OpFMin) == math.Signbit(a) {
				return out(a)
			}
			return out(b)
		case (a < b) == (o == op.OpFMin):
			return out(a)
		}
		return out(b)
	case op.OpFFromSigned:
		if bits == 32 {
			return uint64(math.Float32bits(float32(int32(x))))
		}
		return math.Float64bits(float64(int64(x)))
	case op.OpFFromUnsigned:
		if bits == 32 {
			return uint64(math.Float32bits(float32(uint32(x))))
		}
		return math.Float64bits(float64(x))
	case op.OpFToSigned, op.OpFToUnsigned:
		lo, hi := -math.Ldexp(1, int(bits)-1), math.Ldexp(1, int(bits)-1)
		if o == op.OpFToUnsigned {
			lo, hi = 0, math.Ldexp(1, int(bits))
		}
		t := math.Trunc(a)
		mask := ^uint64(0) >> (64 - bits)
		switch {
		case a != a:
			return 0
		case t <= lo:
			return uint64(int64(lo)) & mask
		case t >= hi && o == op.OpFToUnsigned:
			return mask
		case t >= hi:
			return mask >> 1
		case o == op.OpFToUnsigned:
			return uint64(t) & mask
		}
		return uint64(int64(t)) & mask
	}
	panic("operation")
}

// TestFloatLaneForms runs every SSE2 float lane form with each register
// aliasing against floatLane; ConversionNative takes CVTTPS2DQ's 0x80000000
// for NaN and out-of-range lanes. The forms SSE2 lacks must be rejected.
func TestFloatLaneForms(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	v := backend.VectorRegister
	type form struct {
		o         op.Opcode
		bits      uint8
		semantics uint64
	}
	var forms []form
	for _, o := range []op.Opcode{op.OpFAdd, op.OpFSub, op.OpFMul, op.OpFDiv, op.OpFMin, op.OpFMax, op.OpFSqrt} {
		forms = append(forms, form{o, 32, 0}, form{o, 64, 0})
	}
	forms = append(forms, form{op.OpFFromSigned, 32, 0}, form{op.OpFFromUnsigned, 32, 0}, form{op.OpFToSigned, 32, 0}, form{op.OpFToSigned, 32, 1})
	for _, rejected := range []form{{op.OpFFromSigned, 64, 0}, {op.OpFFromUnsigned, 64, 0}, {op.OpFToSigned, 64, 0}, {op.OpFToUnsigned, 32, 0}, {op.OpFToUnsigned, 64, 0}} {
		ins := machine.Instruction{Op: machine.OpVector, Arithmetic: rejected.o, Bits: rejected.bits, A: v(3), B: v(4)}
		if VectorSize(ins, 0, 0) != 0 {
			t.Errorf("%v of %d-bit lanes is encoded", rejected.o, rejected.bits)
		}
	}
	for _, f := range forms {
		unary := isUnaryFloat(f.o)
		bits := f.bits
		for _, regs := range maskAliasings {
			ins := machine.Instruction{Op: machine.OpVector, Arithmetic: f.o, Bits: bits, Imm: f.semantics, A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
			for range 20 {
				var in [3][16]byte
				for n := range 2 {
					for k := range int(128 / bits) {
						var x uint64
						switch e := floatLaneEdges[r.IntN(len(floatLaneEdges))]; {
						case r.IntN(3) == 0:
							x = r.Uint64()
						case bits == 32:
							x = uint64(math.Float32bits(float32(e)))
						default:
							x = math.Float64bits(e)
						}
						if f.o == op.OpFFromSigned || f.o == op.OpFFromUnsigned {
							x = r.Uint64() >> r.IntN(64)
						}
						for j := range int(bits / 8) {
							in[n][k*int(bits/8)+j] = byte(x >> (8 * j))
						}
					}
				}
				if regs[2] == regs[1] {
					in[1] = in[0]
				}
				got := runMask(t, ins, in)
				for k := range int(128 / bits) {
					x, y := maskLane(in[0], bits, k), maskLane(in[1], bits, k)
					want, g := floatLane(f.o, bits, x, y), maskLane(got, bits, k)
					if f.semantics == 1 {
						a := float64(math.Float32frombits(uint32(x)))
						if a != a || math.Trunc(a) >= 2147483648 || math.Trunc(a) < -2147483648 {
							want = 0x80000000
						}
					}
					nan := func(v uint64) bool {
						if bits == 32 {
							return math.IsNaN(float64(math.Float32frombits(uint32(v))))
						}
						return math.IsNaN(math.Float64frombits(v))
					}
					floatResult := !unary || f.o == op.OpFSqrt
					if g != want && !(floatResult && nan(want) && nan(g)) {
						t.Fatalf("%v %d-bit lanes %v: lane %d of %#x, %#x: %#x, want %#x", f.o, bits, regs, k, x, y, g, want)
					}
				}
			}
		}
	}
}
