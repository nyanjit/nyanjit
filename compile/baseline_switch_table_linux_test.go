//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package compile_test

import (
	"fmt"
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// switchTableCase is a switch of a w-bit selector over cases, where
// target gives case i's label among targets labels, or -1 for the default
// (a hole).
type switchTableCase struct {
	name    string
	w       uint8
	cases   int
	targets int
	target  func(int) int
}

func (c switchTableCase) String() string { return fmt.Sprintf("%s/w%d/n%d", c.name, c.w, c.cases) }

func switchTableCases() []switchTableCase {
	var out []switchTableCase
	for _, w := range []uint8{8, 16, 32, 64} {
		out = append(out,
			switchTableCase{"dense", w, 16, 16, func(i int) int { return i }},
			switchTableCase{"holes", w, 40, 40, func(i int) int {
				if i%5 == 3 {
					return -1
				}
				return i
			}},
			switchTableCase{"runs", w, 64, 9, func(i int) int { return (i / 3) % 9 }},
			switchTableCase{"large", w, 1000, 50, func(i int) int { return (i * 7) % 50 }},
		)
	}
	// Every value of an 8-bit selector has a case, and cases past the
	// width are unreachable.
	out = append(out,
		switchTableCase{"full", 8, 256, 64, func(i int) int { return i % 64 }},
		switchTableCase{"past", 8, 300, 64, func(i int) int { return (i + 1) % 64 }},
		switchTableCase{"sparse", 64, 100, 8, func(i int) int { return i / 13 }},
	)
	return out
}

// program returns c's switch on its first parameter; each target and the
// default return a distinct function of the second.
func (c switchTableCase) program(t *testing.T) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	selector, x := b.ParamBits(c.w), b.ParamBits(64)
	labels := make([]n.Label, c.targets)
	for i := range labels {
		labels[i] = b.NewLabel()
	}
	otherwise := b.NewLabel()
	list := make([]n.Label, c.cases)
	for i := range list {
		if k := c.target(i); k >= 0 {
			list[i] = labels[k]
		} else {
			list[i] = otherwise
		}
	}
	b.Switch(selector, list, otherwise)
	for i, l := range labels {
		b.Bind(l)
		b.Return(b.Add(b.Mul(x, b.ConstBits(64, uint64(2*i+3))), b.ConstBits(64, uint64(i))))
	}
	b.Bind(otherwise)
	b.Return(b.Xor(x, b.ConstBits(64, 0x5555)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// selectors are the selector values a switch of c is run with: below, in
// and above the range, the holes, the top of the width, values that are
// negative as signed, and 64-bit values whose low half is in range.
func (c switchTableCase) selectors() []uint64 {
	mask := ^uint64(0) >> (64 - c.w)
	set := map[uint64]bool{}
	add := func(v uint64) { set[v&mask] = true }
	for _, v := range []int{0, 1, 2, 3, 7, 8, c.cases / 2, c.cases - 2, c.cases - 1, c.cases, c.cases + 1, c.cases + 100} {
		if v >= 0 {
			add(uint64(v))
		}
	}
	for i := 0; i < c.cases && i < 64; i++ {
		add(uint64(i))
	}
	for _, v := range []uint64{mask, mask - 1, mask >> 1, mask>>1 + 1, 1 << 32, 1<<32 + 1, 1<<32 + uint64(c.cases) - 1, 1 << 63, ^uint64(0) - uint64(c.cases)} {
		add(v)
	}
	out := make([]uint64, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	return out
}

// TestSwitchTableDifferential runs dense, holed, run-coalesced, large and
// full-width switches of 8- to 64-bit selectors at both tiers, plain and
// where control flow hardens hardened, against the IR interpreter, on
// selectors at and around the bounds. A narrow selector is also passed with
// set upper bits, which the entry clears.
func TestSwitchTableDifferential(t *testing.T) {
	t.Run("symbol", valueTableSymbol)
	t.Run("values", func(t *testing.T) {
		constantTableDifferential(t, compile.Func{ABI: abi.C, MinValueTableCases: 3, MinJumpTableRanges: 3}, 7, 259)
	})
	t.Run("small jumps", func(t *testing.T) {
		constantTableDifferential(t, compile.Func{ABI: abi.C, MinJumpTableRanges: 1}, 1, 2, 7)
	})
	for _, c := range switchTableCases() {
		p := c.program(t)
		mask := ^uint64(0) >> (64 - c.w)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, harden := range []bool{false, true} {
				if harden && !hardensControl() {
					continue
				}
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Harden: harden})
				if err != nil {
					t.Fatalf("%v tier %d harden %v: %v", c, tier, harden, err)
				}
				for _, s := range c.selectors() {
					x := uint64(0x1234567)
					want, err := irinterp.Run(p, []uint64{s, x}, nil)
					if err != nil {
						t.Fatal(err)
					}
					arg := s
					if c.w < 32 && strconv.IntSize == 64 {
						arg |= ^mask &^ (1 << 63) // garbage the entry clears
					}
					var args []uintptr
					if c.w == 64 {
						args = execution.Words(arg, x)
					} else {
						args = execution.Words(uintptr(arg), x)
					}
					lo, hi, err := code.CallPair(args...)
					if err != nil {
						t.Fatal(err)
					}
					got := uint64(lo)
					if strconv.IntSize == 32 {
						got |= uint64(hi) << 32
					}
					if got != want.Lo {
						t.Errorf("%v tier %d harden %v selector %#x = %#x, want %#x", c, tier, harden, s, got, want.Lo)
					}
				}
				code.Close()
			}
		}
	}
}

// switchLoopProgram is a bytecode-style loop: each iteration steps an LCG,
// takes a selector from its top bits (about a third of them above the
// cases), switches over cases distinct targets and updates an accumulator
// in each, then joins. The Vars live across the switch give its edges
// moves.
func switchLoopProgram(t *testing.T, w uint8, cases int) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	seed, iters := b.ParamBits(64), b.ParamBits(64)
	acc, st, i := b.Var(b.ConstBits(64, 1)), b.Var(seed), b.Var(b.ConstBits(64, 0))
	head, next, otherwise, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Bind(head)
	b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, iters), done)
	s := b.Add(b.Mul(b.Get(st), b.ConstBits(64, 6364136223846793005)), b.ConstBits(64, 1442695040888963407))
	b.Set(st, s)
	shift := uint8(64 - 1)
	for 1<<(64-shift) < cases*3/2 {
		shift--
	}
	sel := b.ShiftRight(s, shift)
	if w < 64 {
		sel = b.CastUnsigned(sel, w)
	}
	labels := make([]n.Label, cases)
	for k := range labels {
		labels[k] = b.NewLabel()
	}
	b.Switch(sel, labels, otherwise)
	for k, l := range labels {
		b.Bind(l)
		b.Set(acc, b.Add(b.Mul(b.Get(acc), b.ConstBits(64, 31)), b.ConstBits(64, uint64(k))))
		if k%7 == 3 {
			b.Set(i, b.Add(b.Get(i), b.ConstBits(64, 1)))
		}
		b.Jump(next)
	}
	b.Bind(otherwise)
	b.Set(acc, b.Xor(b.Get(acc), b.ConstBits(64, 5)))
	b.Bind(next)
	b.Set(i, b.Add(b.Get(i), b.ConstBits(64, 1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Get(acc))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestSwitchTableLoop runs switchLoopProgram at both tiers against the IR
// interpreter.
func TestSwitchTableLoop(t *testing.T) {
	for _, w := range []uint8{8, 32, 64} {
		for _, cases := range []int{8, 20, 64, 170} {
			if w == 8 && cases > 128 {
				continue
			}
			p := switchLoopProgram(t, w, cases)
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatalf("w%d n%d tier %d: %v", w, cases, tier, err)
				}
				for _, seed := range []uint64{1, 0x9e3779b97f4a7c15, 12345} {
					want, err := irinterp.Run(p, []uint64{seed, 500}, nil)
					if err != nil {
						t.Fatal(err)
					}
					lo, hi, err := code.CallPair(execution.Words(seed, uint64(500))...)
					if err != nil {
						t.Fatal(err)
					}
					got := uint64(lo)
					if strconv.IntSize == 32 {
						got |= uint64(hi) << 32
					}
					if got != want.Lo {
						t.Errorf("w%d n%d tier %d seed %#x = %#x, want %#x", w, cases, tier, seed, got, want.Lo)
					}
				}
				code.Close()
			}
		}
	}
}

