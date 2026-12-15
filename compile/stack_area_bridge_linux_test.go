//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// The area bridge (compile/stack_bridge.go): C calls from Go-managed
// functions with stack-derived arguments receive a copy of the areas.

// bridgeCallees are generated C functions (ContextForeign) the tests'
// Go-managed functions call, and the Go callbacks some of them call.
var bridgeCallees struct {
	once sync.Once
	err  error
	// fill(p, seed): adds up p[0..8], sets p[i] = seed+i, returns the sum.
	// seed is a 64-bit argument: two words on 386.
	fill uintptr
	// record(p): reads a stackAddressRecord, returns A+2B+3C0+5C1+7C2,
	// sets C[2] = A+B and A = A+1.
	record uintptr
	// moveWrite(p, x): calls bridgeMoveCallback(x), which moves the
	// stack, then sets p[0] to its result and adds 1 to p[1].
	moveWrite uintptr
	// nest(p, x): calls bridgeNestCallback(x), which runs bridgeInner,
	// then sets p[1] = p[0] + its result.
	nest uintptr
	// fill2(p, seed): returns p[0]+p[1] and sets p[0], p[1] = seed, seed+1.
	fill2 uintptr
	// probe(p) returns p; writeAt(p, v) sets *p = v.
	probe, writeAt uintptr
	// align(a, b) returns (b&15) | (a&15)<<8.
	align uintptr
	// copy15 and copy9(p, dst) copy 15 or 9 words from p to dst.
	copy15, copy9 uintptr
	// alignCheck(p, mask): adds 1 to p[0] and returns its old value plus
	// (p & mask) << 16.
	alignCheck uintptr
}

// bridgeInner is the Go-managed function bridgeNestCallback runs.
var bridgeInner *execution.Code

// bridgeMoveCallback grows the goroutine stack by 100,000 frames and
// collects garbage, counts a move of its own frame in stackMoves, and
// returns x*3+1.
func bridgeMoveCallback(x uintptr) uintptr {
	return uintptr(stackMover(uint64(x)))
}

// bridgeNestCallback runs bridgeInner, a Go-managed function whose own C
// call takes the area bridge, while the caller's bridge call is active.
func bridgeNestCallback(x uintptr) uintptr {
	r, err := bridgeInner.Call(execution.Words(uint64(x))...)
	if err != nil {
		panic(err)
	}
	return r
}

// wide widens a native value to 64 bits.
func wide(b *n.Builder, v n.Value) n.Value { return b.CastUnsigned(v, 64) }

// native returns v's native low bits, widened to 64: a callback's result
// on 386 leaves EDX undefined.
func native(b *n.Builder, v n.Value) n.Value { return wide(b, b.CastNative(v)) }

func word(b *n.Builder, p n.Value, k int) n.Value {
	if k == 0 {
		return p
	}
	return b.Add(p, b.ConstNative(uint64(8*k)))
}

func bridgeCFunc(build func(b *n.Builder)) (uintptr, error) {
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		return 0, err
	}
	code, err := n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.C, Context: compile.ContextForeign,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		return 0, err
	}
	// The callees live as long as the process.
	return code.EntryAddress()
}

