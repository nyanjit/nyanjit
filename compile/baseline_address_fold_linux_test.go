//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// bigEndianFoldProgram loads and stores big-endian values at single-use
// base+constant and base+index addresses, which must not fold.
func bigEndianFoldProgram() *ir.Program {
	be := ir.ByteOrderBigEndian
	return &ir.Program{Arity: 2, Result: 13, Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpConst, Bits: 64, Imm: 16}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 2},
		{Op: ir.OpLoad64, Bits: 64, A: 3, ByteOrder: be},
		{Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
		{Op: ir.OpLoad32, Bits: 32, A: 5, ByteOrder: be},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 6},
		{Op: ir.OpXor, Bits: 64, A: 4, B: 7},
		{Op: ir.OpConst, Bits: 64, Imm: 5}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 9},
		{Op: ir.OpLoad16, Bits: 16, A: 10, ByteOrder: be},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 11},
		{Op: ir.OpXor, Bits: 64, A: 8, B: 12},
		{Op: ir.OpConst, Bits: 64, Imm: 200}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 14},
		{Op: ir.OpStore64, Bits: 64, A: 15, B: 13, ByteOrder: be},
		{Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
		{Op: ir.OpStore32, Bits: 32, A: 17, B: 13, ByteOrder: be},
		{Op: ir.OpConst, Bits: 64, Imm: 300}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 19},
		{Op: ir.OpStore16, Bits: 16, A: 20, B: 13, ByteOrder: be},
	}}
}

// TestBaselineAddressFolds runs the folded accesses at both tiers on equal
// memory and compares the results and the memory written.
func TestBaselineAddressFolds(t *testing.T) {
	for _, program := range []ir.Input{addressFoldProgram(t), bigEndianFoldProgram(), scaledFoldProgram()} {
		testAddressFolds(t, program)
	}
}

func testAddressFolds(t *testing.T, program ir.Input) {
	f := compile.Func{ABI: abi.C}
	run := func(tier compile.Tier, index uint64) (uint64, []uint64) {
		code, err := nyanjit.Compile(program, compile.TargetSpec{Tier: tier}, f)
		if err != nil {
			t.Fatal(err)
		}
		defer code.Close()
		mem := make([]uint64, 50000/8)
		for k := range mem {
			mem[k] = uint64(k)*0x9e3779b97f4a7c15 + 7
		}
		got, err := code.Call(execution.Words(uint64(uintptr(unsafe.Pointer(&mem[0]))), index)...)
		runtime.KeepAlive(mem)
		if err != nil {
			t.Fatal(err)
		}
		return uint64(got), mem
	}
	for _, index := range []uint64{0, 3, 13, 100} {
		want, wantMem := run(compile.TierOptimized, index)
		got, gotMem := run(compile.TierBaseline, index)
		if got != want || !slices.Equal(gotMem, wantMem) {
			t.Errorf("index %d: baseline %#x, optimized %#x, memory equal %v", index, got, want, slices.Equal(gotMem, wantMem))
		}
	}
}
