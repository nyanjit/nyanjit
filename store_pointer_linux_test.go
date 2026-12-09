//go:build nyanjit_go_write_barrier && linux && (amd64 || arm64)

package nyanjit_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// The runtime's write-barrier flag, read by the kernels to report whether
// a call ran while the GC marked (the flag cannot change during the call:
// these kernels have no async-safe scope, so no safe point).
//
//go:linkname testWriteBarrier runtime.writeBarrier
var testWriteBarrier struct {
	enabled bool
	pad     [3]byte
	alignme uint64
}

func writeBarrierFlag() uintptr { return uintptr(unsafe.Pointer(&testWriteBarrier)) }

// wbConfig is one way to compile and enter a kernel: a LeafFunc of
// ContextNative or a Func of ContextGoManaged, at either tier, from a sealed
// program (Lower) or a Stream (NewBuilderFor). ssa runs the child with
// NYANJIT_INTERNAL_OPTIMIZED=ssa, which sends every TierOptimized function
// through the SSA pipeline instead of the baseline engine.
type wbConfig struct {
	name    string
	tier    compile.Tier
	managed bool
	stream  bool
	harden  bool
	ssa     bool
}

var wbConfigs = []wbConfig{
	{name: "leaf-baseline", tier: compile.TierBaseline},
	{name: "leaf-optimized", tier: compile.TierOptimized},
	{name: "leaf-optimized-stream", tier: compile.TierOptimized, stream: true},
	{name: "managed-baseline", tier: compile.TierBaseline, managed: true},
	{name: "managed-optimized", tier: compile.TierOptimized, managed: true},
	{name: "leaf-baseline-hardened", tier: compile.TierBaseline, harden: true},
	{name: "ssa-leaf", tier: compile.TierOptimized, ssa: true},
	{name: "ssa-leaf-stream", tier: compile.TierOptimized, stream: true, ssa: true},
	{name: "ssa-managed", tier: compile.TierOptimized, managed: true, ssa: true},
	{name: "ssa-managed-stream", tier: compile.TierOptimized, managed: true, stream: true, ssa: true},
	{name: "ssa-leaf-hardened", tier: compile.TierOptimized, harden: true, ssa: true},
}

func (c wbConfig) function() compile.Func {
	f := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}}
	if c.managed {
		f.Context, f.AssumePointerFree = compile.ContextGoManaged, true
	}
	f.Harden = c.harden
	return f
}

// wbBind compiles the kernel build makes and sets fptr to it. It returns
// what must stay reachable while the function runs.
func wbBind(t testing.TB, c wbConfig, build func(b *nyanjit.Builder), fptr any) any {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: c.tier})
	if err != nil {
		t.Fatal(err)
	}
	var unit *compile.Unit
	if c.stream {
		b := nyanjit.NewBuilderFor(target, c.function())
		build(b)
		unit, err = b.Lower()
	} else {
		b := nyanjit.NewBuilder()
		build(b)
		program, ferr := b.Finish()
		if ferr != nil {
			t.Fatal(ferr)
		}
		unit, err = compile.Lower(target, program, c.function())
	}
	if err != nil {
		t.Fatalf("%s: lower: %v", c.name, err)
	}
	template, err := unit.Template()
	if err != nil {
		t.Fatalf("%s: template: %v", c.name, err)
	}
	code, err := template.Bind(nil)
	if err != nil {
		t.Fatalf("%s: bind: %v", c.name, err)
	}
	if c.managed {
		if err := code.Func(fptr); err != nil {
			t.Fatal(err)
		}
		return code
	}
	lease, err := code.LeafFunc(fptr)
	if err != nil {
		t.Fatal(err)
	}
	return lease
}

const wbMagic = 0x5eedc0defeedface

type wbPayload struct {
	magic uint64
	id    int
	pad   [6]uint64
}

type wbBox struct {
	p   *wbPayload
	pad [3]uint64
}