func setupBridgeCallees(t *testing.T) {
	t.Helper()
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	c := &bridgeCallees
	c.once.Do(func() {
		moveCallback, err := execution.RegisterForeignCallback(bridgeMoveCallback)
		if err != nil {
			c.err = err
			return
		}
		nestCallback, err := execution.RegisterForeignCallback(bridgeNestCallback)
		if err != nil {
			c.err = err
			return
		}
		build := []struct {
			to    *uintptr
			build func(b *n.Builder)
		}{
			{&c.fill, func(b *n.Builder) {
				p, seed := b.ParamNative(), b.Param()
				old := b.Const(0)
				for i := range 9 {
					old = b.Add(old, b.Load64(word(b, p, i)))
					b.Store64(word(b, p, i), b.Add(seed, b.Const(uint64(i))))
				}
				b.Return(old)
			}},
			{&c.record, func(b *n.Builder) {
				p := b.ParamNative()
				a, bb := b.Load64(word(b, p, 0)), b.Load64(word(b, p, 1))
				r := b.Add(a, b.Mul(bb, b.Const(2)))
				for k, m := range []uint64{3, 5, 7} {
					r = b.Add(r, b.Mul(b.Load64(word(b, p, 2+k)), b.Const(m)))
				}
				b.Store64(word(b, p, 4), b.Add(a, bb))
				b.Store64(p, b.Add(a, b.Const(1)))
				b.Return(r)
			}},
			{&c.moveWrite, func(b *n.Builder) {
				p, x := b.ParamNative(), b.ParamNative()
				r := native(b, b.CallC(b.ConstNative(uint64(moveCallback)), x))
				b.Store64(p, r)
				b.Store64(word(b, p, 1), b.Add(b.Load64(word(b, p, 1)), b.Const(1)))
				b.Return(r)
			}},
			{&c.nest, func(b *n.Builder) {
				p, x := b.ParamNative(), b.ParamNative()
				r := native(b, b.CallC(b.ConstNative(uint64(nestCallback)), x))
				b.Store64(word(b, p, 1), b.Add(b.Load64(p), r))
				b.Return(r)
			}},
			{&c.fill2, func(b *n.Builder) {
				p, seed := b.ParamNative(), b.Param()
				old := b.Add(b.Load64(p), b.Load64(word(b, p, 1)))
				b.Store64(p, seed)
				b.Store64(word(b, p, 1), b.Add(seed, b.Const(1)))
				b.Return(old)
			}},
			{&c.probe, func(b *n.Builder) { b.Return(wide(b, b.ParamNative())) }},
			{&c.writeAt, func(b *n.Builder) {
				p, v := b.ParamNative(), b.Param()
				b.Store64(p, v)
				b.Return(b.Const(0))
			}},
			{&c.align, func(b *n.Builder) {
				x, y := b.ParamNative(), b.ParamNative()
				fifteen := b.ConstNative(15)
				b.Return(wide(b, b.Or(b.And(y, fifteen), b.ShiftLeft(b.And(x, fifteen), 8))))
			}},
			{&c.alignCheck, func(b *n.Builder) {
				p, mask := b.ParamNative(), b.ParamNative()
				v := b.Load64(p)
				b.Store64(p, b.Add(v, b.Const(1)))
				b.Return(b.Add(v, b.ShiftLeft(wide(b, b.And(p, mask)), 16)))
			}},
			{&c.copy15, bridgeCopy(15)},
			{&c.copy9, bridgeCopy(9)},
		}
		for _, f := range build {
			if *f.to, c.err = bridgeCFunc(f.build); c.err != nil {
				return
			}
		}
	})
	if c.err != nil {
		t.Fatal(c.err)
	}
}

func bridgeCopy(words int) func(b *n.Builder) {
	return func(b *n.Builder) {
		p, dst := b.ParamNative(), b.ParamNative()
		for i := range words {
			b.Store64(word(b, dst, i), b.Load64(word(b, p, i)))
		}
		b.Return(b.Const(0))
	}
}

// bridgeTiers lowers build at both tiers as managedTiers does. A ppc64le C
// entry, whose saves need a frame above the former 640-byte managed-frame
// limit, runs too: its split prologue grows the stack.
func bridgeTiers(t *testing.T, name string, f compile.Func, build func(*n.Builder)) [2]*execution.Code {
	t.Helper()
	if runtime.GOARCH == "ppc64le" && name == "C" && !compile.SplitPrologues {
		t.Skip("ppc64le managed C frame exceeds the managed-frame limit")
	}
	codes, _ := managedTiers(t, f, build)
	t.Cleanup(func() {
		for _, code := range codes {
			if code != nil {
				code.Close()
			}
		}
	})
	return codes
}

