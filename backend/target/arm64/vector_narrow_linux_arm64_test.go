//go:build linux && arm64

package arm64_test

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

func laneBits(v []byte, bits uint8, k int) uint64 {
	var x uint64
	for j := range int(bits / 8) {
		x |= uint64(v[k*int(bits/8)+j]) << (8 * j)
	}
	return x
}

// TestNEONIntegerLaneExecution runs immediate shifts and rotations of every
// lane width and count, integer minimum and maximum, and saturating
// narrowing, with each register alias arrangement, against Go.
func TestNEONIntegerLaneExecution(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 17))
	aliases := [][3]uint8{{3, 4, 5}, {4, 4, 5}, {5, 4, 5}, {3, 4, 4}, {4, 4, 4}, {29, 28, 27}}
	v := backend.VectorRegister
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, regs := range aliases {
			for _, o := range []op.Opcode{op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight} {
				for count := uint64(0); count <= uint64(bits)+2; count++ {
					ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, Imm: count, A: v(regs[0]), B: v(regs[1])}
					in := [2][16]byte{integerLanes(r, bits)}
					got := runFloatLanes(t, ins, true, in)
					for k := range int(128 / bits) {
						x := laneBits(in[0][:], bits, k)
						if g, want := laneBits(got[:], bits, k), integerLane(o, bits, count, x, 0); g != want {
							t.Fatalf("%v of %d-bit lanes by %d %v: lane %d of %#x: %#x, want %#x", o, bits, count, regs, k, x, g, want)
						}
					}
				}
			}
			for _, o := range []op.Opcode{op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned} {
				ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
				for range 20 {
					in := [2][16]byte{integerLanes(r, bits), integerLanes(r, bits)}
					if regs[2] == regs[1] {
						in[1] = in[0]
					}
					got := runFloatLanes(t, ins, false, in)
					for k := range int(128 / bits) {
						x, y := laneBits(in[0][:], bits, k), laneBits(in[1][:], bits, k)
						if g, want := laneBits(got[:], bits, k), integerLane(o, bits, 0, x, y); g != want {
							t.Fatalf("%v of %d-bit lanes %v: lane %d of %#x, %#x: %#x, want %#x", o, bits, regs, k, x, y, g, want)
						}
					}
				}
			}
			if bits == 64 {
				continue
			}
			for _, o := range []op.Opcode{op.OpVNarrowSigned, op.OpVNarrowUnsigned} {
				ins := machine.Instruction{Op: machine.OpVector, Arithmetic: o, Bits: bits, A: v(regs[0]), B: v(regs[1]), C: v(regs[2])}
				wide := 2 * bits
				for range 20 {
					in := [2][16]byte{integerLanes(r, wide), integerLanes(r, wide)}
					if regs[2] == regs[1] {
						in[1] = in[0]
					}
					got := runFloatLanes(t, ins, false, in)
					n := int(64 / bits)
					for k := range 2 * n {
						x := laneBits(in[k/n][:], wide, k%n)
						sx := int64(x<<(64-wide)) >> (64 - wide)
						lo, hi := -int64(1)<<(bits-1), int64(1)<<(bits-1)-1
						if o == op.OpVNarrowUnsigned {
							lo, hi = 0, int64(1)<<bits-1
						}
						want := uint64(min(max(sx, lo), hi)) & (^uint64(0) >> (64 - bits))
						if g := laneBits(got[:], bits, k); g != want {
							t.Fatalf("%v to %d-bit lanes %v: lane %d of %#x: %#x, want %#x", o, bits, regs, k, x, g, want)
						}
					}
				}
			}
		}
	}
}
