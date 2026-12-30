//go:build !nyanjit_no_goregister && ((linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package compile_test

import (
	"fmt"
	"sync"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

func callManaged(tb testing.TB, key string, build func(b *n.Builder)) *execution.Code {
	return callCode(tb, key, func() (*execution.Code, error) {
		b := n.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			return nil, err
		}
		return n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	})
}

var callCallbacks struct {
	once        sync.Once
	err         error
	mover, many uintptr
}

// callManyMover takes eight words, moves the stack, and returns their
// positional encoding.
func callManyMover(a0, a1, a2, a3, a4, a5, a6, a7 uintptr) uintptr {
	stackMover(1)
	return callEncode([]uintptr{a0, a1, a2, a3, a4, a5, a6, a7})
}

// callEncode puts word i (taken mod 16) in bits 4i..4i+3.
func callEncode(words []uintptr) uintptr {
	var r uintptr
	for i, w := range words {
		r |= (w & 15) << (4 * i)
	}
	return r
}

func callSetupCallbacks(t *testing.T) {
	t.Helper()
	c := &callCallbacks
	c.once.Do(func() {
		if c.mover, c.err = execution.RegisterForeignCallback(func(x uintptr) uintptr { return uintptr(stackMover(uint64(x))) }); c.err != nil {
			return
		}
		c.many, c.err = execution.RegisterForeignCallback(callManyMover)
	})
	if c.err != nil {
		t.Fatal(c.err)
	}
}

// TestGatewayCallbackMovesStack: a Go-managed function's C call reaches a
// Go callback that grows the goroutine stack by 100,000 frames and collects
// garbage. The gateway's frame on that stack moves during the C call; the
// result must still arrive (the thunk relocates it), on fresh goroutines
// whose small stacks must move, through Call and Call1.
func TestGatewayCallbackMovesStack(t *testing.T) {
	requireForeign(t)
	callSetupCallbacks(t)
	one := callManaged(t, "cb/mover", func(b *n.Builder) {
		b.Return(native(b, b.CallC(b.ConstNative(uint64(callCallbacks.mover)), b.ParamNative())))
	})
	many := callManaged(t, "cb/many", func(b *n.Builder) {
		x := b.ParamNative()
		args := []n.Value{x}
		for i := 1; i < callMaxArgs(); i++ {
			args = append(args, b.ConstNative(uint64(i+3)))
		}
		b.Return(native(b, b.CallC(b.ConstNative(uint64(callCallbacks.many)), args...)))
	})
	before := stackMoves.Load()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 4 {
				x := uintptr(g*16 + i)
				var r uintptr
				var err error
				if i%2 == 0 {
					r, err = one.Call(x)
				} else {
					r, err = one.Call1(x)
				}
				if err != nil || r != x*3+1 {
					t.Errorf("one(%d) = %d, %v; want %d", x, r, err, x*3+1)
				}
				r, err = many.Call1(x)
				want := callEncode([]uintptr{x, 4, 5, 6, 7, 8, 9, 10}[:callMaxArgs()])
				if err != nil || r != want {
					t.Errorf("many(%d) = %#x, %v; want %#x", x, r, err, want)
				}
			}
		})
	}
	wg.Wait()
	if stackMoves.Load() == before {
		t.Fatal("no callback moved its stack")
	}
}

// callOrderLeaf returns a C function of arity native words returning
// callEncode of them (a 64-bit result: two words on 386).
func callOrderLeaf(tb testing.TB, arity int) uintptr {
	c := callCode(tb, fmt.Sprintf("order/%d", arity), func() (*execution.Code, error) {
		b := n.NewBuilder()
		r := b.Const(0)
		for i := range arity {
			w := b.CastUnsigned(b.And(b.ParamNative(), b.ConstNative(15)), 64)
			r = b.Or(r, b.ShiftLeft(w, uint8(4*i)))
		}
		r = b.Or(r, b.Const(0x5a<<56)) // a high word on 386
		b.Return(r)
		p, err := b.Finish()
		if err != nil {
			return nil, err
		}
		return n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}})
	})
	address, err := c.EntryAddress()
	if err != nil {
		tb.Fatal(err)
	}
	return address
}

// TestForeignArgumentOrder checks every argument position and both
// result words of the thunk, from Go (CallForeignPair, up to
// MaxArgumentWords words; beyond a compiled function's limit the C callee
// is a Go callback) and from a Go-managed function (the gateway).
func TestForeignArgumentOrder(t *testing.T) {
	requireForeign(t)
	callSetupCallbacks(t)
	for arity := 0; arity <= execution.MaxArgumentWords; arity++ {
		args := make([]uintptr, arity)
		for i := range args {
			args[i] = uintptr(i + 1)
		}
		if arity > callMaxArgs() {
			if arity > 8 {
				break
			}
			// The callback takes eight words; the missing ones are zero.
			want := callEncode(append(args, make([]uintptr, 8-arity)...))
			if got := execution.CallForeign(callCallbacks.many, args); got != want {
				t.Errorf("CallForeign callback %d args = %#x, want %#x", arity, got, want)
			}
			continue
		}
		leaf := callOrderLeaf(t, arity)
		want := uint64(callEncode(args)) | 0x5a<<56
		lo, hi := execution.CallForeignPair(leaf, args)
		if got := execution.Wide(lo, hi); got != want {
			t.Errorf("CallForeignPair %d args = %#x, want %#x", arity, got, want)
		}
		code := callManaged(t, fmt.Sprintf("order/managed/%d", arity), func(b *n.Builder) {
			x := b.ParamNative()
			call := make([]n.Value, arity)
			for i := range call {
				call[i] = b.ConstNative(uint64(i + 1))
			}
			if arity > 0 {
				call[0] = x
			}
			b.Return(b.CallC(b.ConstNative(uint64(leaf)), call...))
		})
		lo, hi, err := code.CallPair(1)
		if got := execution.Wide(lo, hi); err != nil || got != want {
			t.Errorf("managed %d args = %#x, %v; want %#x", arity, got, err, want)
		}
	}
}

// wide widens a native value to 64 bits.
func wide(b *n.Builder, v n.Value) n.Value { return b.CastUnsigned(v, 64) }

// native returns v's native low bits, widened to 64: a callback's result
// on 386 leaves EDX undefined.
func native(b *n.Builder, v n.Value) n.Value { return wide(b, b.CastNative(v)) }
