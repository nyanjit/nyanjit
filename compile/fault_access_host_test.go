//go:build linux || (darwin && arm64)

package compile_test

import (
	"fmt"
	"os"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/ir"
)

// TestFaultAccessStubMoves runs fault edges whose stubs move values through
// the transit register, into a handler that also reads the fault address,
// which the resuming signal handler passed in that register: the stub must
// store it before any move. The handler takes more parameters than there
// are registers of both banks, so some wait in stack slots, which the first edge fills
// with constants and the second from other slots, both through transit.
func TestFaultAccessStubMoves(t *testing.T) {
	requireForeign(t)
	h := faulthandler.Install(t)
	defer h.Report(t)
	mem, page, guard := faulthandler.Pages(t)
	const live, params = 40, 80
	native := abi.Word{Kind: abi.WordUnsigned, Bits: ir.NativeWidth}
	word := abi.Word{Kind: abi.WordUnsigned, Bits: 64}
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	address, a := pb.Param(entry, native), pb.Param(entry, word)
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	constant := func(b ir.Block, x uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: x}) }
	mix := func(b ir.Block, hash, x int) int {
		return add(b, ir.Instruction{Op: ir.OpAdd, A: add(b, ir.Instruction{Op: ir.OpMul, A: hash, B: constant(b, 3), Bits: 64}), B: x, Bits: 64})
	}
	var values [live]int
	for k := range values {
		values[k] = add(entry, ir.Instruction{Op: ir.OpAdd, A: add(entry, ir.Instruction{Op: ir.OpMul, A: a, B: constant(entry, uint64(k+2)), Bits: 64}), B: constant(entry, uint64(k)), Bits: 64})
	}
	types := make([]ir.Type, params)
	constants := make([]int, params)
	for k := range types {
		types[k] = ir.Scalar(64)
		constants[k] = constant(entry, uint64(0x100+k))
	}
	next, last, handler := pb.NewBlock(), pb.NewBlock(), pb.NewBlock(types...)
	// Stores, whose missing destination leaves no register free.
	add(entry, ir.Instruction{Op: ir.OpStore64, A: address, B: values[1], Bits: 64})
	pb.Access(entry, next, nil, handler, constants)
	second := add(next, ir.Instruction{Op: ir.OpAdd, A: address, B: add(next, ir.Instruction{Op: ir.OpConst, Bits: ir.NativeWidth, Imm: 8}), Bits: ir.NativeWidth})
	add(next, ir.Instruction{Op: ir.OpStore64, A: second, B: values[2], Bits: 64})
	args := make([]int, params)
	for k := range args {
		args[k] = values[k%live]
	}
	pb.Access(next, last, nil, handler, args)
	sum := add(last, ir.Instruction{Op: ir.OpLoad64, A: address, Bits: 64})
	for _, x := range values {
		sum = add(last, ir.Instruction{Op: ir.OpAdd, A: sum, B: x, Bits: 64})
	}
	pb.Return(last, sum)
	fault := add(handler, ir.Instruction{Op: ir.OpFaultAddress, Bits: ir.NativeWidth})
	hash := add(handler, ir.Instruction{Op: ir.OpCastUnsigned, A: fault, Bits: 64})
	for k := range params {
		hash = mix(handler, hash, pb.BlockParam(handler, k))
	}
	for _, x := range values {
		hash = mix(handler, hash, x)
	}
	pb.Return(handler, hash)
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	value := func(x uint64, k int) uint64 { return x*uint64(k+2) + uint64(k) }
	want := func(x uint64, faultAt uintptr, first bool) uint64 {
		hash := uint64(faultAt)
		for k := range params {
			if first {
				hash = hash*3 + uint64(0x100+k)
			} else {
				hash = hash*3 + value(x, k%live)
			}
		}
		for k := range live {
			hash = hash*3 + value(x, k)
		}
		return hash
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, f := range []compile.Func{{ABI: abi.C}, {ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}} {
			name := fmt.Sprintf("%v/%v", tier, f.Context)
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if l, _ := u.Listing(); os.Getenv("NYANJIT_FAULT_LISTING") != "" {
				t.Logf("%s\n%s", name, l)
			}
			table, err := u.FaultTable()
			if err != nil || len(table.Entries) != 2 {
				t.Fatalf("%s: table %+v, %v", name, table, err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			entryAddress, err := code.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			remove := h.Add(t, table, entryAddress)
			x := uint64(5)
			good := x*3 + 1 // values[1], stored at page+16
			for k := range live {
				good += value(x, k)
			}
			for _, c := range []struct {
				at     uintptr
				expect uint64
			}{{page + 16, good}, {guard, want(x, guard, true)}, {guard - 8, want(x, guard, false)}} {
				before := h.Resumes()
				if got, err := callFaultWords(code, c.at, x); err != nil || got != c.expect {
					t.Errorf("%s at %#x: got %#x, %v; want %#x", name, c.at, got, err, c.expect)
				}
				if h.Resumes() != before {
					h.Note(t, faulthandler.Guard, name)
				}
			}
			_ = mem
			remove()
			code.Close()
		}
	}
}

// callFaultWords calls code with a native address and a 64-bit word and
// returns its 64-bit result.
func callFaultWords(code *execution.Code, address uintptr, x uint64) (uint64, error) {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		lo, hi, err := code.CallPair(execution.Words(address, x)...)
		return uint64(lo) | uint64(hi)<<32, err
	}
	got, err := code.Call(execution.Words(address, x)...)
	return uint64(got), err
}
