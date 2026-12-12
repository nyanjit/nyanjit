package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// liveLoads32 loads n 32-bit words, all live until a sum that reads them in
// reverse order.
func liveLoads32(n int) *ir.SealedProgram {
	r := newRawIR()
	entry := r.pb.Entry()
	base := r.pb.Param(entry, abi.Word{Bits: 32})
	values := make([]int, n)
	for i := range values {
		values[i] = r.load(entry, 32, r.op(entry, ir.OpAdd, 32, base, r.constant(entry, 32, uint64(4*i))))
	}
	sum := values[n-1]
	for i := n - 2; i >= 0; i-- {
		sum = r.op(entry, ir.OpAdd, 32, sum, values[i])
	}
	r.pb.Return(entry, sum)
	return r.seal()
}

// TierOptimized takes the SSA pipeline's unit for a goroutine-stack entry
// whose engine frame Bind would refuse (240 bytes on 386) when that unit's
// frame fits, and keeps the engine's otherwise.
func TestOptimizedGoroutineStackFrameFallsBack(t *testing.T) {
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}
	lower := func(tier compile.Tier, p *ir.SealedProgram, context compile.Context) (int, string) {
		t.Helper()
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "386", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: context, Stack: stack})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if tier == compile.TierOptimized {
			streamed, err := streamUnit(target, p, compile.Func{ABI: abi.C, Context: context, Stack: stack})
			if err != nil {
				t.Fatal(err)
			}
			if got, err := streamed.Listing(); err != nil || got != listing {
				t.Fatalf("Stream stack retry disagrees with Lower: %v", err)
			}
		}
		r := u.Report()
		return r.StackBytes() + r.CallStackBytes(), listing
	}
	p := liveLoads32(40)
	engine, _ := lower(compile.TierBaseline, p, compile.ContextNative)
	if engine <= 240 {
		t.Fatalf("fixture's engine frame is %d bytes, within the 240-byte limit", engine)
	}
	if got, _ := lower(compile.TierOptimized, p, compile.ContextNative); got > 240 {
		t.Errorf("TierOptimized native frame is %d bytes, over the 240-byte limit (engine %d)", got, engine)
	}
	if got, _ := lower(compile.TierOptimized, p, compile.ContextForeign); got != engine {
		t.Errorf("TierOptimized foreign frame is %d bytes, want the engine's %d", got, engine)
	}
	for _, n := range []int{8, 200} {
		p := liveLoads32(n)
		_, want := lower(compile.TierBaseline, p, compile.ContextNative)
		if _, got := lower(compile.TierOptimized, p, compile.ContextNative); got != want {
			t.Errorf("%d loads: TierOptimized left the engine:\n%s\nwant\n%s", n, got, want)
		}
	}
	compile.WithSSAPipeline(t)
	if ssa, _ := lower(compile.TierOptimized, liveLoads32(200), compile.ContextNative); ssa <= 240 {
		t.Errorf("200 loads: the SSA pipeline's frame is %d bytes, within the limit", ssa)
	}
}
