package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestARM64NarrowStoreRun runs narrowStoreProgram at both tiers against
// irinterp: every store writes the bytes of its narrowed value, and the
// result is the narrowed value of the store that read its operand.
func TestARM64NarrowStoreRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	p, err := ir.Seal(narrowStoreProgram())
	if err != nil {
		t.Fatal(err)
	}
	var codes []interface {
		Call(...uintptr) (uintptr, error)
		Close() error
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
		if err != nil {
			t.Fatal(err)
		}
		defer code.Close()
		codes = append(codes, code)
	}
	inputs := [][3]uint64{
		{0x12345678, 0x9abcdef0, 0xfedcba9876543210},
		{0x80, 0x1, 0x80000000ffff8000},
		{0xffff, 0x10000, 0x7fffffff80008080},
		{0, 0, 0},
		{0xffffffff, 0xffffffff, ^uint64(0)},
	}
	for x := uint64(0x9e3779b97f4a7c15); len(inputs) < 64; x = x*6364136223846793005 + 1442695040888963407 {
		inputs = append(inputs, [3]uint64{x >> 32, x & 0xffffffff, x ^ x<<17})
	}
	for _, in := range inputs {
		want, got := onHeap(new([32]byte)), onHeap(new([32]byte))
		for i := range want {
			want[i], got[i] = 0xa5, 0xa5
		}
		r, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(want))), in[0], in[1], in[2]}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for tier, code := range codes {
			for i := range got {
				got[i] = 0xa5
			}
			v, err := code.Call(uintptr(unsafe.Pointer(got)), uintptr(in[0]), uintptr(in[1]), uintptr(in[2]))
			if err != nil || !r.Matches(uint64(v), 0) || *got != *want {
				t.Errorf("tier %d, inputs %#x: got %#x %v\n%x, want %v\n%x", tier, in, v, err, got[:], r, want[:])
			}
		}
		runtime.KeepAlive(want)
		runtime.KeepAlive(got)
	}
}