// bridgeRun runs t's body at both tiers through the engine and then
// through the SSA pipeline.
func bridgeRun(t *testing.T, body func(t *testing.T, name string, f compile.Func)) {
	setupBridgeCallees(t)
	run := func(t *testing.T) {
		for name, f := range managedFuncs() {
			t.Run(name, func(t *testing.T) { body(t, name, f) })
		}
	}
	t.Run("engine", run)
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		run(t)
	})
}

// bridgeHeapRoot keeps bridgeHeap's slices in the heap.
var bridgeHeapRoot []uint64

// bridgeHeap returns n words in the heap, whose address a stack move cannot
// change, unlike a slice that does not escape.
func bridgeHeap(n int) []uint64 {
	bridgeHeapRoot = make([]uint64, n)
	return bridgeHeapRoot
}

func bridgeCall(t *testing.T, k int, code *execution.Code, want uint64, args ...any) {
	t.Helper()
	lo, hi, err := code.CallPair(execution.Words(args...)...)
	if err != nil {
		t.Fatalf("tier %d: %v", k, err)
	}
	if got := execution.Wide(lo, hi); got != want {
		t.Errorf("tier %d: %v: got %#x, want %#x", k, args, got, want)
	}
}

// A C callee reads and writes an array of nine words (an outbound block
// over eight words) and a record through pointers into the areas: its
// writes are visible after the call, and the areas' other contents survive.
func TestStackAreaBridgeCalls(t *testing.T) {
	requireForeign(t)
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		c := &bridgeCallees
		codes := bridgeTiers(t, name, f, func(b *n.Builder) {
			x := b.Param()
			arr := n.StackData[[9]uint64](b)
			rec := n.StackData[stackAddressRecord](b)
			for i := range 9 {
				arr.At(fmt.Sprintf("[%d]", i)).Store(b.Const(uint64(100 * i)))
			}
			rec.At("A").Store(x)
			rec.At("B").Store(b.Mul(x, b.Const(2)))
			for k := range 3 {
				rec.At(fmt.Sprintf("C[%d]", k)).Store(b.Add(x, b.Const(uint64(k+1))))
			}
			old := b.CallC(b.ConstNative(uint64(c.fill)), arr.Addr(), x)
			r := b.CallC(b.ConstNative(uint64(c.record)), rec.Addr())
			sum := b.Add(old, r)
			for i := range 9 {
				sum = b.Add(sum, arr.At(fmt.Sprintf("[%d]", i)).Load())
			}
			b.Return(b.Add(sum, b.Add(rec.At("C[2]").Load(), rec.At("A").Load())))
		})
		for k, code := range codes {
			if code == nil {
				continue
			}
			for _, x := range []uint64{1, 1000, 1 << 40} {
				bridgeCall(t, k, code, 33*x+3671, x)
			}
		}
	})
}

// A C callee calls back into Go, which grows the goroutine stack by
// 100,000 frames and collects garbage with GOGC=1; the callee then writes
// through its pointer. The writes land in the moved frame.
func TestStackAreaBridgeStackMove(t *testing.T) {
	requireForeign(t)
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		c := &bridgeCallees
		codes := bridgeTiers(t, name, f, func(b *n.Builder) {
			x := b.Param()
			area := n.StackData[[2]uint64](b)
			area.At("[1]").Store(x)
			r := native(b, b.CallC(b.ConstNative(uint64(c.moveWrite)), area.Addr(), b.CastNative(x)))
			b.Return(b.Add(r, b.Add(area.At("[0]").Load(), area.At("[1]").Load())))
		})
		for k, code := range codes {
			if code == nil {
				continue
			}
			before := stackMoves.Load()
			var wg sync.WaitGroup
			for g := range 2 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for _, x := range []uint64{1, 1000 + uint64(g), 1 << 20} {
						bridgeCall(t, k, code, (3*x+1)*2+x+1, x)
					}
				}()
			}
			wg.Wait()
			if stackMoves.Load() == before {
				t.Errorf("tier %d: the goroutine stack never moved during a callback", k)
			}
		}
	})
}

