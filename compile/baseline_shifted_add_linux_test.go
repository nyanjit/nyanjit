//go:build linux && (arm64 || amd64 || loong64 || ppc64le || riscv64)

package compile_test

import (
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselineShiftedAddRun runs shiftedAddBuild and shiftedAddRaw at both
// tiers on inputs whose shifted sums carry out of 32 bits.
func TestBaselineShiftedAddRun(t *testing.T) {
	requireForeign(t)
	b := n.NewBuilder()
	shiftedAddBuild(b)
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
	inputs := [][2]uint64{{0, 0}, {1, 2}, {0xffffffff, 0xffffffff}, {0x80000001, 0x7fffffff}, {0x123456789abcdef0, 0xfedcba9876543210}, {0x3fffffff, 0xc0000001}}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := n.Compile(shiftedAddRaw(t), compile.TargetSpec{Tier: tier}, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range inputs {
			var out [7]uint64
			onHeap(&out)
			if _, err := code.Call(execution.Words(uintptr(unsafe.Pointer(&out[0])), uintptr(in[0]), uintptr(in[1]))...); err != nil {
				t.Fatal(err)
			}
			if want := shiftedAddWant(in[0], in[1]); out != want {
				t.Errorf("%v %#x: got %#x, want %#x", tier, in, out, want)
			}
			got, err := raw.Call(uintptr(in[0]), uintptr(in[1]))
			if err != nil {
				t.Fatal(err)
			}
			if want := uint64(uint32(in[0]) + 4*uint32(in[1])); uint64(got) != want {
				t.Errorf("%v %#x: OpAddScaled got %#x, want %#x", tier, in, got, want)
			}
		}
		code.Close()
		raw.Close()
	}
}
