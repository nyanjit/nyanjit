//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"math/bits"
	"runtime"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
)

func extractInputs(w uint8) [][]uint64 {
	full := ^uint64(0)
	if w < 64 {
		full = 1<<w - 1
	}
	out := [][]uint64{{0}, {full}, {1}, {1 << (w - 1)}, {0x5555555555555555 & full}, {0xaaaaaaaaaaaaaaaa & full}, {0x123456789abcdef0 & full}, {full >> 1}, {0xfedcba9876543210 & full}}
	if w < 64 {
		// A narrow parameter's upper register bits are not defined.
		for _, v := range [][]uint64{{0xdeadbeef00000000 | 0x89abcdef}, {0xffffffff00000000}, {0x1234567800000000 | full}} {
			out = append(out, v)
		}
	}
	return out
}

func extractShifts(w uint8) []uint8 {
	if w == 32 {
		return []uint8{1, 5, 12, 16, 24, 28, 31}
	}
	return []uint8{1, 5, 12, 31, 32, 33, 52, 60, 63}
}

func lowRun(k int) uint64 {
	if k >= 64 {
		return ^uint64(0)
	}
	return 1<<k - 1
}

// TestExtractLowMasks covers every shift with low-bit-run masks of every
// length that matters, including runs beyond the bits the shift leaves.
func TestExtractLowMasks(t *testing.T) {
	for _, w := range peepWidths() {
		for _, s := range extractShifts(w) {
			for _, k := range []int{1, 2, 3, 5, 8, 12, 16, 20, 27, 31, 32, 33, 40, 52, 63, 64} {
				if k > int(w) {
					continue
				}
				for _, side := range []string{"right", "left"} {
					t.Run(fmt.Sprintf("w%d/s%d/k%d/%s", w, s, k, side), func(t *testing.T) {
						b := n.NewBuilder()
						x := b.ParamBits(w)
						sh := b.ShiftRight(x, s)
						m := b.ConstBits(w, lowRun(k))
						var r n.Value
						if side == "right" {
							r = b.And(sh, m)
						} else {
							r = b.And(m, sh)
						}
						b.Return(b.CastUnsigned(r, 64))
						p, err := b.Finish()
						if err != nil {
							t.Fatal(err)
						}
						peepDiff(t, p, extractInputs(w))
					})
				}
			}
		}
	}
}

// TestExtractOtherMasks covers masks that are not a low-bit run, or that
// are zero, and must stay an ordinary shift and mask.
func TestExtractOtherMasks(t *testing.T) {
	for _, w := range peepWidths() {
		for _, s := range extractShifts(w) {
			for _, mask := range []uint64{0, 2, 5, 0xf0, 0xfffe, 1 << (w - 1), 1<<(w-1) | 1, 0x7fffffff0 & lowRun(int(w)), lowRun(int(w)) &^ 1, 0x80000001} {
				t.Run(fmt.Sprintf("w%d/s%d/m%x", w, s, mask), func(t *testing.T) {
					b := n.NewBuilder()
					x := b.ParamBits(w)
					b.Return(b.CastUnsigned(b.And(b.ShiftRight(x, s), b.ConstBits(w, mask&lowRun(int(w)))), 64))
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					peepDiff(t, p, extractInputs(w))
				})
			}
		}
	}
}

// TestExtractUses puts the shift, the field and their operand to other uses.
func TestExtractUses(t *testing.T) {
	for _, w := range peepWidths() {
		for _, s := range []uint8{3, 12, uint8(w) - 1} {
			k := 1 + bits.Len8(s)*2
			for _, use := range []string{"shift-twice", "field-twice", "operand-after", "var", "branch", "sum", "mask-before", "two-fields", "arith-shift"} {
				t.Run(fmt.Sprintf("w%d/s%d/%s", w, s, use), func(t *testing.T) {
					b := n.NewBuilder()
					x := b.ParamBits(w)
					m := b.ConstBits(w, lowRun(k))
					sh := b.ShiftRight(x, s)
					f := b.And(sh, m)
					var r n.Value
					switch use {
					case "shift-twice":
						r = b.Add(b.CastUnsigned(f, 64), b.CastUnsigned(sh, 64))
					case "field-twice":
						r = b.Add(b.CastUnsigned(f, 64), b.CastUnsigned(b.Mul(f, f), 64))
					case "operand-after":
						r = b.Add(b.CastUnsigned(f, 64), b.CastUnsigned(x, 64))
					case "var":
						v := b.Var(f)
						b.Set(v, b.Add(b.Get(v), x))
						r = b.CastUnsigned(b.Get(v), 64)
					case "branch":
						yes := b.NewLabel()
						b.Branch(b.IsZero(f), yes)
						b.Return(b.CastUnsigned(f, 64))
						b.Bind(yes)
						r = b.Const(99)
					case "sum":
						r = b.CastUnsigned(b.Add(f, b.And(b.ShiftRight(x, s), b.ConstBits(w, lowRun(k+1)))), 64)
					case "mask-before":
						// The mask constant is created between the shift and the And.
						r = b.CastUnsigned(b.Add(f, b.ConstBits(w, 77)), 64)
					case "two-fields":
						g := b.And(b.ShiftRight(x, s/2+1), b.ConstBits(w, lowRun(2)))
						r = b.Add(b.CastUnsigned(f, 64), b.CastUnsigned(g, 64))
					case "arith-shift":
						r = b.CastUnsigned(b.And(b.ShiftRightArithmetic(x, s), m), 64)
					}
					if runtime.GOARCH == "386" {
						// A call returns one word there.
						r = b.CastUnsigned(b.CastUnsigned(r, 32), 64)
					}
					b.Return(r)
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					peepDiff(t, p, extractInputs(w))
				})
			}
		}
	}
}

// TestExtractPageCheck is the nyanvm page check: (x >> 12) & 0x7ffffff
// compared and used.
func TestExtractPageCheck(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("32-bit")
	}
	b := n.NewBuilder()
	x := b.ParamBits(64)
	y := b.ParamBits(64)
	page := b.And(b.ShiftRight(x, 12), b.ConstBits(64, 0x7ffffff))
	end := b.And(b.ShiftRight(b.Add(x, y), 12), b.ConstBits(64, 0x7ffffff))
	yes := b.NewLabel()
	b.Branch(b.Compare(page, ir.BranchEqual, end), yes)
	b.Return(b.Const(1))
	b.Bind(yes)
	b.Return(b.Add(page, end))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	peepDiff(t, p, [][]uint64{{0, 0}, {0x1000, 0x1000}, {0xfffffff000, 5}, {^uint64(0), 1}, {0x7ffffff000, 0x1000}, {1 << 40, 1 << 39}})
}
