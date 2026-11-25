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
)

// TestBaselineAddressFolds runs the folded accesses at both tiers on equal
// memory and compares the results and the memory written.
func TestBaselineAddressFolds(t *testing.T) {
	program := addressFoldProgram(t)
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