func constantTableDifferential(t *testing.T, f compile.Func, sizes ...int) {
	for _, width := range []uint8{8, 16, 32, 64} {
		for _, bits := range []uint8{8, 16, 32, 64} {
			for _, size := range sizes {
				p := constantSwitch(t, width, bits, size)
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					spec := compile.TargetSpec{Tier: tier}
					code, err := n.Compile(p, spec, f)
					if err != nil {
						t.Fatalf("selector %d result %d count %d tier %v: %v", width, bits, size, tier, err)
					}
					for _, raw := range []uint64{0, 1, 2, 3, 6, 7, 8, 127, 255, 256, 258, 259, 260, 1<<32 | 3, ^uint64(0)} {
						x := raw & (^uint64(0) >> (64 - width))
						want, err := irinterp.Run(p, []uint64{x}, nil)
						if err != nil {
							t.Fatal(err)
						}
						args := execution.Words(uintptr(raw))
						if width == 64 {
							args = execution.Words(x)
						}
						lo, hi, err := code.CallPair(args...)
						got := uint64(lo)
						if strconv.IntSize == 32 && bits == 64 {
							got |= uint64(hi) << 32
						}
						if err != nil || got != want.Lo {
							t.Fatalf("selector %d result %d count %d tier %v input %#x got %#x (%v) want %#x", width, bits, size, tier, raw, got, err, want.Lo)
						}
					}
					code.Close()
				}
			}
		}
	}
}

