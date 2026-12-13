package compile

import (
	"runtime"
	"testing"
	"weak"

	"github.com/nyanjit/nyanjit/backend/abi"
)

func TestUncachedEngineTargetLifetime(t *testing.T) {
	// Resolve directly to bypass both caches used by NewTarget.
	ref := func() weak.Pointer[resolvedTarget] {
		target, err := resolveTarget(TargetSpec{Architecture: "arm64", Tier: TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		e, err := newBaselineEngine(target, Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		e.recycle()
		return weak.Make(target)
	}()
	// Allow sync.Pool victim caches to age out.
	for range 6 {
		runtime.GC()
	}
	if ref.Value() != nil {
		t.Fatal("engine pool retains uncached target")
	}
}
