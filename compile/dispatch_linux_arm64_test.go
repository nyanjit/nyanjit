package compile_test

import (
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func dispatchRun(t *testing.T, build func(*n.Builder), want uintptr) string {
	t.Helper()
	requireForeign(t)
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, SkipDeadVarInitializers: true})
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tmpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	if got, err := code.Call(37); err != nil || got != want {
		t.Fatalf("got %d, %v, want %d\n%s", got, err, want, listing)
	}
	return listing
}

func TestDispatchInitialZeros(t *testing.T) {
	requireForeign(t)
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, func(b *n.Builder) {
		p := b.ParamNative()
		b.Store64(p, b.Const(0xff))
		b.Return(b.Const(1))
	}))
	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		addr := n.StackData[uint64](b).Addr()
		b.CallC(b.ConstNative(uint64(callee)), addr)
		b.Store8(addr, b.ConstBits(8, 0))
		b.Return(b.Add(b.Load64(addr), x))
	}, 37)

	for _, overwrite := range []bool{false, true} {
		l := dispatchRun(t, func(b *n.Builder) {
			x := b.Param()
			area := n.StackData[[4]uint64](b).Addr()
			if overwrite {
				b.Store64(area, x)
			}
			for i := range 4 {
				b.Store64(b.Add(area, b.ConstNative(uint64(i*8))), b.Const(0))
			}
			b.Return(b.Load64(area))
		}, 0)
		if !overwrite && strings.Count(l, "str X") > 4 {
			t.Errorf("duplicate stack clears:\n%s", l)
		}
	}
}

func TestDispatchLiteralBranch(t *testing.T) {
	// A symbol is only a constant after binding.
	b := n.NewBuilder()
	yes := b.NewLabel()
	b.Branch(b.IsZero(b.Symbol("branchTarget")), yes)
	b.Return(b.Const(1))
	b.Bind(yes)
	b.Return(b.Const(2))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: bfStack()})
	if err != nil {
		t.Fatal(err)
	}
	l, err := u.ListingSymbolic()
	if err != nil || !strings.Contains(l, "branchTarget") {
		t.Fatalf("symbolic branch lost: %v\n%s", err, l)
	}

	for _, k := range []uint64{0, 1} {
		l := dispatchRun(t, func(b *n.Builder) {
			x := b.Param()
			yes := b.NewLabel()
			b.Branch(b.CompareImmediate(b.ConstBits(32, k), ir.BranchNotEqual, 0), yes)
			b.Return(x)
			b.Bind(yes)
			b.Return(b.Add(x, b.Const(1)))
		}, 37+uintptr(k))
		if regexp.MustCompile(`\bcbn?z\b`).MatchString(l) {
			t.Errorf("literal branch:\n%s", l)
		}
	}
}

func TestDispatchByteUpdate(t *testing.T) {
	l := dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		area := n.StackData[uint64](b).Addr()
		b.Store64(area, b.Const(0xab00))
		p := b.Var(area)
		shifted := b.ShiftLeft(x, 7)
		addr := b.Add(b.Get(p), b.ConstNative(1))
		b.Set(p, addr)
		y := b.CastUnsigned(b.Load8(addr), 64)
		b.Return(b.Xor(shifted, y))
	}, 37<<7^0xab)
	if !regexp.MustCompile(`(?i)eor .*lsl`).MatchString(l) {
		t.Errorf("shift not folded:\n%s", l)
	}
}

// Carry more independent sums than the callee-saved GPRs can hold.
// The first case clobbers caller-saved registers on each trip through it.
func TestDispatchCounter(t *testing.T) {
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, compile.Func{ABI: abi.C, Stack: bfStack()}, clobberGPBuild))
	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		count := b.Var(b.Const(0))
		var sums [16]n.Var
		loop, done := b.NewLabel(), b.NewLabel()
		labels := make([]n.Label, 16)
		for i := range labels {
			sums[i] = b.Var(b.Const(0))
			labels[i] = b.NewLabel()
		}
		b.Jump(loop)
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(count), ir.BranchEqual, x), done)
		v := b.Get(count)
		b.Set(count, b.Add(v, b.Const(1)))
		b.Switch(b.And(v, b.Const(15)), labels, done)
		for i, label := range labels {
			b.Bind(label)
			if i == 0 {
				b.CallC(b.ConstNative(uint64(callee)), b.Get(count))
			}
			b.Set(sums[i], b.Add(b.Get(sums[i]), b.Const(uint64(i))))
			b.Jump(loop)
		}
		b.Bind(done)
		sum := b.Get(sums[0])
		for _, s := range sums[1:] {
			sum = b.Add(sum, b.Get(s))
		}
		b.Return(sum)
	}, 250)
}

// The shift source is needed by another operation before the XOR.
// Deferring the shift must not lose that intervening use.
func TestDispatchShiftSourceReused(t *testing.T) {
	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		z, w := b.Add(x, b.Const(0x77)), b.Mul(x, b.Const(3))
		first, second := b.ShiftLeft(x, 3), b.ShiftLeft(z, 4)
		b.Return(b.Xor(first, b.Or(second, w)))
	}, 37<<3^((37+0x77)<<4|37*3))

	dispatchRun(t, func(b *n.Builder) {
		x := b.Param()
		s := b.ShiftLeft(x, 7)
		y := b.Add(x, b.Const(5))
		b.Return(b.Xor(s, y))
	}, 37<<7^42)
}
