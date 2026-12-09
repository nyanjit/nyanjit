package compile_test

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// pinnedConstBuild builds a loop whose body reads consts FP constants,
// fpArgs FP parameters and, when callee is not zero, the result of a C call
// to callee with a word argument. Some constants repeat, a binary32 accumulator reads binary32
// constants, a binary64 constant shares a binary32 constant's bits, and the
// code after the loop reads one of the loop's constants again.
func pinnedConstBuild(consts, fpArgs int, callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		count := b.Param()
		args := make([]n.Value, fpArgs)
		for k := range args {
			args[k] = b.ParamBits(64)
		}
		i, acc, acc32 := b.Var(b.Const(0)), b.Var(b.Float64(0.5)), b.Var(b.Float32(0.25))
		loop, done := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		x := b.Get(acc)
		for k := range consts {
			c := b.Float64(float64(k%(consts/2+1)) + 0.125)
			if k%2 == 0 {
				x = b.FAdd(x, c)
			} else {
				x = b.FSub(x, c)
			}
			if fpArgs != 0 {
				x = b.FAdd(x, args[k%fpArgs])
			}
		}
		x = b.FAdd(x, b.Float64(math.Float64frombits(uint64(math.Float32bits(1.5)))))
		if callee != 0 {
			r := b.CallC(b.ConstNative(uint64(callee)), b.Sub(b.Const(0), b.Get(i)))
			x = b.FAdd(x, b.FMul(b.FFromSigned(r, 64), b.Float64(0.125)))
		}
		y := b.FSub(b.FAdd(b.Get(acc32), b.Float32(1.5)), b.Float32(0.75))
		b.Set(acc, x)
		b.Set(acc32, y)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		last := b.FAdd(b.Get(acc), b.Float64(1.125))
		b.Return(b.Xor(last, b.CastUnsigned(b.Get(acc32), 64)))
	}
}

// entryLoopBuild builds a loop headed by the entry block: a counter in
// memory at a constant address, stepped by FP constants.
func entryLoopBuild(b *n.Builder) {
	l := b.NewLabel()
	b.Bind(l)
	address := b.ConstNative(0x10000)
	x := b.FMul(b.FAdd(b.Load64(address), b.Float64(1.5)), b.Float64(0.75))
	b.Store64(address, x)
	b.Branch(b.FComparePredicate(x, ir.FloatLess, b.Float64(100)), l)
	b.Return(b.Const(0))
}

var arm64Literal = regexp.MustCompile(`^([0-9a-f]+)\s+ldr [DS]\d+, 0x[0-9a-f]+ # literal$`)
var arm64Branch = regexp.MustCompile(`^([0-9a-f]+)\s+b(?:\.\w+)? 0x([0-9a-f]+)$`)

// literalsInLoops counts the literal loads that lie within a loop: between
// a backward branch's target and the branch.
func literalsInLoops(listing string) int {
	var loads, from, to []int
	for _, line := range strings.Split(listing, "\n") {
		if m := arm64Literal.FindStringSubmatch(line); m != nil {
			at, _ := strconv.ParseInt(m[1], 16, 64)
			loads = append(loads, int(at))
		}
		if m := arm64Branch.FindStringSubmatch(line); m != nil {
			at, _ := strconv.ParseInt(m[1], 16, 64)
			target, _ := strconv.ParseInt(m[2], 16, 64)
			if target <= at {
				from, to = append(from, int(target)), append(to, int(at))
			}
		}
	}
	n := 0
	for _, at := range loads {
		for k := range from {
			if at >= from[k] && at <= to[k] {
				n++
				break
			}
		}
	}
	return n
}

// TestBaselinePinnedConstListing checks that on arm64 the baseline loads
// the FP constants of a loop once, before it: with Vars, in a function
// without Vars, and in a loop headed by the entry block.
func TestBaselinePinnedConstListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	for name, build := range map[string]func(*n.Builder){
		"vars":  pinnedConstBuild(10, 0, 0),
		"entry": entryLoopBuild,
	} {
		b := n.NewBuilder()
		build(b)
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
		if got := literalsInLoops(listing); got != 0 {
			t.Errorf("%s: %d literal loads inside the loop:\n%s", name, got, listing)
		}
	}
}
