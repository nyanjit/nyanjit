//go:build linux && amd64

package amd64

import (
	"math/rand/v2"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// integerLane is the reference for a lane shift, minimum or maximum of
// bits-wide lanes x and y (y unused by shifts, whose count is count).
func integerLane(o op.Opcode, bits uint8, count uint64, x, y uint64) uint64 {
	mask := ^uint64(0) >> (64 - bits)
	sx, sy := int64(x<<(64-bits))>>(64-bits), int64(y<<(64-bits))>>(64-bits)
	switch o {
	case op.OpShiftLeft, op.OpShiftRight:
		if count >= uint64(bits) {
			return 0
		}
		if o == op.OpShiftLeft {
			return x << count & mask
		}
		return x >> count
	case op.OpShiftRightArithmetic:
		count = min(count, uint64(bits)-1)
		return uint64(sx>>count) & mask
	case op.OpRotateLeft, op.OpRotateRight:
		count %= uint64(bits)
		if o == op.OpRotateRight {
			count = (uint64(bits) - count) % uint64(bits)
		}
		return (x<<count | x>>((uint64(bits)-count)%uint64(bits))) & mask
	case op.OpMinSigned:
		return uint64(min(sx, sy)) & mask
	case op.OpMaxSigned:
		return uint64(max(sx, sy)) & mask
	case op.OpMinUnsigned:
		return min(x, y)
	case op.OpMaxUnsigned:
		return max(x, y)
	}
	panic("operation")
}

func integerLanes(r *rand.Rand, bits uint8) [16]byte {
	var v [16]byte
	edges := []uint64{0, 1, ^uint64(0), 1 << (bits - 1), 1<<(bits-1) - 1, 0x80, 0x7f, 0x8000, 0x7fff, 0x80000000, 0x7fffffff}
	for k := range int(128 / bits) {
		x := r.Uint64()
		if r.IntN(2) == 0 {
			x = edges[r.IntN(len(edges))]
		}
		for j := range int(bits / 8) {
			v[k*int(bits/8)+j] = byte(x >> (8 * j))
		}
	}
	return v
}

// TestIntegerLaneForms runs the SSE2 immediate shifts, rotations, integer
// minimum and maximum and saturating narrowing with each register aliasing
// against Go, and checks that the forms SSE2 lacks are not encoded.
func TestIntegerLaneForms(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 17))
	v := backend.VectorRegister
	encoded := func(o op.Opcode, bits uint8) bool {
		switch o {
		case op.OpShiftLeft, op.OpShiftRight, op.OpRotateLeft, op.OpRotateRight:
			return bits >= 16
		case op.OpShiftRightArithmetic:
			return bits == 16 || bits == 32
		case op.OpMinSigned, op.OpMaxSigned:
			return bits <= 32
		case op.OpMinUnsigned, op.OpMaxUnsigned:
			return bits == 8
		case op.OpVNarrowSigned:
			return bits <= 16
		case op.OpVNarrowUnsigned:
			return bits == 8
		}
		return false
	}
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, o := range []op.Opcode{op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight, op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned, op.OpVNarrowSigned, op.OpVNarrowUnsigned} {
			ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, Imm: 3, A: v(3), B: v(4), C: v(5)}
			if got := VectorSize(ins, 0, 0) != 0; got != encoded(o, bits) {
				t.Fatalf("%v of %d-bit lanes: encoded %v, want %v", o, bits, got, encoded(o, bits))
			}
		}
		for _, regs := range maskAliasings {
			for _, o := range []op.Opcode{op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight} {
				if !encoded(o, bits) {
					continue
				}
				for count := uint64(0); count <= uint64(bits)+2; count++ {
					ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, Imm: count, A: v(regs[0]), B: v(regs[1]), C: v(regs[1])}
					x := integerLanes(r, bits)
					// runMask also loads C, which may be B's register.
					in := [3][16]byte{x, x}
					got := runMask(t, ins, in)
					for k := range int(128 / bits) {
						x := maskLane(in[0], bits, k)
						if g, want := maskLane(got, bits, k), integerLane(o, bits, count, x, 0); g != want {
							t.Fatalf("%v of %d-bit lanes by %d %v: lane %d of %#x: %#x, want %#x", o, bits, count, regs, k, x, g, want)
						}
					}
				}
			}
			for _, o := range []op.Opcode{op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned} {
				if !encoded(o, bits) {
					continue
				}
				ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
				for range 20 {
					in := [3][16]byte{integerLanes(r, bits), integerLanes(r, bits)}
					if regs[2] == regs[1] {
						in[1] = in[0]
					}
					got := runMask(t, ins, in)
					for k := range int(128 / bits) {
						x, y := maskLane(in[0], bits, k), maskLane(in[1], bits, k)
						if g, want := maskLane(got, bits, k), integerLane(o, bits, 0, x, y); g != want {
							t.Fatalf("%v of %d-bit lanes %v: lane %d of %#x, %#x: %#x, want %#x", o, bits, regs, k, x, y, g, want)
						}
					}
				}
			}
			for _, o := range []op.Opcode{op.OpVNarrowSigned, op.OpVNarrowUnsigned} {
				if !encoded(o, bits) {
					continue
				}
				ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
				wide := 2 * bits
				for range 20 {
					in := [3][16]byte{integerLanes(r, wide), integerLanes(r, wide)}
					if regs[2] == regs[1] {
						in[1] = in[0]
					}
					got := runMask(t, ins, in)
					n := int(64 / bits)
					for k := range 2 * n {
						x := maskLane(in[k/n], wide, k%n)
						sx := int64(x<<(64-wide)) >> (64 - wide)
						lo, hi := -int64(1)<<(bits-1), int64(1)<<(bits-1)-1
						if o == op.OpVNarrowUnsigned {
							lo, hi = 0, int64(1)<<bits-1
						}
						want := uint64(min(max(sx, lo), hi)) & (^uint64(0) >> (64 - bits))
						if g := maskLane(got, bits, k); g != want {
							t.Fatalf("%v to %d-bit lanes %v: lane %d of %#x: %#x, want %#x", o, bits, regs, k, x, g, want)
						}
					}
				}
			}
		}
	}
}
