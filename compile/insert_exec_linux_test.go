//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// insertShape describes one bit-field store: the field of k bits at bit s
// of a W-bit word at p, merged at R bits.
type insertShape struct {
	W, R, s, k uint8
	// field: "shl-and" And(Shl(v, s), M); "and-shl" Shl(And(v, m), s);
	// "and" And(v, M) at s 0; "shl" Shl(v, s) reaching the top bit;
	// "shr-and" And(ShiftRight(v, s2), M) at s 0 (a later access);
	// "holes" And(Shl(v, s), M) with bit s+1 of M clear, and "above"
	// And(v, M) with M at bit s, neither of which is an insert.
	field string
	// keep: "exact" ~M at R bits; "cut" ~M at W bits; "extra" and
	// "missing" one bit more or less, which must not fold.
	keep     string
	swap     bool // Or(field, kept)
	constArg bool // the And's constant first
	use      string
	vBits    uint8 // the source parameter's width
	narrow   bool  // the source goes through an 8-bit cast first
	load64   bool  // old is a 64-bit Load8 (W 8, R 64)
}

func (c insertShape) String() string {
	return fmt.Sprintf("W%d/R%d/s%d/k%d/%s/%s/swap=%v/c=%v/%s/v%d/n=%v/l=%v", c.W, c.R, c.s, c.k, c.field, c.keep, c.swap, c.constArg, c.use, c.vBits, c.narrow, c.load64)
}

func lowMask(n uint8) uint64 {
	if n >= 64 {
		return ^uint64(0)
	}
	return 1<<n - 1
}

// folds reports whether the shape is a bit-field insert that fieldInsert
// must recognize, and whether that is decided: a field wider than its
// source is no insert of the source, but the merge may still be the
// insert of old's low bits into the shifted source.
func (c insertShape) folds() (fold, decided bool) {
	switch {
	case c.field == "holes" || c.field == "above" || c.use == "branch":
		// Not an insert, or the kept And in another block.
		return false, true
	case c.narrow && c.field != "shr-and" && c.k > 8:
		return false, true
	case c.field != "shr-and" && c.vBits < c.R && c.k > c.vBits:
		return false, false
	}
	return c.keep == "exact" || c.keep == "cut", true
}

// build returns the program: store the merged field at p, and return the
// word read back plus, by use, another value.
func (c insertShape) build() (*ir.SealedProgram, error) {
	b := n.NewBuilder()
	p := b.ParamNative()
	v := b.ParamBits(c.vBits)
	and := func(x n.Value, m uint64, w uint8) n.Value {
		if c.constArg {
			return b.And(b.ConstBits(w, m), x)
		}
		return b.And(x, b.ConstBits(w, m))
	}
	if c.narrow {
		v = b.CastUnsigned(v, 8)
	}
	w := b.CastUnsigned(v, c.R)
	mask := lowMask(c.k) << c.s & lowMask(c.R)
	if c.field == "holes" {
		mask &^= 2 << c.s
	}
	var shifted, part n.Value
	switch c.field {
	case "shl-and":
		shifted = w
		if c.s != 0 {
			shifted = b.ShiftLeft(w, c.s)
		}
		part = and(shifted, mask, c.R)
	case "and-shl":
		shifted = and(w, lowMask(c.k), c.R)
		part = shifted
		if c.s != 0 {
			part = b.ShiftLeft(shifted, c.s)
		}
	case "and", "above":
		shifted = w
		part = and(w, mask, c.R)
	case "holes":
		shifted = b.ShiftLeft(w, c.s)
		part = and(shifted, mask, c.R)
	case "shl":
		shifted = b.ShiftLeft(w, c.s)
		part = shifted
	case "shr-and":
		shifted = b.ShiftRight(w, 3)
		part = and(shifted, mask, c.R)
	}
	keep := ^mask & lowMask(c.R)
	switch c.keep {
	case "cut":
		keep = ^mask & lowMask(c.W)
	case "extra":
		keep |= 1 << c.s
	case "missing":
		// A bit old may hold, outside the field.
		low := keep & lowMask(c.W)
		keep &^= low & -low
	}
	var old n.Value
	if c.load64 {
		old = b.Load8(p)
	} else {
		old = b.CastUnsigned(b.LoadBits(p, c.W), c.R)
	}
	kept := and(old, keep, c.R)
	var x n.Value
	if c.swap {
		x = b.Or(part, kept)
	} else {
		x = b.Or(kept, part)
	}
	var extra n.Value
	hasExtra := c.use != "" && c.use != "branch"
	switch c.use {
	case "":
	case "shift-again":
		extra = shifted
	case "part-again":
		extra = part
	case "kept-again":
		extra = kept
	case "old-after":
		extra = old
	case "v-after":
		extra = w
	case "result":
		extra = x
	case "var":
		vv := b.Var(x)
		b.Set(vv, b.Add(b.Get(vv), w))
		extra = b.Get(vv)
	case "branch":
		// The insert is in a later block than the load.
		yes := b.NewLabel()
		b.Branch(b.IsZero(w), yes)
		b.Bind(yes)
		x = b.Or(kept, part)
		if c.swap {
			x = b.Or(part, kept)
		}
	}
	b.StoreBits(p, b.CastUnsigned(x, c.W))
	r := b.CastUnsigned(b.LoadBits(p, c.W), 64)
	if hasExtra {
		r = b.Add(r, b.CastUnsigned(extra, 64))
	}
	if runtime.GOARCH == "386" {
		r = b.CastUnsigned(b.CastUnsigned(r, 32), 64)
	}
	b.Return(r)
	return b.Finish()
}

