//go:build linux && amd64

package amd64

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
)

// maskAliasings are register choices for A, B, C and D (FORMS batch B
// masks): distinct, A on each source, equal sources, and REX registers.
var maskAliasings = [][4]uint8{{3, 4, 5, 6}, {3, 3, 5, 6}, {3, 4, 3, 6}, {3, 4, 5, 3}, {3, 4, 4, 6}, {4, 4, 4, 4}, {9, 12, 15, 10}, {12, 9, 12, 9}}

// runMask runs ins with B, C and D loaded from the 16-byte inputs and
// returns A's 16 bytes, or a GP A in the first eight.
func runMask(t *testing.T, ins machine.Instruction, in [3][16]byte) [16]byte {
	t.Helper()
	e := NewByteAssembler(abi.StackNoUse, 0)
	// RDI, RSI and RDX point at B, C and D; RCX at the result.
	for k, r := range []backend.Register{ins.B, ins.C, ins.D} {
		if k > 0 && ins.Arithmetic == op.OpVMaskBits || k > 1 && ins.Arithmetic != op.OpSelect {
			break
		}
		e.Vector(machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpVLoad, A: r, B: []backend.Register{7, 6, 2}[k]})
	}
	if err := machine.Visit(ins, e); err != nil {
		t.Fatalf("%+v: %v", ins, err)
	}
	if backend.IsVectorRegister(ins.A) {
		e.Vector(machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpVStore, A: 1, B: ins.A})
	} else {
		e.Move(0, ins.A)
	}
	e.Ret()
	if e.Err() != nil {
		t.Fatalf("%+v: %v", ins, e.Err())
	}
	if got, want := len(e.Bytes()), VectorSize(ins, abi.StackNoUse, 0); got < want {
		t.Fatalf("%+v: VectorSize %d exceeds the code", ins, want)
	}
	code, err := execution.NewCode(e.Bytes(), execution.CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: slices.Repeat([]abi.Word{{Bits: 64}}, 4)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	var out [16]byte
	onHeap(&in)
	onHeap(&out)
	r, err := code.Call(uintptr(unsafe.Pointer(&in[0])), uintptr(unsafe.Pointer(&in[1])), uintptr(unsafe.Pointer(&in[2])), uintptr(unsafe.Pointer(&out)))
	if err != nil {
		t.Fatal(err)
	}
	if !backend.IsVectorRegister(ins.A) {
		binary.LittleEndian.PutUint64(out[:], uint64(r))
	}
	return out
}

// maskLane reads lane k of bits bits from v.
func maskLane(v [16]byte, bits uint8, k int) uint64 {
	var x uint64
	for j := range int(bits / 8) {
		x |= uint64(v[k*int(bits/8)+j]) << (8 * j)
	}
	return x
}

// maskInputs returns random inputs, equal where registers are (regs is A,
// B, C, D).
func maskInputs(rng *rand.Rand, bits uint8, float bool, regs [4]uint8) [3][16]byte {
	var in [3][16]byte
	edges := []uint64{0, 1, math.MaxUint64, 1 << (bits - 1), 1<<(bits-1) - 1}
	if float && bits == 32 {
		edges = []uint64{0, 1 << 31, 0x7fc00000, 0x7f800000, 0xff800000, uint64(math.Float32bits(1.5)), uint64(math.Float32bits(-2))}
	} else if float {
		edges = []uint64{0, 1 << 63, 0x7ff8000000000000, 0x7ff0000000000000, 0xfff0000000000000, math.Float64bits(1.5), math.Float64bits(-2)}
	}
	for v := range in {
		for k := range int(128 / bits) {
			x := rng.Uint64()
			if rng.IntN(2) == 0 {
				x = edges[rng.IntN(len(edges))]
			}
			if v > 0 && rng.IntN(3) == 0 {
				// Equal lanes make equality and the boundaries matter.
				x = maskLane(in[0], bits, k)
			}
			for j := range int(bits / 8) {
				in[v][k*int(bits/8)+j] = byte(x >> (8 * j))
			}
		}
	}
	for v := 1; v < 3; v++ {
		for j := range v {
			if regs[v+1] == regs[j+1] {
				in[v] = in[j]
			}
		}
	}
	return in
}

func intCondition(cond op.BranchCondition, bits uint8, x, y uint64) bool {
	shift := 64 - bits
	sx, sy := int64(x<<shift)>>shift, int64(y<<shift)>>shift
	ux, uy := x<<shift>>shift, y<<shift>>shift
	return [...]bool{ux == uy, ux != uy, sx < sy, sx >= sy, sx <= sy, sx > sy, ux < uy, ux >= uy, ux <= uy, ux > uy}[cond]
}

