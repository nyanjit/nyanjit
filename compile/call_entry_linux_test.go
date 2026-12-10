//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// oneWordCalls are the ways to enter a one-word entry.
var oneWordCalls = []struct {
	name string
	call func(c *execution.Code, x uintptr) (uintptr, error)
}{
	{"Call", func(c *execution.Code, x uintptr) (uintptr, error) { return c.Call(x) }},
	{"Call1", func(c *execution.Code, x uintptr) (uintptr, error) { return c.Call1(x) }},
}

// callPanicker panics for 13.
func callPanicker(x uintptr) uintptr {
	if x == 13 {
		panic("boom")
	}
	return x + 1
}

// TestCallPanicReleasesCall: a Go panic raised under Call or Call1 unwinds
// through the generated frames; the call's admission ends with it, so Close
// then runs the Finalizers.
func TestCallPanicReleasesCall(t *testing.T) {
	for _, entry := range oneWordCalls {
		t.Run(entry.name, func(t *testing.T) {
			var ran atomic.Bool
			program := &ir.Program{Instructions: []ir.Instruction{
				{Op: ir.OpParam, Bits: callNative},
				{Op: ir.OpConst, Bits: callNative, Imm: uint64(reflect.ValueOf(callPanicker).Pointer())},
				{Op: ir.OpCallGo, Bits: callNative, Args: []int{1, 0}},
			}, Result: 2, Finalizers: backend.Finalizers{backend.FinalizerFunc(func() { ran.Store(true) })}}
			code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
				Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
			if err != nil {
				t.Fatal(err)
			}
			if r, err := entry.call(code, 4); err != nil || r != 5 {
				t.Fatalf("call = %d, %v", r, err)
			}
			func() {
				defer func() {
					if v := recover(); v != "boom" {
						t.Fatalf("recovered %v", v)
					}
				}()
				entry.call(code, 13)
				t.Fatal("no panic")
			}()
			if err := code.Close(); err != nil {
				t.Fatal(err)
			}
			if !ran.Load() {
				t.Fatal("the panicking call kept its admission: Finalizers did not run")
			}
			if _, err := entry.call(code, 4); err != execution.ErrClosed {
				t.Fatalf("after Close: %v", err)
			}
		})
	}
}

// callWriteAfterMove moves the stack and returns 99.
func callWriteAfterMove(x uint64) uint64 {
	stackMover(x)
	return 99
}

// TestCallEscapesStackAddress: a uintptr(unsafe.Pointer(&local)) argument of
// Call or Call1 must move local to the heap (both are uintptrescapes), since
// the generated code stores through it after a Go call that moves the
// goroutine stack.
func TestCallEscapesStackAddress(t *testing.T) {
	code := callManaged(t, "escape", func(b *n.Builder) {
		p := b.ParamNative()
		v := b.CallGo(b.ConstNative(uint64(reflect.ValueOf(callWriteAfterMove).Pointer())), b.Const(1))
		b.Store64(p, v)
		b.Return(b.Const(0))
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			var local, local1 uint64
			if _, err := code.Call(uintptr(unsafe.Pointer(&local))); err != nil {
				t.Error(err)
			}
			if _, err := code.Call1(uintptr(unsafe.Pointer(&local1))); err != nil {
				t.Error(err)
			}
			if local != 99 || local1 != 99 {
				t.Errorf("Call: local = %d, Call1: local = %d after the call; want 99", local, local1)
			}
		})
	}
	wg.Wait()
}

// TestCallEntryRacesClose runs Call and Call1 against Close.
func TestCallEntryRacesClose(t *testing.T) {
	for round := range 64 {
		program := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: callNative}, {Op: ir.OpConst, Bits: callNative, Imm: 1}, {Op: ir.OpAdd, Bits: callNative, A: 0, B: 1}}, Result: 2}
		code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}})
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var closedSeen atomic.Int64
		for w := range 8 {
			wg.Go(func() {
				<-start
				for i := range 256 {
					r, err := oneWordCalls[(w+i)%2].call(code, uintptr(i))
					switch {
					case err == execution.ErrClosed:
						closedSeen.Add(1)
						return
					case err != nil || r != uintptr(i)+1:
						t.Errorf("round %d: %d, %v", round, r, err)
						return
					}
				}
			})
		}
		wg.Go(func() {
			<-start
			runtime.Gosched()
			if err := code.Close(); err != nil {
				t.Error(err)
			}
		})
		close(start)
		wg.Wait()
		if _, err := code.Call1(1); err != execution.ErrClosed {
			t.Fatalf("after Close: %v", err)
		}
	}
}

// TestCallWorkspace: a StackNoUse entry under register pressure spills to
// the per-call workspace, which Call and Call1 must allocate.
func TestCallWorkspace(t *testing.T) {
	program := &ir.Program{}
	add := func(ins ir.Instruction) int {
		program.Instructions = append(program.Instructions, ins)
		return len(program.Instructions) - 1
	}
	x := add(ir.Instruction{Op: ir.OpParam, Bits: callNative})
	var live []int
	for i := range 48 {
		k := add(ir.Instruction{Op: ir.OpConst, Bits: callNative, Imm: uint64(i*7 + 3)})
		live = append(live, add(ir.Instruction{Op: ir.OpMul, Bits: callNative, A: x, B: k}))
	}
	sum := live[len(live)-1]
	want := uint64(0)
	for i := len(live) - 1; i >= 0; i-- {
		want += 5 * uint64(i*7+3)
		if i != len(live)-1 {
			sum = add(ir.Instruction{Op: ir.OpAdd, Bits: callNative, A: sum, B: live[i]})
		}
	}
	program.Result = sum
	code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackNoUse}})
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	for _, entry := range oneWordCalls {
		if r, err := entry.call(code, 5); err != nil || uint64(r) != want&uint64(^uintptr(0)) {
			t.Fatalf("%s = %d, %v; want %d", entry.name, r, err, want)
		}
	}
}