// The function runs at increasing stack depths in fresh goroutines, so
// that the bridge's own prologue grows the stack at some depth.
func TestStackAreaBridgePrologueGrowth(t *testing.T) {
	requireForeign(t)
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		c := &bridgeCallees
		codes := bridgeTiers(t, name, f, func(b *n.Builder) {
			x := b.Param()
			area := n.StackData[[2]uint64](b)
			area.At("[0]").Store(b.Const(5))
			old := b.CallC(b.ConstNative(uint64(c.fill2)), area.Addr(), x)
			b.Return(b.Add(old, b.Add(area.At("[0]").Load(), area.At("[1]").Load())))
		})
		for k, code := range codes {
			if code == nil {
				continue
			}
			for depth := 0; depth < 600; depth += 3 {
				done := make(chan struct{})
				go func() {
					defer close(done)
					bridgeAtDepth(depth, func() { bridgeCall(t, k, code, 5+2*uint64(depth)+1, uint64(depth)) })
				}()
				<-done
			}
		}
	})
}

//go:noinline
func bridgeAtDepth(depth int, f func()) {
	var pad [3]uint64
	pad[depth%3] = uint64(depth)
	if depth == 0 {
		f()
		return
	}
	bridgeAtDepth(depth-1, f)
	runtime.KeepAlive(&pad)
}

// A Select of a stack address and a heap pointer is a maybe argument: the
// bridge translates the stack address and passes the heap pointer as it is.
func TestStackAreaBridgeMaybe(t *testing.T) {
	requireForeign(t)
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		c := &bridgeCallees
		selected := func(b *n.Builder, area n.Data) n.Value {
			sel, heap := b.ParamNative(), b.ParamNative()
			return b.Select(sel, area.Addr(), heap)
		}
		probes := bridgeTiers(t, name, f, func(b *n.Builder) {
			area := n.StackData[[2]uint64](b)
			m := selected(b, area)
			b.Return(b.CallC(b.ConstNative(uint64(c.probe)), m))
		})
		writes := bridgeTiers(t, name, f, func(b *n.Builder) {
			area := n.StackData[[2]uint64](b)
			m := selected(b, area)
			v := b.Param()
			area.At("[0]").Store(b.Const(5))
			b.CallC(b.ConstNative(uint64(c.writeAt)), m, v)
			b.Return(area.At("[0]").Load())
		})
		// The slices must be in the heap: a split prologue may move this
		// goroutine's stack during the calls.
		heap := bridgeHeap(2)
		address := uintptr(unsafe.Pointer(&heap[0]))
		for k := range probes {
			if probes[k] == nil || writes[k] == nil {
				continue
			}
			bridgeCall(t, k, probes[k], uint64(address), uintptr(0), address)
			lo, hi, err := probes[k].CallPair(execution.Words(uintptr(1), address)...)
			if got := execution.Wide(lo, hi); err != nil || got == uint64(address) || got == 0 {
				t.Fatalf("tier %d: the stack case passed %#x, %v", k, got, err)
			}
			if t.Failed() {
				// A translated heap pointer would be written below.
				t.FailNow()
			}
			bridgeCall(t, k, writes[k], 77, uintptr(1), address, uint64(77))
			if heap[0] != 0 {
				t.Fatalf("tier %d: the stack case wrote the heap: %#x", k, heap[0])
			}
			bridgeCall(t, k, writes[k], 5, uintptr(0), address, uint64(99))
			if heap[0] != 99 {
				t.Fatalf("tier %d: the heap case wrote %#x, want 99", k, heap[0])
			}
			heap[0] = 0
		}
		runtime.KeepAlive(heap)
	})
}