// moveKernel is func(src, dst, flag uintptr) uintptr: dst.p = src.p;
// src.p = nil, both with the barrier (Ekuma's reproducer); it returns the
// flag's word.
func moveKernel(b *nyanjit.Builder) {
	src, dst, flag := b.ParamNative(), b.ParamNative(), b.ParamNative()
	f := b.CastUnsigned(b.Load32(flag), 64)
	b.StorePointer(dst, b.Load64(src))
	b.StorePointer(src, b.ConstNative(0))
	b.Return(f)
}

// copyKernel is func(dst, src, n, flag uintptr) uintptr: for i < n,
// dst[i] = src[i] and src[i] = nil, each with the barrier: 2n barriered
// stores in one call, which fill the write-barrier buffer (512 entries)
// several times when n is 1024. It returns the flag's word.
func copyKernel(b *nyanjit.Builder) {
	dst, src, n, flag := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
	f := b.CastUnsigned(b.Load32(flag), 64)
	i := b.Var(b.ConstNative(0))
	loop, done := b.NewLabel(), b.NewLabel()
	b.Bind(loop)
	x := b.Get(i)
	b.Branch(b.Compare(x, ir.BranchAboveEqual, n), done)
	off := b.ShiftLeft(x, 3)
	s := b.Add(src, off)
	b.StorePointer(b.Add(dst, off), b.Load64(s))
	b.StorePointer(s, b.ConstNative(0))
	b.Set(i, b.Add(x, b.ConstNative(1)))
	b.Jump(loop)
	b.Bind(done)
	b.Return(f)
}

// wbLiveInts and wbLiveFloats are the values liveKernel keeps live across
// its barriered stores: enough integers to reach arm64 X25 and X27, which
// gcWriteBarrier2 writes, and floats in FP registers, which its flush path
// may clobber.
const (
	wbLiveInts   = 26
	wbLiveFloats = 20
)

// liveKernel is func(src, dst, seed, out uintptr) uintptr: it computes
// integers and floats from seed, moves the pointer as moveKernel does, then
// folds the values into its result; out[0] receives the flag's word, read
// from out[1]. It also stores each value to out[2:] before the barrier, so
// that the SSA pipeline, which schedules pure values at their uses,
// computes them before it too.
func liveKernel(b *nyanjit.Builder) {
	src, dst, seed, out := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
	b.Store64(out, b.CastUnsigned(b.Load32(b.Load64(b.Add(out, b.ConstNative(8)))), 64))
	// The live values are 64-bit data words, stored with Store64.
	seed = b.CastUnsigned(seed, 64)
	var ints []nyanjit.Value
	for k := range wbLiveInts {
		ints = append(ints, b.Add(b.Mul(seed, b.Const(uint64(2*k+3))), b.Const(uint64(k))))
	}
	var floats []nyanjit.Value
	for k := range wbLiveFloats {
		floats = append(floats, b.FMul(b.FFromSigned(b.Add(seed, b.Const(uint64(k))), 64), b.Float64(1.5+float64(k))))
	}
	for k, x := range append(append([]nyanjit.Value(nil), ints...), floats...) {
		b.Store64(b.Add(out, b.ConstNative(uint64(16+8*k))), x)
	}
	b.StorePointer(dst, b.Load64(src))
	b.StorePointer(src, b.ConstNative(0))
	sum := b.Const(0)
	for k, x := range ints {
		sum = b.Add(sum, b.Mul(x, b.Const(uint64(k+1))))
	}
	fsum := b.Float64(0)
	for _, x := range floats {
		fsum = b.FAdd(fsum, x)
	}
	b.Return(b.Add(sum, b.FToSigned(fsum, 64)))
}

func liveExpected(seed uint64) uint64 {
	sum := uint64(0)
	for k := range wbLiveInts {
		sum += (seed*uint64(2*k+3) + uint64(k)) * uint64(k+1)
	}
	fsum := 0.0
	for k := range wbLiveFloats {
		fsum += float64(int64(seed)+int64(k)) * (1.5 + float64(k))
	}
	return sum + uint64(int64(fsum))
}

