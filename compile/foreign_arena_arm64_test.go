//go:build linux || darwin

package compile_test

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/enterprobe"
)

// foreignShape is how NyanVM compiles its translations: C ABI,
// ContextForeign, on the platform stack with 2048 bytes.
var foreignShape = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 2048}}

// foreignTemplate lowers *p + x + k, of a pointer and a 64-bit parameter.
func foreignTemplate(t *testing.T, tier compile.Tier, k uint64) *execution.Template {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: runtime.GOARCH, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilderFor(target, foreignShape)
	p := b.ParamNative()
	x := b.Param()
	b.Return(b.Add(b.Add(b.Load64(p), x), b.Const(k)))
	u, err := b.Lower()
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

// TestForeignArenaConcurrentBindAll is NyanVM's use: at both tiers,
// ContextForeign C functions of a pointer and a 64-bit parameter are bound
// with Arena.BindAll from several goroutines into one 64 MiB arena, each
// batch behind a filler Code that is closed at once, while other goroutines
// call the Codes bound earlier through Code.Call and through a raw entry
// trampoline like NyanVM's (enterprobe.Enter with Code.EntryAddress). Then
// everything is closed and the arena takes one binding of its whole size,
// which shows it drained.
func TestForeignArenaConcurrentBindAll(t *testing.T) {
	const arenaSize = 64 << 20
	var templates []*execution.Template
	for ti, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for k := range uint64(8) {
			templates = append(templates, foreignTemplate(t, tier, 1000*uint64(ti)+k))
		}
	}
	want := func(i int) uint64 { return 1000*uint64(i/8) + uint64(i%8) }
	filler := execution.NewTemplate(make([]byte, 5*64), nil, nil, execution.CodeOptions{}, goregister.Frame{})
	arena, err := execution.NewArena(arenaSize)
	if err != nil {
		t.Fatal(err)
	}
	defer arena.Close()

	type bound struct {
		code *execution.Code
		k    uint64
	}
	var mu sync.Mutex
	var codes []bound
	var stop atomic.Bool
	var calls atomic.Int64
	var callers sync.WaitGroup
	for c := range 4 {
		callers.Go(func() {
			random := rand.New(rand.NewPCG(uint64(c), 3))
			value := new(uint64)
			for !stop.Load() {
				mu.Lock()
				if len(codes) == 0 {
					mu.Unlock()
					runtime.Gosched()
					continue
				}
				b := codes[random.IntN(len(codes))]
				mu.Unlock()
				*value = random.Uint64() >> 1
				x := random.Uint64() >> 2
				expect := *value + x + b.k
				got, err := b.code.Call(execution.Words(value, x)...)
				if err != nil || uint64(got) != expect {
					t.Errorf("Call = %d, %v; want %d", got, err, expect)
					return
				}
				entry, err := b.code.EntryAddress()
				if err != nil {
					t.Error(err)
					return
				}
				if got := enterprobe.Enter(entry, uintptr(unsafe.Pointer(value)), uintptr(x)); uint64(got) != expect {
					t.Errorf("raw entry = %d; want %d", got, expect)
					return
				}
				calls.Add(2)
			}
		})
	}
	rounds := 64
	if testing.Short() {
		rounds = 16
	}
	var binders sync.WaitGroup
	for w := range 4 {
		binders.Go(func() {
			random := rand.New(rand.NewPCG(uint64(w), 9))
			for range rounds {
				if t.Failed() {
					return
				}
				picks := []int{}
				batch := []*execution.Template{filler}
				for range 1 + random.IntN(6) {
					i := random.IntN(len(templates))
					picks = append(picks, i)
					batch = append(batch, templates[i])
				}
				got, err := arena.BindAll(batch, nil)
				if err != nil {
					t.Errorf("BindAll: %v", err)
					return
				}
				got[0].Close() // its pages stay for the others
				mu.Lock()
				for j, i := range picks {
					codes = append(codes, bound{got[j+1], want(i)})
				}
				mu.Unlock()
			}
		})
	}
	binders.Wait()
	for calls.Load() < 1000 && !t.Failed() {
		runtime.Gosched()
	}
	stop.Store(true)
	callers.Wait()
	for _, b := range codes {
		if err := b.code.Close(); err != nil {
			t.Fatal(err)
		}
	}
	whole, err := execution.NewTemplate(make([]byte, arenaSize), nil, nil, execution.CodeOptions{}, goregister.Frame{}).BindIn(arena, nil)
	if err != nil {
		t.Fatalf("the arena did not drain: %v", err)
	}
	whole.Close()
}

