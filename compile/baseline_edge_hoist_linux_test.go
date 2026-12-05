package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineEdgeHoistRun runs edgeHoistBuild at both tiers on every path.
func TestBaselineEdgeHoistRun(t *testing.T) {
	values := []uint64{0, 1, 2, 6, 7, 8, 100, 1 << 63}
	for _, live := range []bool{false, true} {
		p, err := edgeHoistBuild(live)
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
					lo, hi, err := code.CallPair(execution.Words(x, y)...)
					if got, want := execution.Wide(lo, hi), edgeHoistModel(live, x, y); err != nil || got != want {
						t.Errorf("live %v tier %v f(%#x, %#x) = %#x, %v; want %#x", live, tier, x, y, got, err, want)
					}
				}
			}
			code.Close()
		}
	}
}

// TestBaselineEdgeHoistLoopRun checks that a back edge's moves into the
// header's parameters never run on the exit path, which still reads them.
func TestBaselineEdgeHoistLoopRun(t *testing.T) {
	for extra := 0; extra <= 72; extra++ {
		p, err := edgeHoistLoopBuild(extra)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range []uint64{0, 1, 2, 3, 9} {
				y := uint64(0x1234567 + x)
				lo, hi, err := code.CallPair(execution.Words(x, y)...)
				if got, want := execution.Wide(lo, hi), edgeHoistLoopModel(extra, x, y); err != nil || got != want {
					t.Errorf("extra %d tier %v f(%d, %#x) = %#x, %v; want %#x", extra, tier, x, y, got, err, want)
				}
			}
			code.Close()
		}
	}
}

// TestBaselineEdgeHoistFlagsRun runs edgeHoistFlagsBuild at both tiers.
func TestBaselineEdgeHoistFlagsRun(t *testing.T) {
	p, err := edgeHoistFlagsBuild()
	if err != nil {
		t.Fatal(err)
	}
	values := []uint64{0, 1, 6, 7, 8, 100, 1 << 63}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range values {
			for _, y := range values {
				lo, hi, err := code.CallPair(execution.Words(x, y)...)
				if got, want := execution.Wide(lo, hi), edgeHoistFlagsModel(x, y); err != nil || got != want {
					t.Errorf("tier %v f(%#x, %#x) = %#x, %v; want %#x", tier, x, y, got, err, want)
				}
			}
		}
		code.Close()
	}
}

// TestBaselineEdgeHoistDeferredFloat runs edgeHoistFloatBuild at both tiers.
func TestBaselineEdgeHoistDeferredFloat(t *testing.T) {
	p, err := edgeHoistFloatBuild()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range []int64{-3, 0, 1, 2, 9} {
			lo, hi, err := code.CallPair(execution.Words(uint64(x), uint64(5))...)
			if got, want := execution.Wide(lo, hi), edgeHoistFloatModel(x, 5); err != nil || got != want {
				t.Errorf("tier %v f(%d, 5) = %#x, %v; want %#x", tier, x, got, err, want)
			}
		}
		code.Close()
	}
}
