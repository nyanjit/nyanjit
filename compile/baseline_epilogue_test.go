package compile_test

import (
	"math"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// earlyReturnBuild builds a function that returns x+1 early when x is
// zero, and otherwise calls callee with x and returns the result plus the
// live values that crossed the call, live values in all: so many
// callee-saved registers.
func earlyReturnBuild(callee uintptr, live int) func(*n.Builder) {
	return earlyReturnFloatsBuild(callee, live, 0)
}

// earlyReturnFloatsBuild is earlyReturnBuild with floats more values that
// cross the call as binary64 sums: FP callee-saved registers.
func earlyReturnFloatsBuild(callee uintptr, live, floats int) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		rest := b.NewLabel()
		b.Branch(b.IsZero(x), rest)
		vs := make([]n.Value, live)
		for k := range vs {
			vs[k] = b.Xor(x, b.Const(uint64(k)*0x9e37+1))
		}
		fs := make([]n.Value, floats)
		for k := range fs {
			fs[k] = b.FAdd(vs[k%live], b.Const(math.Float64bits(float64(k)+0.5)))
		}
		s := b.CallC(b.ConstNative(callee), x)
		for k, v := range vs {
			s = b.Add(b.ShiftLeft(s, uint8(k%5+1)), v)
		}
		for _, f := range fs {
			s = b.Xor(s, b.FMul(f, f))
		}
		b.Return(s)
		b.Bind(rest)
		b.Return(b.Add(x, b.Const(1)))
	}
}

// loopReturnBuild builds a loop over x iterations whose exit returns from
// the middle of the layout: the last block is the back edge.
func loopReturnBuild(callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		x := b.Param()
		i, acc := b.Var(x), b.Var(b.Const(7))
		top, body := b.NewLabel(), b.NewLabel()
		b.Bind(top)
		b.Branch(b.Compare(b.Get(i), ir.BranchNotEqual, b.Const(0)), body)
		b.Return(b.Get(acc))
		b.Bind(body)
		b.Set(acc, b.Add(b.ShiftLeft(b.Get(acc), 1), b.CallC(b.ConstNative(callee), b.Get(i))))
		b.Set(i, b.Sub(b.Get(i), b.Const(1)))
		b.Jump(top)
	}
}

// TestBaselineInlineEpilogueListing checks that on arm64 a return before
// the last block carries a small epilogue in place of a jump to the shared
// one, that a large epilogue stays shared, and that no shared epilogue
// follows a last block that does not return.
func TestBaselineInlineEpilogueListing(t *testing.T) {
	count := func(l, op string) int {
		k := 0
		for _, s := range strings.Split(l, "\n") {
			if f := strings.Fields(s); len(f) >= 2 && f[1] == op {
				k++
			}
		}
		return k
	}
	l := callJoinListing(t, earlyReturnBuild(0x1000, 1))
	if k := count(l, "ret"); k != 2 {
		t.Errorf("one value across the call: %d returns, want 2 (each with its epilogue):\n%s", k, l)
	}
	l = callJoinListing(t, earlyReturnBuild(0x1000, 8))
	if k := count(l, "ret"); k != 1 {
		t.Errorf("eight values across the call: %d returns, want 1 (a shared epilogue, its LDPs counted as two restores each):\n%s", k, l)
	}
	l = callJoinListing(t, earlyReturnFloatsBuild(0x1000, 8, 4))
	if k := count(l, "ret"); k != 1 {
		t.Errorf("eight values and four floats across the call: %d returns, want 1 (a shared epilogue):\n%s", k, l)
	}
	l = callJoinListing(t, loopReturnBuild(0x1000))
	lines := strings.Split(strings.TrimSpace(l), "\n")
	if k := count(l, "ret"); k != 1 || !strings.Contains(lines[len(lines)-1], " b ") {
		t.Errorf("a loop whose exit returns mid-layout: %d returns, want 1 and the back edge last:\n%s", k, l)
	}
}
