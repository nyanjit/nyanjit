//go:build nyanjit_go_write_barrier && linux && (amd64 || arm64)

package nyanjit_test

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// The write barrier in an async-safe loop: a stop between the flag's load
// and the store could let a collection begin and the store go unrecorded,
// so the fast path stays unpreemptible (compile/async_safe.go). wbloss
// rotates pointers among the far slots of a 256 KiB array, which the
// collector scans in 128 KiB oblets, while collections run back to back
// and other goroutines reuse freed memory; GODEBUG=gccheckmark=1 and
// clobberfree=1 make a lost pointer fail the checkmark or the payloads'
// sentinels.

func init() { asyncScenarios["wbloss"] = asyncWriteBarrierLoss }

const wbLossSlots = 1 << 15

// wbLossKernel is func(slots uintptr, iterations, seed uint64) uint64: for
// each iteration it rotates three slots a, b, c that an LCG picks (t = s[a];
// s[a] = s[b]; s[b] = s[c]; s[c] = t), each store with the barrier, in a
// marked scope, and returns the LCG state.
func wbLossKernel(b *nyanjit.Builder) {
	slots, n, seed := b.ParamNative(), b.Param(), b.Param()
	i, x := b.Var(b.Const(0)), b.Var(seed)
	asyncScope(b)
	l, done := b.NewLabel(), b.NewLabel()
	b.Bind(l)
	b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
	slot := func(shift uint8) nyanjit.Value {
		k := b.And(b.ShiftRight(b.Get(x), shift), b.Const(wbLossSlots-1))
		return b.Add(slots, b.CastNative(b.ShiftLeft(k, 3)))
	}
	sa, sb, sc := slot(11), slot(27), slot(43)
	t := b.Load64(sa)
	b.StorePointer(sa, b.Load64(sb))
	b.StorePointer(sb, b.Load64(sc))
	b.StorePointer(sc, t)
	b.Set(x, b.Add(b.Mul(b.Get(x), b.Const(6364136223846793005)), b.Const(1442695040888963407)))
	b.Set(i, b.Add(b.Get(i), b.Const(1)))
	b.Jump(l)
	b.Bind(done)
	b.Leave()
	b.Return(b.Get(x))
}

func asyncWriteBarrierLoss(t *testing.T) {
	code := asyncBind(t, wbLossKernel)
	var fn func(uintptr, uint64, uint64) uint64
	if err := code.Func(&fn); err != nil {
		t.Fatal(err)
	}
	slots := make([]*wbPayload, wbLossSlots)
	for k := range slots {
		slots[k] = &wbPayload{magic: wbMagic, id: k}
	}
	var stop atomic.Bool
	var wg sync.WaitGroup
	var cycles atomic.Int64
	wg.Add(2)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			runtime.GC()
			cycles.Add(1)
		}
	}()
	go func() {
		// Reuse freed payloads' memory with other contents.
		defer wg.Done()
		var keep []*wbPayload
		for !stop.Load() {
			keep = append(keep, &wbPayload{magic: 0xbad, id: -1})
			if len(keep) > 4096 {
				keep = keep[:0]
			}
		}
	}()
	duration := 2 * time.Second
	if d, err := time.ParseDuration(asyncEnv("DURATION")); err == nil {
		duration = d
	}
	deadline := time.Now().Add(duration)
	seed, calls := uint64(12345), 0
	asyncCalling()
	for time.Now().Before(deadline) {
		seed = fn(uintptr(unsafe.Pointer(&slots[0])), 200_000, seed)
		calls++
	}
	stop.Store(true)
	wg.Wait()
	runtime.GC()
	seen := make([]bool, wbLossSlots)
	bad := 0
	for k, p := range slots {
		if p == nil || p.magic != wbMagic || p.id < 0 || p.id >= wbLossSlots || seen[p.id] {
			bad++
			if bad < 5 {
				fmt.Printf("RESULT wbloss slot %d: %+v\n", k, p)
			}
			continue
		}
		seen[p.id] = true
	}
	runtime.KeepAlive(slots)
	fmt.Printf("RESULT wbloss calls=%d gc-cycles=%d bad=%d\n", calls, cycles.Load(), bad)
	if bad != 0 {
		t.Fatalf("%d slots lost their payload", bad)
	}
}

// TestAsyncWriteBarrier runs wbloss, marked, at both tiers and through the
// SSA pipeline.
func TestAsyncWriteBarrier(t *testing.T) {
	if asyncEnv("SCENARIO") != "" {
		t.Skip("parent only")
	}
	if v := runtime.Version(); v != "go1.27" && !strings.HasPrefix(v, "go1.27.") {
		t.Skip("async-safe scopes are ignored on " + v)
	}
	if testing.Short() {
		t.Skip("GC stress in a child process")
	}
	for _, tier := range []string{"baseline", "optimized", "ssa"} {
		t.Run(tier, func(t *testing.T) {
			setup := 2 * time.Minute
			if asyncEmulated() {
				setup = 10 * time.Minute
			}
			env := []string{"ASYNC_SCENARIO=wbloss", "ASYNC_MARK=1", "ASYNC_TIER=" + tier,
				"GODEBUG=gccheckmark=1,clobberfree=1", "ASYNC_DURATION=" + os.Getenv("ASYNC_DURATION")}
			if tier == "ssa" {
				// The SSA pipeline's write barrier.
				env = append(env, "ASYNC_TIER=optimized", "NYANJIT_INTERNAL_OPTIMIZED=ssa")
			}
			o := asyncRun(t, setup, setup, env...)
			t.Log(asyncResults(o.out))
			if !o.returned || o.err != nil {
				t.Fatalf("child: returned %v, %v\n%s", o.returned, o.err, o.out)
			}
		})
	}
}
