package compile_test

import (
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineShiftedLogicalRun runs every shifted-logical shape at both
// tiers against its Go model.
func TestBaselineShiftedLogicalRun(t *testing.T) {
	values := []uint64{0, 1, 0x5a, 0xff, 0x8000_0001, 0xdead_beef, 1<<63 | 0x1234_5678_9abc, ^uint64(0)}
	for _, s := range shiftedLogicalShapes() {
		p, err := shiftedLogicalBuild(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range values {
				for _, y := range values {
					var args []uintptr
					if s.bits == 32 {
						args = execution.Words(uint32(x), uint32(y))
					} else {
						args = execution.Words(x, y)
					}
					lo, hi, err := code.CallPair(args...)
					if got, want := execution.Wide(lo, hi), shiftedLogicalModel(s, x, y); err != nil || got != want {
						t.Errorf("%+v tier %v f(%#x, %#x) = %#x, %v; want %#x", s, tier, x, y, got, err, want)
					}
				}
			}
			code.Close()
		}
	}
	p, err := byteGatherBuild()
	if err != nil {
		t.Fatal(err)
	}
	buf := onHeap(&[2]byte{0xab, 0xcd})
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		lo, hi, err := code.CallPair(execution.Words(uint64(uintptr(unsafe.Pointer(buf))))...)
		if got := execution.Wide(lo, hi); err != nil || got != 0xabcd {
			t.Errorf("byte gather tier %v = %#x, %v; want 0xabcd", tier, got, err)
		}
		code.Close()
	}
}
