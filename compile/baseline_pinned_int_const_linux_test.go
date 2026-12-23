//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"runtime"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// clobberWordsBuild builds a C callee of two words that keeps many products
// live at once, so that its code writes most general registers, the
// callee-saved ones after saving them.
func clobberWordsBuild(b *n.Builder) {
	x, y := b.Param(), b.Param()
	var vs []n.Value
	for k := range 24 {
		vs = append(vs, b.Mul(b.Xor(x, b.Const(uint64(k)*0x9fb21c651e98df25)), y))
	}
	s := vs[len(vs)-1]
	for k := len(vs) - 2; k >= 0; k-- {
		s = b.Add(s, vs[k])
	}
	b.Return(s)
}

// clobberWordsModel computes clobberWordsBuild's result.
func clobberWordsModel(x, y uint64) uint64 {
	var s uint64
	for k := range 24 {
		s += (x ^ uint64(k)*0x9fb21c651e98df25) * y
	}
	return s
}

// intConstFunc describes the tests' C functions, hardened or not. They run
// on the thread stack: the frames exceed what 386 allows code on a goroutine
// stack.
func intConstFunc(harden bool) compile.Func {
	return compile.Func{ABI: abi.C, Harden: harden, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
}

// intConstCall calls code with two words and returns its 64-bit result.
func intConstCall(t *testing.T, code *execution.Code, x, y uint64) uint64 {
	t.Helper()
	lo, hi, err := code.CallPair(execution.Words(x, y)...)
	if err != nil {
		t.Fatal(err)
	}
	if strconv.IntSize == 32 {
		return uint64(lo) | uint64(hi)<<32
	}
	return uint64(lo)
}

// TestBaselinePinnedIntConsts runs loops reading pinned general constants
// at both tiers, hardened too, and compares the results with a model:
// more constants than registers, Literals, and a call to a callee that
// writes most general registers, with a pinned constant as its argument,
// in every round, on a branch off the loop's path or after the loop.
func TestBaselinePinnedIntConsts(t *testing.T) {
	requireForeign(t)
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, intConstFunc(false), clobberWordsBuild))
	for _, c := range []struct {
		name     string
		consts   int
		literals bool
		call     bool
		place    int
	}{
		{"few", 4, false, false, callEvery},
		{"literals", 6, true, false, callEvery},
		{"many", 40, false, false, callEvery},
		{"call", 5, false, true, callEvery},
		{"call-many", 30, false, true, callEvery},
		{"call-rare", 5, false, true, callRare},
		{"call-rare-many", 30, false, true, callRare},
		{"call-after", 5, false, true, callAfter},
	} {
		var target uintptr
		var model func(x, y uint64) uint64
		if c.call {
			target, model = callee, clobberWordsModel
		}
		build := intConstBuild(c.consts, target, c.place, c.literals)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, harden := range []bool{false, true} {
				if harden && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") {
					continue // no hardened control flow
				}
				code := bfCode(t, tier, intConstFunc(harden), build)
				for _, count := range []uint64{0, 1, 7, 100} {
					seed := 0x0123456789abcdef + count
					got := intConstCall(t, code, count, seed)
					if want := intConstModel(c.consts, model, c.place, count, seed); got != want {
						t.Errorf("%s tier %d harden %v count %d: got %#x, want %#x", c.name, tier, harden, count, got, want)
					}
				}
			}
		}
	}
}

// TestBaselinePinnedIntConstVars runs intConstVarsBuild, whose Vars
// outnumber the registers, with and without a call in its loops, and
// compares the results with a model.
func TestBaselinePinnedIntConstVars(t *testing.T) {
	requireForeign(t)
	callee := bfEntry(t, bfCode(t, compile.TierBaseline, intConstFunc(false), clobberWordsBuild))
	for _, vars := range []int{6, 12, 20} {
		for _, call := range []bool{false, true} {
			var target uintptr
			var model func(x, y uint64) uint64
			if call {
				target, model = callee, clobberWordsModel
			}
			f := intConstFunc(false)
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				code := bfCode(t, tier, f, intConstVarsBuild(vars, target))
				for _, count := range []uint64{0, 1, 9} {
					seed := 0xfedcba9876543210 + count
					got := intConstCall(t, code, count, seed)
					if want := intConstVarsModel(vars, model, count, seed); got != want {
						t.Errorf("vars %d call %v tier %d count %d: got %#x, want %#x", vars, call, tier, count, got, want)
					}
				}
			}
		}
	}
}