// vectorKernel is func(src, dst, vec, flag uintptr) uintptr: it loads
// four 128-bit vectors from vec, moves the pointer as moveKernel does, and
// stores their sums back to vec: the vectors stay live in registers across
// the barrier, whose flush path may clobber all 128 bits.
func vectorKernel(b *nyanjit.Builder) {
	src, dst, vec, flag := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
	f := b.CastUnsigned(b.Load32(flag), 64)
	t := ir.Vec(2, 64)
	var vs []nyanjit.Value
	for k := range 4 {
		v := b.VLoad(t, b.Add(vec, b.ConstNative(uint64(16*k))))
		vs = append(vs, b.Add(v, v))
	}
	b.StorePointer(dst, b.Load64(src))
	b.StorePointer(src, b.ConstNative(0))
	for k, v := range vs {
		b.VStore(b.Add(vec, b.ConstNative(uint64(16*k))), b.Add(v, vs[(k+1)%4]))
	}
	b.Return(f)
}

// clearKernel is func(slot, flag uintptr) uintptr: *slot = nil with the
// barrier, which must record the old pointer: the caller may hold it only
// on its stack, which the collector scanned before.
func clearKernel(b *nyanjit.Builder) {
	slot, flag := b.ParamNative(), b.ParamNative()
	f := b.CastUnsigned(b.Load32(flag), 64)
	b.StorePointer(slot, b.ConstNative(0))
	b.Return(f)
}

// ifaceKernel is func(src, dst, flag uintptr) uintptr for interface
// slots: both words of *dst = *src and *src = nil, four barriered stores,
// the type word first.
func ifaceKernel(b *nyanjit.Builder) {
	src, dst, flag := b.ParamNative(), b.ParamNative(), b.ParamNative()
	f := b.CastUnsigned(b.Load32(flag), 64)
	eight := b.ConstNative(8)
	b.StorePointer(dst, b.Load64(src))
	b.StorePointer(b.Add(dst, eight), b.Load64(b.Add(src, eight)))
	b.StorePointer(src, b.ConstNative(0))
	b.StorePointer(b.Add(src, eight), b.ConstNative(0))
	b.Return(f)
}

// gcPressure runs the collector continuously until stop is closed.
func gcPressure(stop chan struct{}, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()
}

// wbChildEnv names the scenario a child process runs (TestStorePointerChild).
const wbChildEnv = "NYANJIT_WB_CHILD"

// TestStorePointerGC runs each scenario in each configuration in a child
// process under GODEBUG=gccheckmark=1,clobberfree=1: the runtime verifies
// every mark phase and overwrites freed objects, so a lost pointer either
// fails the checkmark or the payloads' sentinels.
func TestStorePointerGC(t *testing.T) {
	if testing.Short() {
		t.Skip("GC stress in child processes")
	}
	rounds := 6
	if s := os.Getenv("NYANJIT_WB_ROUNDS"); s != "" {
		rounds, _ = strconv.Atoi(s)
	}
	for _, scenario := range []string{"move", "copy", "live", "iface", "vector", "stash"} {
		for _, c := range wbConfigs {
			t.Run(scenario+"/"+c.name, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
				defer cancel()
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStorePointerChild$", "-test.count=1", "-test.v")
				cmd.Env = append(os.Environ(), wbChildEnv+"="+scenario+"/"+c.name+"/"+strconv.Itoa(rounds), "GODEBUG=gccheckmark=1,clobberfree=1")
				if c.ssa {
					cmd.Env = append(cmd.Env, "NYANJIT_INTERNAL_OPTIMIZED=ssa")
				}
				out, err := cmd.CombinedOutput()
				text := string(out)
				if err != nil || !strings.Contains(text, "wb-child-ok") {
					if len(text) > 4000 {
						text = text[:4000]
					}
					t.Fatalf("child failed: %v\n%s", err, text)
				}
				for _, line := range strings.Split(text, "\n") {
					if strings.Contains(line, "wb-child-ok") {
						t.Log(strings.TrimSpace(line))
					}
				}
			})
		}
	}
}

