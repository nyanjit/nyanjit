//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
)

// Benchmarks of the Go -> generated code boundary (Code.Call) and of the
// generated code -> C one (the managed gateway). Every Code is bound once per
// process (goregister.MaxRegisteredFunctions).

// callKinds are the entry kinds the call benchmarks enter.
var callKinds = []struct {
	name    string
	flavor  abi.Flavor
	context compile.Context
}{
	{"go", abi.Go, compile.ContextGoManaged},
	{"cmanaged", abi.C, compile.ContextGoManaged},
	{"cnative", abi.C, compile.ContextNative},
	{"foreign", abi.C, compile.ContextForeign},
}

var callCache struct {
	sync.Mutex
	codes map[string]*execution.Code
}

func callCode(tb testing.TB, key string, build func() (*execution.Code, error)) *execution.Code {
	tb.Helper()
	callCache.Lock()
	defer callCache.Unlock()
	if c := callCache.codes[key]; c != nil {
		return c
	}
	c, err := build()
	if err != nil {
		tb.Fatalf("%s: %v", key, err)
	}
	if callCache.codes == nil {
		callCache.codes = map[string]*execution.Code{}
	}
	callCache.codes[key] = c
	return c
}

// callEntry returns f(a0..a[arity-1]) = 7 + sum of native words.
func callEntry(tb testing.TB, kind int, arity int) *execution.Code {
	k := callKinds[kind]
	return callCode(tb, fmt.Sprintf("entry/%s/%d", k.name, arity), func() (*execution.Code, error) {
		b := n.NewBuilder()
		params := make([]n.Value, arity)
		for i := range params {
			params[i] = b.ParamNative()
		}
		r := b.ConstNative(7)
		for _, p := range params {
			r = b.Add(r, p)
		}
		b.Return(r)
		p, err := b.Finish()
		if err != nil {
			return nil, err
		}
		return n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: k.flavor, Context: k.context, AssumePointerFree: true,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}})
	})
}