// A 16-byte aligned area keeps its alignment in the copy: the C callee sees
// the aligned area's address congruent to 0 and the region's other area to the frame's
// modulo 16.
func TestStackAreaBridgeAlignment(t *testing.T) {
	requireForeign(t)
	if runtime.GOARCH == "386" {
		t.Skip("386 stack areas align to 4 bytes at most")
	}
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		if runtime.GOARCH == "ppc64le" && name == "C" && !compile.SplitPrologues {
			t.Skip("ppc64le managed C frame exceeds the managed-frame limit")
		}
		c := &bridgeCallees
		areas := []ir.StackArea{{Bytes: 8, Align: 8}, {Bytes: 32, Align: 16}}
		p := stackFixtureProgramAreas(t, 64, areas, func(fx *stackFixture) {
			target := fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpConst, Imm: uint64(c.align)})
			r := fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpCallC, Args: []int{target, fx.sa(fx.entry, 0), fx.sa(fx.entry, 1)}})
			low := fx.op(fx.entry, ir.OpAnd, fx.sa(fx.entry, 0), fx.constant(fx.entry, 15))
			fx.r.pb.Return(fx.entry, fx.op(fx.entry, ir.OpXor, r, fx.op(fx.entry, ir.OpMul, low, fx.constant(fx.entry, 256))))
		})
		for k, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("tier %d: %v", k, err)
			}
			tmpl, err := u.Template()
			if err != nil {
				t.Fatalf("tier %d: %v", k, err)
			}
			code, err := tmpl.Bind(nil)
			if err != nil {
				t.Fatalf("tier %d: %v", k, err)
			}
			// Different depths give the frame different addresses
			// modulo 16 where the Go stack is only 8-byte aligned.
			for depth := range 8 {
				bridgeAtDepth(depth, func() { bridgeCall(t, k, code, 0, uint64(depth)) })
			}
			code.Close()
		}
	})
}