// TestStorePointerChild is a scenario of TestStorePointerGC, run in a child
// process; it prints "wb-child-ok" and how many calls ran while the GC
// marked (in which every barriered store took the slow path).
func TestStorePointerChild(t *testing.T) {
	spec := os.Getenv(wbChildEnv)
	if spec == "" {
		t.Skip("run by TestStorePointerGC")
	}
	parts := strings.Split(spec, "/")
	rounds, _ := strconv.Atoi(parts[2])
	var c wbConfig
	for _, x := range wbConfigs {
		if x.name == parts[1] {
			c = x
		}
	}
	debug.SetGCPercent(1)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	gcPressure(stop, &wg)
	var marked, calls int
	switch parts[0] {
	case "move":
		marked, calls = runMove(t, c, rounds)
	case "copy":
		marked, calls = runCopy(t, c, rounds)
	case "live":
		marked, calls = runLive(t, c, rounds)
	case "iface":
		marked, calls = runIface(t, c, rounds)
	case "vector":
		marked, calls = runVector(t, c, rounds)
	case "stash":
		marked, calls = runStash(t, c, rounds)
	default:
		t.Fatalf("unknown scenario %q", parts[0])
	}
	close(stop)
	wg.Wait()
	if marked == 0 {
		t.Fatalf("no call ran while the GC marked (%d calls)", calls)
	}
	fmt.Printf("wb-child-ok %s: %d of %d calls while marking\n", spec, marked, calls)
}

var wbGarbage [][]byte

func churn(k int) {
	if k%64 == 0 {
		wbGarbage = append(wbGarbage, make([]byte, 256))
		if len(wbGarbage) > 4096 {
			wbGarbage = wbGarbage[:0]
		}
	}
}

func runMove(t *testing.T, c wbConfig, rounds int) (marked, calls int) {
	var fn func(src, dst, flag uintptr) uintptr
	keep := wbBind(t, c, moveKernel, &fn)
	const n = 1 << 14
	boxes := make([]*wbBox, n)
	for i := range boxes {
		boxes[i] = &wbBox{}
	}
	for i := 0; i < n; i += 2 {
		boxes[i].p = &wbPayload{magic: wbMagic, id: i}
	}
	r := rand.New(rand.NewPCG(1, 2))
	for round := range rounds {
		for k := range 200000 {
			i, j := r.IntN(n), r.IntN(n)
			if boxes[i].p == nil || boxes[j].p != nil {
				continue
			}
			if fn(uintptr(unsafe.Pointer(boxes[i])), uintptr(unsafe.Pointer(boxes[j])), writeBarrierFlag()) != 0 {
				marked++
			}
			calls++
			churn(k)
		}
		count := 0
		for _, bx := range boxes {
			if bx.p != nil {
				if bx.p.magic != wbMagic {
					t.Fatalf("round %d: payload corrupted (magic %#x)", round, bx.p.magic)
				}
				count++
			}
		}
		if count != n/2 {
			t.Fatalf("round %d: %d payloads, want %d", round, count, n/2)
		}
	}
	runtime.KeepAlive(boxes)
	runtime.KeepAlive(keep)
	return marked, calls
}