func floatCondition(cond op.FloatCondition, bits uint8, x, y uint64) bool {
	a, b := math.Float64frombits(x), math.Float64frombits(y)
	if bits == 32 {
		a, b = float64(math.Float32frombits(uint32(x))), float64(math.Float32frombits(uint32(y)))
	}
	unordered := a != a || b != b
	even := [...]bool{a == b, a < b, a <= b, a > b, a >= b, !unordered, a < b || a > b}[cond/2]
	return even != (cond&1 != 0)
}

// TestMaskForms runs every compare, float compare, mask select and mask
// packing form with each register aliasing against Go.
func TestMaskForms(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	v := backend.VectorRegister
	for n, regs := range maskAliasings {
		for _, bits := range []uint8{8, 16, 32, 64} {
			for cond := op.BranchEqual; cond <= op.BranchAbove; cond++ {
				ins := machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpVCompare, Bits: bits, Imm: uint64(cond), A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
				for range 8 {
					in := maskInputs(rng, bits, false, regs)
					got := runMask(t, ins, in)
					for k := range int(128 / bits) {
						want := uint64(0)
						if intCondition(cond, bits, maskLane(in[0], bits, k), maskLane(in[1], bits, k)) {
							want = math.MaxUint64 >> (64 - bits)
						}
						if g := maskLane(got, bits, k); g != want {
							t.Fatalf("%v: compare %d lanes of %d, cond %d, lane %d: %#x, want %#x (inputs %x)", regs, 128/int(bits), bits, cond, k, g, want, in[:2])
						}
					}
				}
			}
		}
		for _, bits := range []uint8{32, 64} {
			for cond := op.FloatEqual; cond <= op.FloatUnorderedEqual; cond++ {
				ins := machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpVFCompare, Bits: bits, Imm: uint64(cond), A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
				for range 8 {
					in := maskInputs(rng, bits, true, regs)
					got := runMask(t, ins, in)
					for k := range int(128 / bits) {
						want := uint64(0)
						if floatCondition(cond, bits, maskLane(in[0], bits, k), maskLane(in[1], bits, k)) {
							want = math.MaxUint64 >> (64 - bits)
						}
						if g := maskLane(got, bits, k); g != want {
							t.Fatalf("%v: float compare of %d, cond %d, lane %d: %#x, want %#x", regs, bits, cond, k, g, want)
						}
					}
				}
			}
		}
		ins := machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpSelect, Bits: 8, A: v(regs[0]), B: v(regs[1]), C: v(regs[2]), D: v(regs[3])}
		for range 16 {
			in := maskInputs(rng, 8, false, regs)
			got := runMask(t, ins, in)
			for k := range 16 {
				if want := in[0][k]&in[1][k] | ^in[0][k]&in[2][k]; got[k] != want {
					t.Fatalf("%v: select byte %d: %#x, want %#x", regs, k, got[k], want)
				}
			}
		}
		for _, bits := range []uint8{8, 16, 32, 64} {
			ins := machine.Instruction{Op: machine.OpVector, Arithmetic: op.OpVMaskBits, Bits: 32, Imm: uint64(bits), A: backend.Register([]uint8{0, 8, 9, 10, 11}[n%5]), B: v(regs[1])}
			for range 8 {
				in := maskInputs(rng, bits, false, regs)
				for k := range int(128 / bits) {
					if rng.IntN(2) == 0 {
						for j := range int(bits / 8) {
							in[0][k*int(bits/8)+j] = 0xff
						}
					} else {
						for j := range int(bits / 8) {
							in[0][k*int(bits/8)+j] = 0
						}
					}
				}
				out := runMask(t, ins, in)
				got := binary.LittleEndian.Uint64(out[:])
				want := uint64(0)
				for k := range int(128 / bits) {
					if maskLane(in[0], bits, k) != 0 {
						want |= 1 << k
					}
				}
				if got != want {
					t.Fatalf("%v: mask bits of %d-bit lanes: %#x, want %#x", regs, bits, got, want)
				}
			}
		}
	}
}

// onHeap returns p after making it escape to the heap. A test that hands
// generated code (or irinterp) the address of a Go buffer as an integer
// allocates the buffer through it, or passes it the array's address: a
// buffer on the goroutine stack moves when the stack grows during the call,
// and the stores then land in the old stack.
func onHeap[T any](p T) T {
	heapEscape(p)
	return p
}

// heapEscape is called through a variable, so its argument escapes.
var heapEscape = func(any) {}
