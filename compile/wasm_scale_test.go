package compile_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmDispatcher builds nyanheft's dispatcher shape (design section 4):
// run(pc, a, b) searches pcs[lo:hi] by halves and calls b_<pc>(a, b), or
// returns 0 for a pc it does not know. With sub, the arms call
// sub-dispatchers of span pcs each instead, named sub_<k>.
func wasmDispatcher(pcs []uint64, sub int) *n.Builder {
	b := n.NewBuilder()
	pc, x, y := b.ParamBits(64), b.ParamBits(64), b.ParamBits(64)
	var search func(lo, hi int)
	search = func(lo, hi int) {
		if hi-lo == 1 {
			miss := b.NewLabel()
			if sub == 0 {
				b.Branch(b.Compare(pc, ir.BranchNotEqual, b.ConstBits(64, pcs[lo])), miss)
				b.Return(b.CallC(b.Symbol(fmt.Sprintf("b_%d", pcs[lo])), x, y))
			} else {
				b.Return(b.CallC(b.Symbol(fmt.Sprintf("sub_%d", lo)), pc, x, y))
			}
			b.Bind(miss)
			b.Return(b.ConstBits(64, 0))
			return
		}
		mid := (lo + hi) / 2
		upper := b.NewLabel()
		at := pcs[mid]
		if sub != 0 {
			at = pcs[mid*sub]
		}
		b.Branch(b.Compare(pc, ir.BranchAboveEqual, b.ConstBits(64, at)), upper)
		search(lo, mid)
		b.Bind(upper)
		search(mid, hi)
	}
	arms := len(pcs)
	if sub != 0 {
		arms = (len(pcs) + sub - 1) / sub
	}
	search(0, arms)
	return b
}

// wasmScaleLower lowers a dispatcher over arms pcs for target, split into
// sub-dispatchers of split pcs when split is not 0, and returns the time
// lowering took and the code size.
func wasmScaleLower(t *testing.T, target compile.Target, f compile.Func, arms, split int) (time.Duration, int, error) {
	pcs := make([]uint64, arms)
	for i := range pcs {
		pcs[i] = 0x400000 + 4*uint64(i)*3
	}
	var programs []*ir.SealedProgram
	if split == 0 {
		p, err := wasmDispatcher(pcs, 0).Finish()
		if err != nil {
			return 0, 0, err
		}
		programs = append(programs, p)
	} else {
		for lo := 0; lo < arms; lo += split {
			p, err := wasmDispatcher(pcs[lo:min(lo+split, arms)], 0).Finish()
			if err != nil {
				return 0, 0, err
			}
			programs = append(programs, p)
		}
		p, err := wasmDispatcher(pcs, split).Finish()
		if err != nil {
			return 0, 0, err
		}
		programs = append(programs, p)
	}
	start := time.Now()
	size := 0
	for _, p := range programs {
		u, err := compile.Lower(target, p, f)
		if err != nil {
			return 0, 0, err
		}
		size += u.Report().CodeBytes()
	}
	return time.Since(start), size, nil
}

// TestWasmScale is the scale test of the design's section 4: a binary
// search over 10,000 pcs, ending in direct calls, compiled for Wasm and for
// eBPF, against 1,000 pcs: compile time must stay near linear. A search
// over 10,000 pcs takes about 20,000 predicate nodes, above
// ir.MaxPredicateNodes, so the search is split into sub-dispatchers of
// 1,000 pcs (as bpfgen splits its table) and a top level choosing among
// them, and on Wasm also of 5,000 pcs, to stress one large function.
func TestWasmScale(t *testing.T) {
	if testing.Short() {
		t.Skip("the scale test is long")
	}
	wasmTarget := wasmTarget(t, compile.TierOptimized)
	ebpf, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: compile.TierOptimized, CPU: abi.CPUProfile{Extensions: []string{"v4"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		target compile.Target
		f      compile.Func
		split  int
	}{
		{"wasm-split", wasmTarget, wasmFuncOptions(), 1000},
		{"wasm-split-5000", wasmTarget, wasmFuncOptions(), 5000},
		{"ebpf-split", ebpf, ebpfFuncOptions(), 1000},
	} {
		// The best of three runs each, against noise on a shared host.
		best := func(arms int) (time.Duration, int) {
			var d time.Duration
			size := 0
			for k := range 3 {
				took, s, err := wasmScaleLower(t, c.target, c.f, arms, c.split)
				if err != nil {
					var limit *compile.LimitError
					if errors.As(err, &limit) || errors.Is(err, compile.ErrBackendLimit) {
						t.Logf("%s, %d arms: %v", c.name, arms, err)
						return 0, 0
					}
					t.Fatalf("%s, %d arms: %v", c.name, arms, err)
				}
				if k == 0 || took < d {
					d = took
				}
				size = s
			}
			return d, size
		}
		small, smallSize := best(1000)
		large, largeSize := best(10000)
		if small == 0 || large == 0 {
			t.Errorf("%s: not lowered", c.name)
			continue
		}
		ratio := float64(large) / float64(small)
		t.Logf("%s: 1,000 arms %v (%d bytes), 10,000 arms %v (%d bytes): %.1fx the time for 10x the arms", c.name, small, smallSize, large, largeSize, ratio)
		if ratio > 25 {
			t.Errorf("%s: compile time grows %.1fx for 10x the arms", c.name, ratio)
		}
	}
}