func runCopy(t *testing.T, c wbConfig, rounds int) (marked, calls int) {
	var fn func(dst, src, n, flag uintptr) uintptr
	keep := wbBind(t, c, copyKernel, &fn)
	// Arrays in separate objects, half of them full: a call empties a full
	// one into an empty one, which the collector may have scanned already.
	const n, arrays = 1024, 32
	full := make([][]*wbPayload, arrays)
	for k := range full {
		full[k] = make([]*wbPayload, n)
		if k%2 == 0 {
			for i := range full[k] {
				full[k][i] = &wbPayload{magic: wbMagic, id: k*n + i}
			}
		}
	}
	r := rand.New(rand.NewPCG(9, 10))
	for round := range rounds * 500 {
		i, j := r.IntN(arrays), r.IntN(arrays)
		if full[i][0] == nil || full[j][0] != nil {
			continue
		}
		if fn(uintptr(unsafe.Pointer(&full[j][0])), uintptr(unsafe.Pointer(&full[i][0])), n, writeBarrierFlag()) != 0 {
			marked++
		}
		calls++
		for k := range 16 {
			churn(64 * k)
		}
		if round%50 == 0 {
			count := 0
			for _, a := range full {
				for _, p := range a {
					if p != nil {
						if p.magic != wbMagic {
							t.Fatalf("round %d: payload corrupted", round)
						}
						count++
					}
				}
			}
			if count != n*arrays/2 {
				t.Fatalf("round %d: %d payloads, want %d", round, count, n*arrays/2)
			}
		}
	}
	runtime.KeepAlive(full)
	runtime.KeepAlive(keep)
	return marked, calls
}

func runLive(t *testing.T, c wbConfig, rounds int) (marked, calls int) {
	var fn func(src, dst, seed, out uintptr) uintptr
	keep := wbBind(t, c, liveKernel, &fn)
	const n = 1 << 12
	boxes := make([]*wbBox, n)
	for i := range boxes {
		boxes[i] = &wbBox{}
	}
	for i := 0; i < n; i += 2 {
		boxes[i].p = &wbPayload{magic: wbMagic, id: i}
	}
	out := make([]uint64, 2+wbLiveInts+wbLiveFloats)
	out[1] = uint64(writeBarrierFlag())
	r := rand.New(rand.NewPCG(3, 4))
	for round := range rounds {
		for k := range 100000 {
			i, j := r.IntN(n), r.IntN(n)
			if boxes[i].p == nil || boxes[j].p != nil {
				continue
			}
			seed := r.Uint64() >> 20
			got := fn(uintptr(unsafe.Pointer(boxes[i])), uintptr(unsafe.Pointer(boxes[j])), uintptr(seed), uintptr(unsafe.Pointer(&out[0])))
			if want := liveExpected(seed); uint64(got) != want {
				t.Fatalf("round %d: seed %d: got %#x, want %#x (marking %d)", round, seed, got, want, out[0])
			}
			if out[0] != 0 {
				marked++
			}
			calls++
			churn(k)
		}
		for _, bx := range boxes {
			if bx.p != nil && bx.p.magic != wbMagic {
				t.Fatalf("round %d: payload corrupted", round)
			}
		}
	}
	runtime.KeepAlive(boxes)
	runtime.KeepAlive(keep)
	return marked, calls
}

type wbIfaceBox struct {
	v   any
	pad [2]uint64
}

