//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// callNative is the host's native word width.
var callNative = uint8(strconv.IntSize)

// oneWordCalls are the ways to enter a one-word entry.
var oneWordCalls = []struct {
	name string
	call func(c *execution.Code, x uintptr) (uintptr, error)
}{
	{"Call", func(c *execution.Code, x uintptr) (uintptr, error) { return c.Call(x) }},
	{"Call1", func(c *execution.Code, x uintptr) (uintptr, error) { return c.Call1(x) }},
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