// insertSink keeps insertDiff's buffers on the heap.
var insertSink []*[2]uint64

var insertInputs = []uint64{0, 1, 0xf, 0x5a, 0xa5, 0xff, 0x1234, 0xdeadbeef, 0xffffffff, 0x123456789abcdef0, ^uint64(0), 0x8000000000000001}

var insertWords = []uint64{0, ^uint64(0), 0x5555555555555555, 0xaaaaaaaaaaaaaaaa, 0x0123456789abcdef}

func insertTarget() bool {
	switch runtime.GOARCH {
	case "arm64", "loong64", "ppc64le":
		return true
	}
	return false
}

var insertSpelling = []string{"bfi ", "bfxil ", "bstrins.d ", "rldimi "}

func hasInsert(listing string) bool {
	for _, s := range insertSpelling {
		if strings.Contains(listing, s) {
			return true
		}
	}
	return false
}

// insertDiff runs the shape at both tiers against irinterp on each word and
// input, and checks that the fold happens exactly where it must on the
// targets that have an insert. It reports every mismatch with Errorf.
func insertDiff(t *testing.T, c insertShape, inputs []uint64) {
	t.Helper()
	p, err := c.build()
	if err != nil {
		t.Fatalf("%v: %v", c, err)
	}
	for _, tier := range peepTiers {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
		if err != nil {
			t.Fatalf("%v tier %d: %v", c, tier, err)
		}
		listing, _ := u.Listing()
		if fold, decided := c.folds(); insertTarget() && decided && hasInsert(listing) != fold {
			t.Errorf("%v tier %d: insert %v, want %v\n%s", c, tier, hasInsert(listing), fold, listing)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tpl.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		bad := 0
		for _, word := range insertWords {
			for _, in := range inputs {
				// Heap words: a goroutine stack may move under a uintptr.
				mw, mg := new([2]uint64), new([2]uint64)
				insertSink = append(insertSink[:0], mw, mg)
				*mw = [2]uint64{word, ^word}
				*mg = *mw
				if c.vBits < 64 {
					// The interpreter sees the parameter at its width.
					in &= lowMask(c.vBits)
				}
				want, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(mw))), in}, nil)
				if err != nil {
					t.Fatal(err)
				}
				// Narrow parameters arrive with garbage above their width.
				arg := in | ^lowMask(c.vBits)&0xdead_beef_0000_0000
				if unsafe.Sizeof(uintptr(0)) == 4 {
					arg = in
				}
				got, err := code.Call(uintptr(unsafe.Pointer(mg)), uintptr(arg))
				if err != nil || !want.Matches(uint64(got), 0) || *mw != *mg {
					if bad++; bad <= 3 {
						t.Errorf("%v tier %d word=%x v=%x: got=%x want=%+v mem=%x want %x err=%v\n%s", c, tier, word, in, got, want, *mg, *mw, err, listing)
					}
				}
				runtime.KeepAlive(mw)
				runtime.KeepAlive(mg)
			}
		}
		code.Close()
	}
}

func insertWidths() [][2]uint8 {
	if runtime.GOARCH == "386" {
		return [][2]uint8{{8, 32}, {16, 32}, {32, 32}, {8, 8}, {16, 16}}
	}
	return [][2]uint8{{8, 32}, {16, 32}, {32, 32}, {8, 8}, {16, 16}, {32, 64}, {64, 64}, {8, 64}}
}

// TestInsertFields covers every field form at boundary positions and widths,
// both operand orders, both keep masks, and masks that must not fold.
func TestInsertFields(t *testing.T) {
	for _, wr := range insertWidths() {
		W, R := wr[0], wr[1]
		for _, s := range []uint8{0, 1, 4, W/2 - 1, W - 1} {
			for _, k := range []uint8{1, 3, 8, W - s} {
				if k == 0 || s+k > W || s+k == W && s == 0 {
					continue
				}
				for _, field := range []string{"shl-and", "and-shl", "and", "shl", "shr-and"} {
					if (field == "and" || field == "shr-and") && s != 0 || field == "shl" && (s == 0 || s+k != R) {
						continue
					}
					for _, keep := range []string{"exact", "cut", "extra", "missing"} {
						if keep == "cut" && W == R {
							continue
						}
						for _, swap := range []bool{false, true} {
							c := insertShape{W: W, R: R, s: s, k: k, field: field, keep: keep, swap: swap, constArg: swap, vBits: 32}
							if R == 64 && s%2 == 1 {
								c.vBits = 64
							}
							t.Run(c.String(), func(t *testing.T) { insertDiff(t, c, insertInputs) })
						}
					}
				}
			}
		}
	}
}