// callLeafC returns a C function of arity native words returning 1 + sum.
func callLeafC(tb testing.TB, arity int) uintptr {
	c := callCode(tb, fmt.Sprintf("leafc/%d", arity), func() (*execution.Code, error) {
		b := n.NewBuilder()
		r := b.ConstNative(1)
		for range arity {
			r = b.Add(r, b.ParamNative())
		}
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

// callChainCalls is the number of C calls one managed call makes.
const callChainCalls = 16

// callChain returns a Go-ABI function of ContextGoManaged (or, for
// context ContextNative, an unmanaged C one) f(x) that calls the C leaf
// of arity words callChainCalls times, chaining the result through the
// first argument, and returns the last result.
func callChain(tb testing.TB, arity int, context compile.Context) *execution.Code {
	leaf := callLeafC(tb, arity)
	return callCode(tb, fmt.Sprintf("chain/%d/%d", arity, context), func() (*execution.Code, error) {
		b := n.NewBuilder()
		x := b.ParamNative()
		target := b.ConstNative(uint64(leaf))
		for range callChainCalls {
			args := make([]n.Value, arity)
			for i := range args {
				args[i] = b.ConstNative(uint64(i))
			}
			if arity > 0 {
				args[0] = x
			}
			x = b.CallC(target, args...)
		}
		b.Return(x)
		p, err := b.Finish()
		if err != nil {
			return nil, err
		}
		flavor := abi.Go
		if context != compile.ContextGoManaged {
			flavor = abi.C
		}
		return n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: flavor, Context: context, AssumePointerFree: true,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	})
}

// callNative is the host's native word width.
var callNative = uint8(strconv.IntSize)

// callMaxArgs is the most C arguments a compiled call or entry takes.
func callMaxArgs() int {
	if runtime.GOARCH == "amd64" {
		return 6
	}
	return 8
}

func callSkip(b *testing.B) {
	if !goregister.Supported() {
		b.Skip("runtime module layout is unsupported")
	}
}

var callSink uintptr

// BenchmarkCodeCall is Code.Call of a trivial entry.
func BenchmarkCodeCall(b *testing.B) {
	callSkip(b)
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			b.Run(fmt.Sprintf("%s/%d/call", callKinds[kind].name, arity), func(b *testing.B) {
				c := callEntry(b, kind, arity)
				var r uintptr
				var err error
				b.ReportAllocs()
				b.ResetTimer()
				switch arity {
				case 0:
					for range b.N {
						r, err = c.Call()
					}
				case 1:
					for i := range b.N {
						r, err = c.Call(uintptr(i))
					}
				case 2:
					for i := range b.N {
						r, err = c.Call(uintptr(i), 2)
					}
				case 3:
					for i := range b.N {
						r, err = c.Call(uintptr(i), 2, 3)
					}
				case 4:
					for i := range b.N {
						r, err = c.Call(uintptr(i), 2, 3, 4)
					}
				}
				if err != nil {
					b.Fatal(err)
				}
				callSink = r
			})
		}
	}
}

// BenchmarkGatewayCall is a managed call making callChainCalls C calls.
// The reported time is per C call (the entry's cost divided in).
func BenchmarkGatewayCall(b *testing.B) {
	callSkip(b)
	for _, arity := range []int{0, 1, 2, 4, 8} {
		{
			b.Run(fmt.Sprintf("managed/%d", arity), func(b *testing.B) {
				c := callChain(b, arity, compile.ContextGoManaged)
				want := uintptr(5)
				for range callChainCalls {
					if arity > 0 {
						want += 1 + uintptr(arity*(arity-1)/2)
					} else {
						want = 1
					}
				}
				if got, err := c.Call(5); err != nil || got != want {
					b.Fatalf("chain = %d, %v; want %d", got, err, want)
				}
				b.ReportAllocs()
				b.ResetTimer()
				var r uintptr
				for i := 0; i < b.N; i += callChainCalls {
					r, _ = c.Call(uintptr(i))
				}
				callSink = r
			})
		}
	}
}

// BenchmarkCallForeign is execution.CallForeign of a trivial C function
// from Go.
func BenchmarkCallForeign(b *testing.B) {
	callSkip(b)
	for _, arity := range []int{0, 1, 4, 8} {
		b.Run(fmt.Sprint(arity), func(b *testing.B) {
			leaf := callLeafC(b, arity)
			args := make([]uintptr, arity)
			b.ReportAllocs()
			b.ResetTimer()
			var r uintptr
			for i := range b.N {
				if arity > 0 {
					args[0] = uintptr(i)
				}
				r = execution.CallForeign(leaf, args)
			}
			callSink = r
		})
	}
}

var callIdentityCallback struct {
	once    sync.Once
	address uintptr
}

// BenchmarkCallForeignCallback is a C call from Go whose callee is a
// callback into Go: the transition plus the callback dispatch.
func BenchmarkCallForeignCallback(b *testing.B) {
	callSkip(b)
	callIdentityCallback.once.Do(func() {
		callIdentityCallback.address, _ = execution.RegisterForeignCallback(func(x uintptr) uintptr { return x + 1 })
	})
	args := []uintptr{0}
	b.ReportAllocs()
	var r uintptr
	for i := range b.N {
		args[0] = uintptr(i)
		r = execution.CallForeign(callIdentityCallback.address, args)
	}
	callSink = r
}

// BenchmarkRegisterForeignCallback is the cost of one registration. Run it
// with a small -benchtime=Nx: a process holds at most 65536 callbacks.
func BenchmarkRegisterForeignCallback(b *testing.B) {
	callSkip(b)
	b.ReportAllocs()
	for i := range b.N {
		tag := uintptr(i)
		if _, err := execution.RegisterForeignCallback(func(x uintptr) uintptr { return x + tag }); err != nil {
			b.Fatal(err)
		}
	}
}
