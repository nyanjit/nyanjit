//go:build linux && arm64

package arm64_test

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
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

// TestNEONFloatLaneExecution runs every float lane form on the host against
// floatLane, for both lane widths and register alias arrangements.
func TestNEONFloatLaneExecution(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	aliases := [][3]uint8{{3, 4, 5}, {4, 4, 5}, {5, 4, 5}, {3, 4, 4}, {31, 30, 17}}
	for _, o := range []op.Opcode{op.OpFAdd, op.OpFSub, op.OpFMul, op.OpFDiv, op.OpFMin, op.OpFMax, op.OpFSqrt, op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned} {
		unary := o == op.OpFSqrt || o == op.OpFFromSigned || o == op.OpFFromUnsigned || o == op.OpFToSigned || o == op.OpFToUnsigned
		// Only float results may differ in a NaN's payload.
		floatResult := !unary || o == op.OpFSqrt
		for _, bits := range []uint8{32, 64} {
			for _, regs := range aliases {
				for semantics := range uint64(2) {
					if semantics == 1 && o != op.OpFToSigned && o != op.OpFToUnsigned {
						continue
					}
					ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, Imm: semantics, A: backend.VectorRegister(regs[0]), B: backend.VectorRegister(regs[1]), C: backend.VectorRegister(regs[2])}
					for range 30 {
						var in [2][16]byte
						for v := range in {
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
								if o == op.OpFFromSigned || o == op.OpFFromUnsigned {
									x = r.Uint64() >> r.IntN(64)
								}
								putLane(in[v][:], bits, k, x)
							}
						}
						if regs[2] == regs[1] {
							in[1] = in[0]
						}
						got := runFloatLanes(t, ins, unary, in)
						for k := range int(128 / bits) {
							x, y := lane(in[0][:], bits, k), lane(in[1][:], bits, k)
							want, g := floatLane(o, bits, x, y), lane(got[:], bits, k)
							nan := func(v uint64) bool {
								if bits == 32 {
									return math.IsNaN(float64(math.Float32frombits(uint32(v))))
								}
								return math.IsNaN(math.Float64frombits(v))
							}
							if g != want && !(floatResult && nan(want) && nan(g)) {
								t.Fatalf("%v %d-bit lanes %v: lane %d of %#x, %#x: %#x, want %#x", o, bits, regs, k, x, y, g, want)
							}
						}
					}
				}
			}
		}
	}
}

func lane(v []byte, bits uint8, k int) uint64 {
	if bits == 32 {
		return uint64(binary.LittleEndian.Uint32(v[4*k:]))
	}
	return binary.LittleEndian.Uint64(v[8*k:])
}

func putLane(v []byte, bits uint8, k int, x uint64) {
	if bits == 32 {
		binary.LittleEndian.PutUint32(v[4*k:], uint32(x))
	} else {
		binary.LittleEndian.PutUint64(v[8*k:], x)
	}
}

// runFloatLanes loads V(b) and V(c) from the inputs, runs ins and returns
// V(a).
func runFloatLanes(t *testing.T, ins machine.Instruction, unary bool, in [2][16]byte) [16]byte {
	t.Helper()
	a, b, c := uint32(backend.VectorNumber(ins.A)), uint32(backend.VectorNumber(ins.B)), uint32(backend.VectorNumber(ins.C))
	code := binary.LittleEndian.AppendUint32(nil, 0x3dc00000|b) // ldr qB, [x0]
	if !unary && c != b {
		code = binary.LittleEndian.AppendUint32(code, 0x3dc00400|c) // ldr qC, [x0, #16]
	}
	asm := arm64.NewByteAssembler(abi.StackNoUse, 0)
	if err := asm.Vector(ins); err != nil {
		t.Fatalf("%+v: %v", ins, err)
	}
	if n := arm64.VectorSize(ins, abi.StackNoUse, 0); n != len(asm.Bytes()) {
		t.Fatalf("%+v: VectorSize %d, encoded %d", ins, n, len(asm.Bytes()))
	}
	code = append(code, asm.Bytes()...)
	code = binary.LittleEndian.AppendUint32(code, 0x3d800800|a) // str qA, [x0, #32]
	code = binary.LittleEndian.AppendUint32(code, 0xd65f03c0)   // ret
	program, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: slices.Repeat([]abi.Word{{Bits: 64}}, 1)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer program.Close()
	var buf [48]byte
	copy(buf[:16], in[0][:])
	copy(buf[16:32], in[1][:])
	if _, err := program.Call(uintptr(unsafe.Pointer(&buf))); err != nil {
		t.Fatal(err)
	}
	return [16]byte(buf[32:48])
}
