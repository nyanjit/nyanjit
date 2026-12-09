//go:build nyanjit_go_write_barrier && linux && (amd64 || arm64) && go1.27 && !go1.28 && !nyanjit_no_split_prologue

package nyanjit_test

import (
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

var splitBoxes [2]*wbBox

// TestStorePointerSplitFrame moves a pointer with the write barrier at every
// level of a recursion through a one-member group whose 1 KiB frames exceed
// the barrier's nosplit caps (576 bytes on amd64, 464 on arm64), which only
// non-split ContextNative functions keep: the split prologue leaves Go's
// nosplit allowance below each frame for the barrier's chain. The GC runs
// continuously with GOGC=1 while the goroutine stack grows.
func TestStorePointerSplitFrame(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	gcPressure(stop, &wg)
	defer func() {
		close(stop)
		wg.Wait()
	}()
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
		// kernel(from, to, depth): to.p = from.p; from.p = nil (both
		// barriered); then, while depth > 0, kernel(to, from, depth-1).
		b := nyanjit.NewBuilderFor(target, f)
		from, to, depth := b.ParamNative(), b.ParamNative(), b.ParamNative()
		area := nyanjit.StackData[[128]uint64](b)
		area.At("[100]").Store(b.CastUnsigned(depth, 64))
		b.StorePointer(to, b.Load64(from))
		b.StorePointer(from, b.ConstNative(0))
		base, rec := b.NewLabel(), b.NewLabel()
		b.Branch(b.IsZero(depth), base)
		b.Jump(rec)
		b.Bind(rec)
		r := b.CallGo(b.Symbol("self"), to, from, b.Sub(depth, b.ConstNative(1)))
		b.Return(b.Add(r, area.At("[100]").Load()))
		b.Bind(base)
		b.Return(b.Const(0))
		unit, err := b.Lower()
		if err != nil {
			t.Fatal(err)
		}
		if frame := unit.Report().StackBytes(); frame <= 576 {
			t.Fatalf("frame %d is within the barrier caps", frame)
		}
		template, err := unit.Template()
		if err != nil {
			t.Fatal(err)
		}
		codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		var fn func(uintptr, uintptr, uintptr) uintptr
		if err := codes[0].Func(&fn); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for round := range 200 {
				// The boxes live in the heap: the stack moves during the call.
				a, c := new(wbBox), new(wbBox)
				splitBoxes = [2]*wbBox{a, c}
				a.p = &wbPayload{magic: wbMagic, id: round}
				const depth = 300
				got := fn(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(c)), depth)
				runtime.KeepAlive(a)
				runtime.KeepAlive(c)
				if got != depth*(depth+1)/2 {
					t.Errorf("round %d: result %d", round, got)
					return
				}
				runtime.GC()
				// depth+1 moves, an odd number, end in c.
				if a.p != nil || c.p == nil || c.p.magic != wbMagic || c.p.id != round {
					t.Errorf("round %d: boxes %p %p", round, a.p, c.p)
					return
				}
			}
		}()
		<-done
	}
}