// The entry stores through a symbol, then switches to constant returns.
func valueTableSymbol(t *testing.T) {
	// Keep all five slots valid even if a faulty table lookup uses cell.
	cell := new([5]uint64)
	var pin runtime.Pinner
	pin.Pin(cell)
	defer pin.Unpin()
	b := n.NewBuilder()
	sel := b.ParamBits(32)
	b.Store64(b.Symbol("cell"), b.Add(b.CastUnsigned(sel, 64), b.Const(5)))
	labels := []n.Label{b.NewLabel(), b.NewLabel(), b.NewLabel()}
	b.Switch(sel, []n.Label{labels[0], labels[1], labels[2], labels[1]}, labels[2])
	for i, l := range labels {
		b.Bind(l)
		b.Return(b.Const(uint64(100 + i)))
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	addr := uint64(uintptr(unsafe.Pointer(cell)))
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		u, err := lowerUnit(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, MinValueTableCases: 1})
		if err != nil {
			t.Fatal(err)
		}
		if tier == compile.TierBaseline && !u.Report().MayReadMemory() {
			t.Errorf("tier %v: missing table load", tier)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tpl.Bind(execution.Symbols{"cell": addr})
		if err != nil {
			t.Fatal(err)
		}
		for sel := uint64(0); sel < 6; sel++ {
			want, err := irinterp.Run(p, []uint64{sel}, &irinterp.Options{Symbols: map[string]uint64{"cell": addr}})
			if err != nil {
				t.Fatal(err)
			}
			cell[0] = 0
			got, err := code.Call(uintptr(sel))
			if err != nil || !want.Matches(uint64(got), 0) || cell[0] != sel+5 {
				l, _ := u.Listing()
				t.Errorf("tier %v sel %d: got %#x want %v cell %d\n%s", tier, sel, got, want, cell[0], l)
			}
		}
		code.Close()
	}
}
