package compile_test

import (
	"math"
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
)

func TestDispatchNarrowClears(t *testing.T) {
	for _, width := range []uint8{8, 16, 32} {
		for _, overwrite := range []bool{false, true} {
			listing := dispatchRun(t, func(b *n.Builder) {
				x := b.CastUnsigned(b.Param(), width)
				area := n.StackData[uint64](b).Addr()
				addr := b.Add(area, b.ConstNative(8-uint64(width)/8))
				if overwrite {
					b.StoreBits(addr, x)
				}
				b.StoreBits(addr, b.ConstBits(width, 0))
				b.Return(b.Load64(area))
			}, 0)
			if !overwrite && len(regexp.MustCompile(`(?m)\bstr[bh]? `).FindAllString(listing, -1)) != 1 {
				t.Errorf("width %d: expected only the prologue clear\n%s", width, listing)
			}
		}
	}
}

func TestDispatchFloatTest(t *testing.T) {
	for _, tc := range []struct {
		bits  uint64
		cond  ir.FloatCondition
		truth bool
	}{
		{math.Float64bits(math.NaN()), ir.FloatLess, false},
		{math.Float64bits(math.NaN()), ir.FloatUnordered, true},
		{1 << 63, ir.FloatEqual, true},
		{math.Float64bits(-1), ir.FloatLess, true},
		{math.Float64bits(1), ir.FloatLess, false},
	} {
		for _, invert := range []bool{false, true} {
			want := uintptr(0)
			if tc.truth != invert {
				want = 37
			}
			l := dispatchRun(t, func(b *n.Builder) {
				x := b.Param()
				f := b.FCompare(b.Const(tc.bits), tc.cond, b.Const(0))
				v := b.CastUnsigned(b.CompareValue(f, ir.BranchNotEqual, b.Const(0)), 32)
				cond := ir.BranchNotEqual
				if invert {
					cond = ir.BranchEqual
				}
				yes := b.NewLabel()
				b.Branch(b.CompareImmediate(v, cond, 0), yes)
				b.Return(b.Const(0))
				b.Bind(yes)
				b.Return(x)
			}, want)
			if tc.cond == ir.FloatLess && strings.Contains(l, "cset ") {
				t.Errorf("redundant boolean for %x\n%s", tc.bits, l)
			}
		}
	}
}

func TestDispatchSharedFloatTest(t *testing.T) {
	for _, bits := range []uint64{math.Float64bits(-1), math.Float64bits(1)} {
		want := uintptr(0)
		if bits>>63 != 0 {
			want = 39
		}
		dispatchRun(t, func(b *n.Builder) {
			x := b.Param()
			f := b.FCompare(b.Const(bits), ir.FloatLess, b.Const(0))
			v := b.CompareValue(f, ir.BranchNotEqual, b.Const(0))
			yes := b.NewLabel()
			b.Branch(b.IsZero(x).Or(b.IsZero(v).Not()), yes)
			b.Return(v)
			b.Bind(yes)
			b.Return(b.Add(x, b.Add(f, v)))
		}, want)
	}
}

func TestDispatchReloadWord(t *testing.T) {
	// Use a register XOR so that the store has a real producer before
	// it, with dirty upper bits. The other cases change only the register
	// narrowed or the displacement read back.
	for _, kind := range []string{"wide", "other", "offset"} {
		dispatchRun(t, func(b *n.Builder) {
			x := b.Param()
			area := n.StackData[uint64](b).Addr()
			v := b.Xor(x, b.Add(x, b.Const(1<<55)))
			var other n.Value
			if kind == "other" {
				other = b.CastUnsigned(b.Add(x, b.Const(1)), 32)
			}
			if kind == "offset" {
				v = b.CastUnsigned(x, 32)
			}
			b.Store32(area, v)
			addr := area
			if kind == "offset" {
				addr = b.Add(area, b.ConstNative(4))
			}
			y := b.CastUnsigned(b.Load32(addr), 64)
			if kind == "other" {
				y = b.Add(b.Sub(y, b.CastUnsigned(other, 64)), b.Const(38))
			}
			b.Return(y)
		}, 0)
	}

	for _, wide := range []bool{false, true} {
		listing := dispatchRun(t, func(b *n.Builder) {
			area := n.StackData[uint64](b).Addr()
			x := b.Param()
			if !wide {
				x = b.CastUnsigned(x, 32)
			}
			b.Store32(area, x)
			y := b.Load32(area)
			if wide {
				b.Return(b.CastUnsigned(y, 64))
				return
			}
			done := b.NewLabel()
			b.Branch(b.IsZero(y), done)
			b.Return(b.Const(37))
			b.Bind(done)
			b.Return(b.Const(0))
		}, 37)
		if strings.Contains(listing, "ldr W") != wide {
			t.Errorf("wide %v\n%s", wide, listing)
		}
	}
}