func runIface(t *testing.T, c wbConfig, rounds int) (marked, calls int) {
	var fn func(src, dst, flag uintptr) uintptr
	keep := wbBind(t, c, ifaceKernel, &fn)
	// A type built at run time, whose descriptor lives in the GC heap.
	typ := reflect.StructOf([]reflect.StructField{
		{Name: "Magic", Type: reflect.TypeFor[uint64]()},
		{Name: "ID", Type: reflect.TypeFor[int]()},
		{Name: "Next", Type: reflect.TypeFor[*wbPayload]()},
	})
	const n = 1 << 12
	boxes := make([]*wbIfaceBox, n)
	for i := range boxes {
		boxes[i] = &wbIfaceBox{}
	}
	for i := 0; i < n; i += 2 {
		v := reflect.New(typ)
		v.Elem().Field(0).SetUint(wbMagic)
		v.Elem().Field(1).SetInt(int64(i))
		v.Elem().Field(2).Set(reflect.ValueOf(&wbPayload{magic: wbMagic, id: i}))
		boxes[i].v = v.Interface()
	}
	r := rand.New(rand.NewPCG(5, 6))
	for round := range rounds {
		for k := range 100000 {
			i, j := r.IntN(n), r.IntN(n)
			if boxes[i].v == nil || boxes[j].v != nil {
				continue
			}
			if fn(uintptr(unsafe.Pointer(&boxes[i].v)), uintptr(unsafe.Pointer(&boxes[j].v)), writeBarrierFlag()) != 0 {
				marked++
			}
			calls++
			churn(k)
		}
		count := 0
		for _, bx := range boxes {
			if bx.v == nil {
				continue
			}
			v := reflect.ValueOf(bx.v)
			if v.Type().Elem() != typ || v.Elem().Field(0).Uint() != wbMagic {
				t.Fatalf("round %d: interface value corrupted", round)
			}
			next := v.Elem().Field(2).Interface().(*wbPayload)
			if next.magic != wbMagic || int64(next.id) != v.Elem().Field(1).Int() {
				t.Fatalf("round %d: object behind interface corrupted", round)
			}
			count++
		}
		if count != n/2 {
			t.Fatalf("round %d: %d interfaces, want %d", round, count, n/2)
		}
	}
	runtime.KeepAlive(boxes)
	runtime.KeepAlive(keep)
	return marked, calls
}

func runVector(t *testing.T, c wbConfig, rounds int) (marked, calls int) {
	var fn func(src, dst, vec, flag uintptr) uintptr
	keep := wbBind(t, c, vectorKernel, &fn)
	const n = 1 << 12
	boxes := make([]*wbBox, n)
	for i := range boxes {
		boxes[i] = &wbBox{}
	}
	for i := 0; i < n; i += 2 {
		boxes[i].p = &wbPayload{magic: wbMagic, id: i}
	}
	vec := make([]uint64, 8)
	r := rand.New(rand.NewPCG(7, 8))
	for round := range rounds {
		for k := range 100000 {
			i, j := r.IntN(n), r.IntN(n)
			if boxes[i].p == nil || boxes[j].p != nil {
				continue
			}
			var in, want [8]uint64
			for l := range in {
				in[l] = r.Uint64()
			}
			for l := range want {
				want[l] = 2*in[l] + 2*in[(l+2)%8]
			}
			copy(vec, in[:])
			if fn(uintptr(unsafe.Pointer(boxes[i])), uintptr(unsafe.Pointer(boxes[j])), uintptr(unsafe.Pointer(&vec[0])), writeBarrierFlag()) != 0 {
				marked++
			}
			calls++
			for l := range want {
				if vec[l] != want[l] {
					t.Fatalf("round %d: lane %d: got %#x, want %#x", round, l, vec[l], want[l])
				}
			}
			churn(k)
		}
	}
	runtime.KeepAlive(boxes)
	runtime.KeepAlive(keep)
	return marked, calls
}

// runStash takes pointers out of the heap onto its stack: it copies a box's
// pointer to a local array, clears the box with clearKernel and puts the
// pointer back into another box later. Only the barrier's record of the old
// value keeps such an object alive when the collector has scanned this
// goroutine's stack before the clear.
//
//go:noinline
func runStash(t *testing.T, c wbConfig, rounds int) (marked, calls int) {
	var fn func(slot, flag uintptr) uintptr
	keep := wbBind(t, c, clearKernel, &fn)
	const n, held = 1 << 12, 32
	boxes := make([]*wbBox, n)
	for i := range boxes {
		boxes[i] = &wbBox{}
	}
	for i := 0; i < n; i += 2 {
		boxes[i].p = &wbPayload{magic: wbMagic, id: i}
	}
	r := rand.New(rand.NewPCG(11, 12))
	var stack [held]*wbPayload
	for round := range rounds * 2000 {
		got := 0
		for got < held {
			i := r.IntN(n)
			if boxes[i].p == nil {
				continue
			}
			stack[got] = boxes[i].p
			if fn(uintptr(unsafe.Pointer(&boxes[i].p)), writeBarrierFlag()) != 0 {
				marked++
			}
			calls++
			got++
		}
		for k := range 64 {
			churn(64 * k)
		}
		for k := range stack {
			p := stack[k]
			if p.magic != wbMagic {
				t.Fatalf("round %d: a held payload was freed (magic %#x)", round, p.magic)
			}
			for {
				j := r.IntN(n)
				if boxes[j].p == nil {
					boxes[j].p = p
					break
				}
			}
			stack[k] = nil
		}
	}
	for _, bx := range boxes {
		if bx.p != nil && bx.p.magic != wbMagic {
			t.Fatal("payload corrupted")
		}
	}
	runtime.KeepAlive(boxes)
	runtime.KeepAlive(keep)
	return marked, calls
}