// TestInsertUses puts the shift, the field, the kept value, the old value,
// the source and the result to other uses, and the merge in a later block.
func TestInsertUses(t *testing.T) {
	for _, wr := range insertWidths() {
		W, R := wr[0], wr[1]
		for _, use := range []string{"shift-again", "part-again", "kept-again", "old-after", "v-after", "result", "var", "branch"} {
			for _, swap := range []bool{false, true} {
				c := insertShape{W: W, R: R, s: 2, k: 3, field: "shl-and", keep: "exact", swap: swap, use: use, vBits: 32}
				t.Run(c.String(), func(t *testing.T) { insertDiff(t, c, insertInputs) })
			}
		}
	}
}

// TestInsertGenerated is the directed generator: random shapes of the
// matcher's grammar, near misses included.
func TestInsertGenerated(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261231, 7))
	fields := []string{"shl-and", "and-shl", "and", "shl", "shr-and"}
	keeps := []string{"exact", "cut", "extra", "missing"}
	uses := []string{"", "", "", "shift-again", "part-again", "kept-again", "old-after", "v-after", "result", "var", "branch"}
	widths := insertWidths()
	for i := 0; i < 400; i++ {
		wr := widths[rng.IntN(len(widths))]
		c := insertShape{W: wr[0], R: wr[1], field: fields[rng.IntN(len(fields))], keep: keeps[rng.IntN(len(keeps))],
			swap: rng.IntN(2) == 0, constArg: rng.IntN(2) == 0, use: uses[rng.IntN(len(uses))], vBits: 32}
		if c.R == 64 && rng.IntN(2) == 0 {
			c.vBits = 64
		}
		if c.keep == "cut" && c.W == c.R {
			c.keep = "exact"
		}
		c.s = uint8(rng.IntN(int(c.W)))
		c.k = uint8(1 + rng.IntN(int(c.W-c.s)))
		switch c.field {
		case "and", "shr-and":
			c.s = 0
			c.k = uint8(1 + rng.IntN(int(c.W)-1))
		case "shl":
			if c.W != c.R {
				c.field = "shl-and"
			} else {
				c.s = uint8(1 + rng.IntN(int(c.W)-1))
				c.k = c.W - c.s
			}
		}
		if c.s == 0 && c.k == c.W {
			c.k--
		}
		t.Run(fmt.Sprintf("%d/%v", i, c), func(t *testing.T) { insertDiff(t, c, insertInputs[:6]) })
	}
}

// TestInsertNearMisses covers masks with holes, masks above the shift, a
// source narrowed below the field, and a 64-bit Load8 as the old value.
func TestInsertNearMisses(t *testing.T) {
	for _, wr := range insertWidths() {
		W, R := wr[0], wr[1]
		for _, s := range []uint8{1, 3} {
			for _, k := range []uint8{3, 4} {
				for _, field := range []string{"holes", "above"} {
					c := insertShape{W: W, R: R, s: s, k: k, field: field, keep: "exact", vBits: 32}
					t.Run(c.String(), func(t *testing.T) { insertDiff(t, c, insertInputs) })
				}
			}
		}
		if W < 12 {
			continue
		}
		for _, k := range []uint8{5, 8, 12} {
			for _, field := range []string{"shl-and", "and-shl"} {
				c := insertShape{W: W, R: R, s: 2, k: k, field: field, keep: "exact", vBits: 32, narrow: true}
				t.Run(c.String(), func(t *testing.T) { insertDiff(t, c, insertInputs) })
			}
		}
	}
	if runtime.GOARCH != "386" {
		for _, keep := range []string{"cut", "exact", "missing"} {
			c := insertShape{W: 8, R: 64, s: 4, k: 4, field: "shl-and", keep: keep, vBits: 32, load64: true}
			t.Run(c.String(), func(t *testing.T) { insertDiff(t, c, insertInputs) })
		}
	}
}

// TestInsertNarrowed covers a 64-bit merge read through a 32-bit cast
// (narrowOperation): a field in the low 32 bits becomes the W form, one
// above them must keep the 64-bit insert.
func TestInsertNarrowed(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("64-bit values")
	}
	for _, s := range []uint8{0, 4, 28, 31, 32, 36, 60} {
		for _, k := range []uint8{1, 4} {
			b := n.NewBuilder()
			old := b.ParamBits(64)
			v := b.ParamBits(64)
			mask := lowMask(k) << s
			x := b.Or(b.And(old, b.ConstBits(64, ^mask)), b.And(b.ShiftLeft(v, s), b.ConstBits(64, mask)))
			b.Return(b.CastUnsigned(b.CastUnsigned(x, 32), 64))
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			t.Run(fmt.Sprintf("s%d/k%d", s, k), func(t *testing.T) {
				var in [][]uint64
				for _, o := range insertWords {
					for _, x := range insertInputs[:6] {
						in = append(in, []uint64{o, x})
					}
				}
				peepDiff(t, p, in)
			})
		}
	}
}
