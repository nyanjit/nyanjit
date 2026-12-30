//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"fmt"
	"math"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// Small dispatch fragments exercise patterns absent from the long
// call traces. Keep the interpreter independent of the lowering rules.
func dispatchScenarios(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	// A call between the entry clears must terminate the prefix even
	// when the callee happens to leave the area alone.
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	cb := n.NewBuilder()
	cb.Return(cb.Param())
	cp, err := cb.Finish()
	if err != nil {
		t.Fatal(err)
	}
	callee, err := n.Compile(cp, compile.TargetSpec{}, f)
	if err != nil {
		t.Fatal(err)
	}
	defer callee.Close()
	addr, err := callee.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	opts := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return c.Args[0], nil }}
	check := func(name string, build func(*n.Builder), args ...uint64) {
		t.Helper()
		b := n.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		u, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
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
		noArgs := len(args) == 0
		if noArgs {
			args = []uint64{0}
		}
		for _, x := range args {
			a, c := []uint64{x}, []uintptr{uintptr(x)}
			if noArgs {
				a, c = nil, nil
			}
			want, err := irinterp.Run(p, a, opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := code.Call(c...)
			if err != nil || !want.Matches(uint64(got), 0) {
				t.Fatalf("%s(%#x)=%#x,%v want %v", name, x, got, err, want)
			}
		}
	}
	for _, width := range []uint8{32, 64} {
		neg, nan := math.Float64bits(-1), math.Float64bits(math.NaN())
		if width == 32 {
			neg = uint64(math.Float32bits(-1))
			nan = uint64(math.Float32bits(float32(math.NaN())))
		}
		for cond := ir.FloatEqual; cond <= ir.FloatUnorderedEqual; cond++ {
			for _, inner := range []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual} {
				// A sign bit is also 0 or 1, but unlike a literal it varies at runtime.
				for _, k := range []int{0, 1, 2, -1} {
					for _, outer := range []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual} {
						check(fmt.Sprintf("fp/%d/%v/%v/%d/%v", width, cond, inner, k, outer), func(b *n.Builder) {
							x := b.CastUnsigned(b.Param(), width)
							f := b.FCompare(x, cond, b.ConstBits(width, 0))
							var rhs n.Value
							if k < 0 {
								rhs = b.ShiftRight(x, width-1)
							} else {
								rhs = b.ConstBits(width, uint64(k))
							}
							v := b.CastUnsigned(b.CompareValue(f, inner, rhs), 32)
							yes := b.NewLabel()
							b.Branch(b.CompareImmediate(v, outer, 0), yes)
							b.Return(b.Const(11))
							b.Bind(yes)
							b.Return(b.Const(17))
						}, 0, 1<<(width-1), neg, nan, 1)
					}
				}
			}
		}
	}
	// Both identity checks must inspect the entire 64-bit constant.
	for _, high := range []uint64{1 << 32, 1 << 63, 0xffffffff00000000} {
		for _, v := range []uint64{high, high | 1} {
			check(fmt.Sprintf("store/%#x", v), func(b *n.Builder) {
				x := b.Param()
				a := n.StackData[uint64](b).Addr()
				b.Store64(a, b.Const(v))
				b.Return(b.Add(b.Load64(a), x))
			}, 1, 37)
		}
	}
	for _, d := range []uint64{1, 3, ^uint64(0), 1 << 32, 1<<32 | 1, 1 << 63, 1<<63 | 1, 0xffffffff00000000, 0xffffffff00000001} {
		for _, op := range []func(*n.Builder, n.Value, n.Value) n.Value{(*n.Builder).Div, (*n.Builder).DivSigned, (*n.Builder).Rem, (*n.Builder).RemSigned} {
			check(fmt.Sprintf("divide/%d", d), func(b *n.Builder) { x := b.Param(); b.Return(op(b, x, b.Const(d))) }, 37, 1<<40, ^uint64(8))
		}
	}
	check("mixed", func(b *n.Builder) {
		x := b.Param()
		a := n.StackData[[2]uint64](b).Addr()
		for _, w := range []uint8{8, 16, 32, 64} {
			b.StoreBits(a, b.ConstBits(w, 0))
		}
		b.Store32(a, b.CastUnsigned(x, 32))
		y := b.CastUnsigned(b.Load32(a), 64)
		b.Return(y)
	}, 0, 0xffffffff00000005)
	check("call", func(b *n.Builder) {
		x := b.Param()
		area := n.StackData[uint64](b).Addr()
		b.Store32(area, b.ConstBits(32, 0))
		y := b.CallC(b.ConstNative(uint64(addr)), x)
		b.Store16(area, b.ConstBits(16, 0))
		b.Return(b.Add(b.Load64(area), y))
	}, 37)
	// The external bit toggles twice per invocation, even if a broken
	// legalizer clears the area again on the back edge. FMin takes the
	// legalization path without requiring a vector-capable target.
	toggle := onHeap(new(uint32))
	check("entry-min", func(b *n.Builder) {
		top := b.NewLabel()
		b.Bind(top)
		area := n.StackData[uint64](b).Addr()
		previous := b.Load64(area)
		b.Store64(area, b.Const(math.Float64bits(37)))
		ptr := b.ConstNative(uint64(uintptr(unsafe.Pointer(toggle))))
		bit := b.Load32(ptr)
		b.Store32(ptr, b.Xor(bit, b.ConstBits(32, 1)))
		b.Branch(b.IsZero(bit), top)
		b.Return(b.FMin(previous, previous))
	})
	runtime.KeepAlive(toggle)
	check("entry", func(b *n.Builder) {
		top := b.NewLabel()
		b.Bind(top)
		x := b.Const(37)
		a := n.StackData[[2]uint64](b).Addr()
		b.Store32(a, b.ConstBits(32, 0))
		ctr := b.Add(a, b.ConstNative(8))
		count := b.Load64(ctr)
		b.Store64(ctr, b.Add(count, b.Const(1)))
		result := b.Load64(a)
		b.Store64(a, x)
		b.Branch(b.IsZero(count), top)
		b.Return(result)
	})
	check("switch", func(b *n.Builder) {
		x := b.Param()
		count := b.Var(x)
		loop, done := b.NewLabel(), b.NewLabel()
		labels := make([]n.Label, 16)
		for i := range labels {
			labels[i] = b.NewLabel()
		}
		b.Bind(loop)
		v := b.Get(count)
		b.Branch(b.IsZero(v), done)
		b.Set(count, b.Sub(v, b.Const(1)))
		b.Switch(b.And(v, b.Const(15)), labels, done)
		for _, l := range labels {
			b.Bind(l)
			b.Jump(loop)
		}
		b.Bind(done)
		b.Return(b.Get(count))
	}, 19)
}