// TestStorePointerSavesFP checks in liveKernel's listing that the slow path
// saves the FP registers that hold its live floats before the barrier call
// and restores them after it: wbBufFlush, Go code, may clobber them, but
// rarely does, so the GC scenarios alone seldom see a missing save. It
// checks the baseline engine, then the SSA pipeline in a child process with
// NYANJIT_INTERNAL_OPTIMIZED=ssa.
func TestStorePointerSavesFP(t *testing.T) {
	tiers := []compile.Tier{compile.TierBaseline}
	if os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
		tiers = []compile.Tier{compile.TierOptimized}
	} else {
		cmd := exec.Command(os.Args[0], "-test.run=^TestStorePointerSavesFP$", "-test.count=1")
		cmd.Env = append(os.Environ(), "NYANJIT_INTERNAL_OPTIMIZED=ssa")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("SSA pipeline: %v\n%s", err, out)
		}
	}
	for _, tier := range tiers {
		checkSavesFP(t, tier)
	}
}

func checkSavesFP(t *testing.T, tier compile.Tier) {
	saves := map[string]*regexp.Regexp{
		"arm64": regexp.MustCompile(`^[0-9a-f]+\s+str [DQ]\d+, \[SP, #\d+\]$`),
		"amd64": regexp.MustCompile(`^[0-9a-f]+\s+(movsd|movdqu|movq) (qword ptr )?\[RSP \+ (0x)?[0-9a-f]+\], xmm\d+$`),
	}
	restores := map[string]*regexp.Regexp{
		"arm64": regexp.MustCompile(`^[0-9a-f]+\s+ldr [DQ]\d+, \[SP, #\d+\]$`),
		"amd64": regexp.MustCompile(`^[0-9a-f]+\s+(movsd|movdqu|movq) xmm\d+, (qword ptr )?\[RSP \+ (0x)?[0-9a-f]+\]$`),
	}
	call := map[string]string{"arm64": "blr X16", "amd64": "call R11"}
	for _, arch := range []string{"arm64", "amd64"} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier, Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		b := nyanjit.NewBuilder()
		liveKernel(b)
		program, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		unit, err := compile.Lower(target, program, wbConfigs[0].function())
		if err != nil {
			t.Fatal(err)
		}
		listing, err := unit.Listing()
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(listing, "\n")
		// The first slow path follows the last return.
		ret := 0
		for k, line := range lines {
			if strings.HasSuffix(strings.TrimSpace(line), "ret") {
				ret = k
			}
		}
		before, after, phase := 0, 0, 0
		for _, line := range lines[ret+1:] {
			line = strings.TrimSpace(line)
			switch {
			case strings.HasSuffix(line, call[arch]):
				phase++
			case phase == 0 && saves[arch].MatchString(line):
				before++
			case phase == 1 && restores[arch].MatchString(line):
				after++
			}
			if phase > 1 {
				break
			}
		}
		if want := 8; before < want || after != before {
			t.Fatalf("%s tier %v: the slow path saves %d FP registers and restores %d, want at least %d each:\n%s", arch, tier, before, after, want, listing)
		}
	}
}