// An area aligned above 16 keeps its alignment in the copy: the region's
// buffer agrees with it modulo the areas' largest alignment. The C callee
// sees a 32-, 64- or 256-byte aligned address at every frame depth and
// after a callback that moves the stack, and its write lands in the area,
// whose address the function computes again after the call.
func TestStackAreaBridgeOverAligned(t *testing.T) {
	requireForeign(t)
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	bits := hostBits
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		if runtime.GOARCH == "ppc64le" && name == "C" && !compile.SplitPrologues {
			t.Skip("ppc64le managed C frame exceeds the managed-frame limit")
		}
		if compile.SplitPrologues {
			f.Stack.BytesAvailable = 4096
		}
		c := &bridgeCallees
		for _, align := range []int{32, 64, 256} {
			areas := []ir.StackArea{{Bytes: 8, Align: 8}, {Bytes: 32, Align: align}, {Bytes: 16, Align: 16}}
			// f(x) = x (the callee's view, with any misalignment above
			// bit 16) + (x + 1) + 5 + 7 + the moving callee's result.
			p := stackFixtureProgramAreas(t, bits, areas, func(fx *stackFixture) {
				fx.store(fx.entry, fx.sa(fx.entry, 0), fx.constant(fx.entry, 5))
				fx.store(fx.entry, fx.sa(fx.entry, 1), fx.x)
				fx.store(fx.entry, fx.sa(fx.entry, 2), fx.constant(fx.entry, 7))
				check := fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: uint64(c.alignCheck)})
				r := fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpCallC, Args: []int{check, fx.sa(fx.entry, 1), fx.constant(fx.entry, uint64(align-1))}})
				r = fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: r})
				// moveWrite(p, x) sets p[0] = 3x+1 and adds 1 to p[1].
				move := fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: uint64(c.moveWrite)})
				upper := fx.op(fx.entry, ir.OpAdd, fx.sa(fx.entry, 1), fx.constant(fx.entry, 16))
				fx.r.pb.Append(fx.entry, ir.Instruction{Op: ir.OpCallC, Args: []int{move, upper, fx.x}})
				sum := fx.op(fx.entry, ir.OpAdd, r, fx.load(fx.entry, fx.sa(fx.entry, 1)))
				sum = fx.op(fx.entry, ir.OpAdd, sum, fx.load(fx.entry, fx.sa(fx.entry, 0)))
				sum = fx.op(fx.entry, ir.OpAdd, sum, fx.load(fx.entry, fx.sa(fx.entry, 2)))
				words := fx.op(fx.entry, ir.OpAdd, fx.sa(fx.entry, 1), fx.constant(fx.entry, 16))
				sum = fx.op(fx.entry, ir.OpAdd, sum, fx.load(fx.entry, words))
				sum = fx.op(fx.entry, ir.OpAdd, sum, fx.load(fx.entry, fx.op(fx.entry, ir.OpAdd, words, fx.constant(fx.entry, 8))))
				fx.r.pb.Return(fx.entry, sum)
			})
			for k, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, p, f)
				if err != nil {
					t.Fatalf("align %d, tier %d: %v", align, k, err)
				}
				tmpl, err := u.Template()
				if errors.Is(err, compile.ErrBackendLimit) && !compile.SplitPrologues {
					// Without split prologues the frame cap is 640
					// bytes (240 on 386).
					t.Logf("align %d, tier %d: %v", align, k, err)
					continue
				}
				if err != nil {
					t.Fatalf("align %d, tier %d: %v", align, k, err)
				}
				code, err := tmpl.Bind(nil)
				if err != nil {
					t.Fatalf("align %d, tier %d: %v", align, k, err)
				}
				for depth := range 6 {
					bridgeAtDepth(depth, func() {
						x := uint64(depth + 1)
						want := x + (x + 1) + 5 + 7 + (3*x + 1) + 1
						lo, hi, err := code.CallPair(execution.Words(uintptr(x))...)
						got := execution.Wide(lo, hi)
						if bits == 32 {
							got = uint64(uint32(got))
						}
						if err != nil || got != want {
							t.Errorf("align %d, tier %d, depth %d: got %#x, %v, want %#x (misalignment shows above bit 16)", align, k, depth, got, err, want)
						}
					})
				}
				code.Close()
			}
		}
	})
}

// A Go-managed function's C callee calls back into Go, which runs another
// Go-managed function whose own C call takes the bridge while the first is
// active: each takes its own buffer.
func TestStackAreaBridgeNested(t *testing.T) {
	requireForeign(t)
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		c := &bridgeCallees
		outstanding := map[*byte]bool{}
		compile.SetAreaBridgeHook(t, func(event int, buffer []byte) {
			b := unsafe.SliceData(buffer)
			switch event {
			case compile.AreaPooled:
				if outstanding[b] {
					t.Errorf("a pooled buffer was taken twice")
				}
				outstanding[b] = true
			case compile.AreaReturned:
				delete(outstanding, b)
			}
		})
		inner := bridgeTiers(t, name, f, func(b *n.Builder) {
			x := b.Param()
			area := n.StackData[[3]uint64](b)
			area.At("[0]").Store(b.Const(7))
			r := b.CallC(b.ConstNative(uint64(c.fill2)), area.Addr(), x)
			b.Return(b.Add(r, b.Add(area.At("[0]").Load(), area.At("[1]").Load())))
		})
		outer := bridgeTiers(t, name, f, func(b *n.Builder) {
			x := b.Param()
			area := n.StackData[[2]uint64](b)
			area.At("[0]").Store(x)
			r := native(b, b.CallC(b.ConstNative(uint64(c.nest)), area.Addr(), b.CastNative(x)))
			b.Return(b.Add(r, b.Add(area.At("[0]").Load(), area.At("[1]").Load())))
		})
		defer func() { bridgeInner = nil }()
		for k := range outer {
			if outer[k] == nil || inner[k] == nil {
				continue
			}
			bridgeInner = inner[k]
			for _, x := range []uint64{1, 1000} {
				bridgeCall(t, k, outer[k], 6*x+16, x)
			}
		}
		if len(outstanding) != 0 {
			t.Errorf("%d pooled buffers were not returned", len(outstanding))
		}
	})
}

