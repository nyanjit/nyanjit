package compile_test

import (
	"runtime"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// deferredCompareShapes are the predicates deferredCompareBuild branches on.
const deferredCompareShapes = 7

// deferredLive scales the FP values that shapes 5 and 6 keep live: elsewhere
// than on arm64, which defers compares, the optimized tier's frame for the
// full count exceeds the stack Code.Call provides.
func deferredLive(n int) int {
	if runtime.GOARCH != "arm64" {
		return 4
	}
	return n
}

// deferredCompareBuild builds a loop over count iterations whose body
// branches on FP compares of x+i and y combined by shape: 0 c1 or c2; 1 c1
// and not c2; 2 five leaves, more than maxDeferred; 3 a compare value
// tested for zero; 4 a compare value also added to the result; 5 four
// leaves (maxDeferred) on values defined before 16 FP values that live
// across the branch; 6 four leaves on eight values, more operands than
// pinFree registers. Each iteration folds whether the branch was taken into
// a word.
func deferredCompareBuild(shape int, cond ir.FloatCondition) func(*n.Builder) {
	return func(b *n.Builder) {
		count, xb, yb := b.Param(), b.Param(), b.Param()
		i, acc := b.Var(b.Const(0)), b.Var(b.Const(1))
		loop, skip, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		x := b.FAdd(xb, b.FFromSigned(b.Get(i), 64))
		c1 := b.FComparePredicate(x, cond, yb)
		c2 := b.FComparePredicate(yb, ir.FloatLess, b.Float64(0.5))
		var live []n.Value
		var p n.Predicate
		switch shape {
		case 0:
			p = c1.Or(c2)
		case 1:
			p = c1.And(c2.Not())
		case 2:
			c3 := b.FComparePredicate(x, ir.FloatGreater, b.Float64(3))
			c4 := b.FComparePredicate(yb, cond, b.Float64(-1))
			c5 := b.FComparePredicate(x, ir.FloatUnorderedLessEqual, yb)
			p = c1.Or(c2).And(c3.Or(c4)).Or(c5)
		case 3:
			p = b.IsZero(b.FCompare(x, cond, yb)).Or(c2)
		case 4:
			v := b.FCompare(x, cond, yb)
			b.Set(acc, b.Add(b.Get(acc), v))
			p = b.IsZero(v).Or(c2)
		case 5:
			var z [4]n.Value
			for k := range z {
				z[k] = b.FSub(b.FMul(yb, b.Float64(float64(k)-2.5)), x)
			}
			for k := range deferredLive(16) {
				live = append(live, b.FMul(x, b.Float64(float64(k)+1.25)))
			}
			half := b.Float64(0.5)
			p = b.FComparePredicate(z[0], ir.FloatLess, half).Or(b.FComparePredicate(z[1], ir.FloatGreaterEqual, half)).
				Or(b.FComparePredicate(z[2], cond, half)).Or(b.FComparePredicate(z[3], ir.FloatLess, half))
		case 6:
			var z [6]n.Value
			for k := range z {
				z[k] = b.FSub(b.FMul(yb, b.Float64(float64(k)-2.5)), x)
			}
			for k := range deferredLive(34) {
				live = append(live, b.FMul(x, b.Float64(float64(k)+1.5)))
			}
			p = c1.Or(b.FComparePredicate(z[0], ir.FloatGreaterEqual, z[1])).Or(b.FComparePredicate(z[2], cond, z[3])).Or(b.FComparePredicate(z[4], ir.FloatLess, z[5]))
		}
		b.Branch(p, skip)
		b.Set(acc, b.Xor(b.Get(acc), b.Const(0x5a5a)))
		b.Bind(skip)
		if live != nil {
			s := live[0]
			for _, v := range live[1:] {
				s = b.FAdd(s, v)
			}
			b.Set(acc, b.Xor(b.Get(acc), s))
		}
		a := b.Get(acc)
		b.Set(acc, b.Xor(b.Or(b.ShiftLeft(a, 1), b.ShiftRight(a, 63)), b.Get(i)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		b.Return(b.Get(acc))
	}
}

// TestBaselineDeferredCompareListing checks that on arm64 the baseline
// branches on the flags of each FP compare that only a branch leaf tests
// (no CSET), and keeps the CSET of a compare whose value is used too.
func TestBaselineDeferredCompareListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		shape int
		csets int
	}{{0, 0}, {1, 0}, {3, 0}, {4, 1}} {
		b := n.NewBuilder()
		deferredCompareBuild(c.shape, ir.FloatLess)(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(listing, " cset "); got != c.csets {
			t.Errorf("shape %d: %d CSETs, want %d:\n%s", c.shape, got, c.csets, listing)
		}
	}
}
