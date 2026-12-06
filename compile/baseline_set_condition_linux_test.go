package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

// TestBaselineSetConditionRun runs every set-condition shape at both tiers
// against its Go model, with x on both sides of each constant and of each
// sign boundary.
func TestBaselineSetConditionRun(t *testing.T) {
	for _, s := range setConditionShapes() {
		p, err := setConditionBuild(s)
		if err != nil {
			t.Fatal(err)
		}
		xs := []uint64{0, 1, 1 << 31, 1<<31 - 1, 1<<32 - 1, 1 << 32, 1 << 63, 1<<64 - 1, s.c, s.c - 1, s.c + 1}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range xs {
				if s.bits == 32 {
					x = uint64(uint32(x))
				}
				var args []uintptr
				if s.bits == 32 {
					args = execution.Words(uint32(x))
				} else {
					args = execution.Words(x)
				}
				lo, hi, err := code.CallPair(args...)
				if got, want := execution.Wide(lo, hi), setConditionModel(s, x); err != nil || got != want {
					t.Errorf("%+v tier %v f(%#x) = %#x, %v; want %#x", s, tier, x, got, err, want)
				}
			}
			code.Close()
		}
	}
}

// TestBaselineSetConditionMany runs setConditionManyBuild at both tiers.
func TestBaselineSetConditionMany(t *testing.T) {
	for _, bits := range []uint8{32, 64} {
		for _, cond := range wordCompareConditions {
			p, err := setConditionManyBuild(bits, cond)
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				for _, x := range []uint64{0, 1, 2, 91, 4096, 1 << 31, 1<<32 - 1, 1 << 40, 1<<64 - 1} {
					var want uint64
					for _, c := range setConditionConstants {
						if bits == 32 {
							c = uint64(uint32(c))
						}
						want += setConditionModel(setConditionShape{bits, cond, c}, x)
					}
					args := execution.Words(x)
					if bits == 32 {
						x = uint64(uint32(x))
						want = 0
						for _, c := range setConditionConstants {
							want += setConditionModel(setConditionShape{bits, cond, uint64(uint32(c))}, x)
						}
						args = execution.Words(uint32(x))
					}
					lo, hi, err := code.CallPair(args...)
					if got := execution.Wide(lo, hi); err != nil || got != want {
						t.Errorf("bits %d cond %v tier %v f(%#x) = %d, %v; want %d", bits, cond, tier, x, got, err, want)
					}
				}
				code.Close()
			}
		}
	}
}