// Pooled buffers are cleared when they return, so a later call with a
// region of another size sees only its own areas; a hardened function never
// takes a pooled buffer.
func TestStackAreaBridgePool(t *testing.T) {
	requireForeign(t)
	bridgeRun(t, func(t *testing.T, name string, f compile.Func) {
		c := &bridgeCallees
		events := [3]int{}
		compile.SetAreaBridgeHook(t, func(event int, buffer []byte) {
			events[event]++
			if event == compile.AreaFresh {
				return
			}
			for i, v := range buffer {
				if v != 0 {
					t.Errorf("event %d: byte %d of a pooled buffer is %#x", event, i, v)
					return
				}
			}
		})
		small := func(b *n.Builder) {
			x, dst := b.Param(), b.ParamNative()
			area := n.StackData[[9]uint64](b)
			area.At("[0]").Store(x)
			b.Return(b.CallC(b.ConstNative(uint64(c.copy9)), area.Addr(), dst))
		}
		bigCodes := bridgeTiers(t, name, f, bridgeBig(c.copy15))
		smallCodes := bridgeTiers(t, name, f, small)
		hardened := f
		hardened.Harden = true
		hardCodes := bridgeTiers(t, name, hardened, small)
		dst := bridgeHeap(15)
		address := uintptr(unsafe.Pointer(&dst[0]))
		for k := range bigCodes {
			if bigCodes[k] == nil || smallCodes[k] == nil || hardCodes[k] == nil {
				continue
			}
			for round := range 3 {
				clear(dst)
				bridgeCall(t, k, bigCodes[k], 0, uint64(round+1)<<8, address)
				for i, v := range dst {
					if want := uint64(round+1)<<8 + uint64(i+1); v != want {
						t.Fatalf("tier %d: big word %d: %#x, want %#x", k, i, v, want)
					}
				}
				for _, code := range []*execution.Code{smallCodes[k], hardCodes[k]} {
					clear(dst)
					bridgeCall(t, k, code, 0, uint64(3), address)
					for i, v := range dst {
						want := uint64(0)
						if i == 0 {
							want = 3
						}
						if v != want {
							t.Fatalf("tier %d: small word %d: %#x, want %#x", k, i, v, want)
						}
					}
				}
			}
			runtime.KeepAlive(dst)
		}
		if events[compile.AreaPooled] == 0 || events[compile.AreaPooled] != events[compile.AreaReturned] {
			t.Errorf("pooled %d buffers, returned %d", events[compile.AreaPooled], events[compile.AreaReturned])
		}
		// Each round's hardened call, at each tier, takes a fresh buffer;
		// the others take pooled ones.
		fresh := 0
		for k := range hardCodes {
			if hardCodes[k] != nil && bigCodes[k] != nil && smallCodes[k] != nil {
				fresh += 3
			}
		}
		if events[compile.AreaFresh] != fresh {
			t.Errorf("fresh buffers: %d, want %d (hardened calls only)", events[compile.AreaFresh], fresh)
		}
	})
}

// bridgeBig fills a 15-word area and copies it out through a C call.
func bridgeBig(copy15 uintptr) func(b *n.Builder) {
	return func(b *n.Builder) {
		x, dst := b.Param(), b.ParamNative()
		area := n.StackData[[15]uint64](b)
		for i := range 15 {
			at := area.Addr()
			if i != 0 {
				at = b.Add(at, b.ConstNative(uint64(8*i)))
			}
			b.Store64(at, b.Add(x, b.Const(uint64(i+1))))
		}
		b.Return(b.CallC(b.ConstNative(uint64(copy15)), area.Addr(), dst))
	}
}
