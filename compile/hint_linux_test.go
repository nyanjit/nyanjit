//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// hintRoutes lower a program built by build on the host: sealed at each
// tier and through the SSA pipeline, and as a Stream at each tier.
func hintRoutes(t *testing.T, build func(b *nyanjit.Builder), run func(name string, code *execution.Code)) {
	t.Helper()
	f := compile.Func{ABI: abi.C}
	for _, m := range hintModes {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: m.tier})
		if err != nil {
			t.Fatal(err)
		}
		lower := func(stream bool) *compile.Unit {
			if m.ssa {
				defer compile.ForceSSA()()
			}
			if stream {
				b := nyanjit.NewBuilderFor(target, f)
				build(b)
				u, err := b.Lower()
				if err != nil {
					t.Fatalf("%s stream: %v", m.name, err)
				}
				return u
			}
			b := nyanjit.NewBuilder()
			build(b)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("%s: %v", m.name, err)
			}
			return u
		}
		for _, stream := range []bool{false, true} {
			if stream && m.ssa {
				continue // a TierOptimized Stream is the optimized route
			}
			u := lower(stream)
			tmpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tmpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			name := m.name
			if stream {
				name += "/stream"
			}
			run(name, code)
			code.Close()
		}
	}
}

// TestHintSpinExecutes runs the spin loop on the host by every route,
// while another goroutine sets the flag: it returns once the flag is set.
func TestHintSpinExecutes(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(max(2, runtime.GOMAXPROCS(0))))
	// A collection would wait for the loop, which is not async-safe.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	for _, kind := range []ir.HintKind{ir.HintSpinPause, ir.HintNop} {
		hintRoutes(t, func(b *nyanjit.Builder) { hintSpin(b, kind) }, func(name string, code *execution.Code) {
			flag := new(uint64)
			var pin runtime.Pinner
			pin.Pin(flag)
			defer pin.Unpin()
			go func() {
				time.Sleep(5 * time.Millisecond)
				atomic.StoreUint64(flag, 1)
			}()
			got, err := code.Call(uintptr(unsafe.Pointer(flag)))
			if err != nil {
				t.Fatalf("%s kind %d: %v", name, kind, err)
			}
			t.Logf("%s kind %d: %d polls", name, kind, got)
		})
	}
}

// TestHintValuesUnaffected stores x and x+1 around hints and returns x
// plus the loaded words: the hints change no register or memory.
func TestHintValuesUnaffected(t *testing.T) {
	for _, kind := range []ir.HintKind{ir.HintSpinPause, ir.HintNop} {
		hintRoutes(t, func(b *nyanjit.Builder) {
			p, x := b.ParamNative(), b.ParamNative()
			y := b.Add(x, b.ConstNative(1))
			b.Hint(kind)
			b.Store32(p, b.CastUnsigned(x, 32))
			b.Hint(kind)
			b.Store32(b.Add(p, b.ConstNative(4)), b.CastUnsigned(y, 32))
			b.Hint(kind)
			z := b.Xor(b.CastNative(b.Load32(p)), b.Mul(y, b.ConstNative(3)))
			b.Hint(kind)
			b.Return(b.Add(z, b.CastNative(b.Load32(b.Add(p, b.ConstNative(4))))))
		}, func(name string, code *execution.Code) {
			var words [2]uint32
			var pin runtime.Pinner
			pin.Pin(&words)
			defer pin.Unpin()
			for _, x := range []uint32{0, 1, 0x7fffffff, 0xfffffffe} {
				got, err := code.Call(uintptr(unsafe.Pointer(&words[0])), uintptr(x))
				y := x + 1
				want := uintptr(x^(y*3)) + uintptr(y)
				if unsafe.Sizeof(uintptr(0)) == 8 {
					y64 := uint64(x) + 1
					want = uintptr((uint64(x) ^ (y64 * 3)) + uint64(uint32(y64)))
				}
				if err != nil || got != want || words != [2]uint32{x, y} {
					t.Errorf("%s kind %d x %#x: got %#x, %v, words %#x; want %#x", name, kind, x, got, err, words, want)
				}
			}
		})
	}
}