// TestForeignFrameRecord checks that a ContextForeign function that makes a
// call opens a frame record and points X29 at it, as Apple's arm64 rules
// require: a C callee finds X29 within the caller's frame, just above its
// own entry SP. The record either ends the chain or links to a record
// above it on the system stack whose saved LR returns into Go code. Under
// runtime.cgocall (Linux, and darwin with fake cgo) asmcgocall enters the
// thunk with g0's saved frame pointer, which is zero, so the chain ends;
// under darwin's libSystem call path (nyanjit_no_fakecgo) the record above
// is runtime.syscallN_trampoline's.
func TestForeignFrameRecord(t *testing.T) {
	stub := func(words ...uint32) uintptr {
		var code []byte
		for _, word := range words {
			code = binary.LittleEndian.AppendUint32(code, word)
		}
		c, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		address, err := c.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		return address
	}
	// X29 less the callee's SP, and the caller's record's link less X29.
	record := stub(0x910003e1, 0xcb0103a0, 0xd65f03c0)           // MOV X1, SP; SUB X0, X29, X1; RET
	link := stub(0xaa1d03e1, 0xf9400022, 0xcb010040, 0xd65f03c0) // MOV X1, X29; LDR X2, [X1]; SUB X0, X2, X1; RET
	ret := stub(0xaa1d03e1, 0xf9400022, 0xf9400440, 0xd65f03c0)  // MOV X1, X29; LDR X2, [X1]; LDR X0, [X2, #8]; RET
	saved := stub(0xaa1d03e1, 0xf9400020, 0xd65f03c0)            // MOV X1, X29; LDR X0, [X1]; RET
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		t.Run(fmt.Sprint(tier), func(t *testing.T) {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: runtime.GOARCH, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			call := func(address uintptr) (uint64, string) {
				b := n.NewBuilderFor(target, foreignShape)
				x := b.Param()
				r := b.Call(abi.C, b.ConstNative(uint64(address)), abi.Signature{Results: []abi.Word{{Bits: 64}}})[0]
				b.Return(b.Add(r, x))
				u, err := b.Lower()
				if err != nil {
					t.Fatal(err)
				}
				l, _ := u.Listing()
				tmpl, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				code, err := tmpl.Bind(nil)
				if err != nil {
					t.Fatal(err)
				}
				defer code.Close()
				got, err := code.Call(execution.Words(uint64(5))...)
				if err != nil {
					t.Fatal(err)
				}
				return uint64(got) - 5, l
			}
			if d, l := call(record); int64(d) < 0 || d > 4096 || d%16 != 0 {
				t.Fatalf("X29 is %d bytes above the callee's SP:\n%s", int64(d), l)
			}
			if fp, _ := call(saved); fp == 0 {
				return
			}
			// The record above belongs to Go assembly (the runtime's
			// libSystem trampoline), whose record sits 8 bytes below its
			// frame (saved FP at SP-8): 8-byte aligned, not 16. Its saved
			// LR returns into Go code.
			if d, l := call(link); int64(d) <= 0 || d%8 != 0 || d > 256<<10 {
				t.Fatalf("the caller's record is %d bytes above the function's:\n%s", int64(d), l)
			}
			if lr, l := call(ret); runtime.FuncForPC(uintptr(lr)) == nil {
				t.Fatalf("the caller's record holds return address %#x, outside Go code:\n%s", lr, l)
			}
		})
	}
}
