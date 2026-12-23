package compile

import "testing"

// TestPinSpanBits checks spanFree and spanMark against a bit-by-bit model
// for spans within and across words.
func TestPinSpanBits(t *testing.T) {
	t.Run("Sparse", sparsePinBlocks)
	spans := [][2]int32{{0, 0}, {0, 63}, {63, 63}, {63, 64}, {1, 62}, {64, 64}, {60, 130}, {127, 128}, {0, 191}, {190, 191}}
	for _, first := range spans {
		for _, second := range spans {
			occ := make([]uint64, 3)
			spanMark(occ, first[0], first[1])
			for b := range int32(192) {
				if got, want := occ[b/64]&(1<<(b%64)) != 0, first[0] <= b && b <= first[1]; got != want {
					t.Fatalf("spanMark %v: block %d marked %v, want %v", first, b, got, want)
				}
			}
			want := second[1] < first[0] || first[1] < second[0]
			if got := spanFree(occ, second[0], second[1]); got != want {
				t.Errorf("spanFree %v after %v = %v, want %v", second, first, got, want)
			}
		}
	}
}

// The first two owners have intersecting layout spans but no common
// block. A third owner writes where the second is live. Cross a word
// boundary in both block numbers and part numbers.
func sparsePinBlocks(t *testing.T) {
	var e baselineEngine
	e.blocks = make([]bBlock, 130)
	e.partVar = make([]int32, 66)
	a := &e.alloc
	a.pinBW = 3
	defs := a.resetPartLiveness(len(e.blocks), 2)
	defs[2*1] = 1
	a.partIn[2*129] = 1
	defs[2*63+1] = 1
	a.partIn[2*64+1] = 1
	defs[2*64+1] = 2
	a.pinOcc = make([]uint64, 2*a.pinBW)
	a.pinReg = make([]int8, len(e.partVar))
	e.partSpans(defs)
	blocks := e.pinBlockSets(defs)
	for _, p := range []int32{0, 64, 65} {
		e.pinSparsePart(p, []int8{19, 20}, blocks)
	}
	if a.pinReg[0] != 19 || a.pinReg[64] != 19 || a.pinReg[65] != 20 {
		t.Fatalf("got parts in %d, %d, %d", a.pinReg[0], a.pinReg[64], a.pinReg[65])
	}
	// General constants take the registers no part has, one each, while
	// there are any.
	a.pinOcc = append(a.pinOcc, make([]uint64, 2*a.pinBW)...)
	consts := []bConst{{reg: noReg}, {reg: noReg}, {reg: noReg}}
	n := 0
	for k := range consts {
		e.pinIntConst(&consts[k], []int8{19, 20, 21, 22}, &n, 4, true, true)
	}
	if consts[0].reg != 21 || consts[1].reg != 22 || consts[2].reg != noReg {
		t.Fatalf("got constants in %d, %d, %d", consts[0].reg, consts[1].reg, consts[2].reg)
	}
}
