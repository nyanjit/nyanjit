package compile_test

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// intConstValue is the k'th constant of intConstBuild: each takes two to
// four MOVZ or MOVK instructions on arm64, and some repeat.
func intConstValue(k, consts int) uint64 {
	values := [...]uint64{
		0xcf1bbcdcb7a56463, // four
		0x000000cf1bbcdcbb, // three
		0x9e3779b1,         // two
		0x0000ff51afd7ed55, // three
		0xc4ceb9fe1a85ec53, // four
		0x27d4eb2f165667c5, // four
	}
	k %= consts/2 + 1
	return values[k%len(values)] + uint64(k/len(values))<<20
}

// Where intConstBuild calls its callee.
const (
	callEvery = iota // in every round of the loop
	callRare         // in one round of eight, on a branch off the loop's path
	callAfter        // after the loop
)

// intConstBuild builds a loop whose body mixes a 64-bit accumulator with
// consts general constants and a 32-bit accumulator with one 32-bit
// constant. With callee, the code calls it with the accumulator and a
// constant where place says, and with literals the constants are Literals
// rather than Consts. The code after the loop reads one of the loop's
// constants again.
func intConstBuild(consts int, callee uintptr, place int, literals bool) func(*n.Builder) {
	return func(b *n.Builder) {
		c := func(k int) n.Value {
			if literals {
				return b.Literal(intConstValue(k, consts))
			}
			return b.Const(intConstValue(k, consts))
		}
		count, seed := b.Param(), b.Param()
		i, acc, acc32 := b.Var(b.Const(0)), b.Var(seed), b.Var(b.CastUnsigned(seed, 32))
		call := func() {
			b.Set(acc, b.Add(b.Get(acc), b.CallC(b.ConstNative(uint64(callee)), b.Get(acc), c(0))))
		}
		loop, done := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		x := b.Get(acc)
		for k := range consts {
			switch k % 3 {
			case 0:
				x = b.Mul(x, c(k))
			case 1:
				x = b.Xor(x, c(k))
			default:
				x = b.Add(x, c(k))
			}
			x = b.Xor(x, b.ShiftRight(x, 29))
		}
		b.Set(acc, x)
		switch {
		case callee != 0 && place == callEvery:
			call()
		case callee != 0 && place == callRare:
			skip := b.NewLabel()
			b.Branch(b.Compare(b.And(x, b.Const(7)), ir.BranchNotEqual, b.Const(0)), skip)
			call()
			b.Bind(skip)
		}
		b.Set(acc32, b.Mul(b.Get(acc32), b.ConstBits(32, 0x85ebca6b)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		if callee != 0 && place == callAfter {
			call()
		}
		b.Return(b.Xor(b.Xor(b.Get(acc), c(consts-1)), b.CastUnsigned(b.Get(acc32), 64)))
	}
}

// intConstModel computes intConstBuild's result, with call as its callee.
func intConstModel(consts int, call func(x, y uint64) uint64, place int, count, seed uint64) uint64 {
	acc, acc32 := seed, uint32(seed)
	for range count {
		x := acc
		for k := range consts {
			switch c := intConstValue(k, consts); k % 3 {
			case 0:
				x *= c
			case 1:
				x ^= c
			default:
				x += c
			}
			x ^= x >> 29
		}
		acc = x
		if call != nil && (place == callEvery || place == callRare && x&7 == 0) {
			acc += call(acc, intConstValue(0, consts))
		}
		acc32 *= 0x85ebca6b
	}
	if call != nil && place == callAfter {
		acc += call(acc, intConstValue(0, consts))
	}
	return acc ^ intConstValue(consts-1, consts) ^ uint64(acc32)
}

// entryIntLoopBuild builds a loop headed by the entry block, without Vars:
// a counter in memory at a constant address, hashed by a constant.
func entryIntLoopBuild(b *n.Builder) {
	l := b.NewLabel()
	b.Bind(l)
	address := b.ConstNative(0x10000)
	x := b.Mul(b.Add(b.Load64(address), b.Const(1)), b.Const(0xcf1bbcdcb7a56463))
	b.Store64(address, x)
	b.Branch(b.Compare(x, ir.BranchAbove, b.Const(1<<40)), l)
	b.Return(b.Const(0))
}

var arm64Movk = regexp.MustCompile(`^([0-9a-f]+)\s+movk `)

// movksInLoops counts the MOVK instructions that lie within a loop: between
// a backward branch's target and the branch.
func movksInLoops(listing string) int {
	var at, from, to []int
	for _, line := range strings.Split(listing, "\n") {
		if m := arm64Movk.FindStringSubmatch(line); m != nil {
			x, _ := strconv.ParseInt(m[1], 16, 64)
			at = append(at, int(x))
		}
		if m := arm64Branch.FindStringSubmatch(line); m != nil {
			x, _ := strconv.ParseInt(m[1], 16, 64)
			target, _ := strconv.ParseInt(m[2], 16, 64)
			if target <= x {
				from, to = append(from, int(target)), append(to, int(x))
			}
		}
	}
	count := 0
	for _, x := range at {
		for k := range from {
			if x >= from[k] && x <= to[k] {
				count++
				break
			}
		}
	}
	return count
}

// TestBaselinePinnedIntConstListing checks that on arm64 both tiers build
// a loop's wide general constants once, before it: with Vars, with Literals,
// with a call off the loop's path, and in a loop headed by the entry block.
// Hardened code builds them at each use, and so does a loop that calls in
// every round, whose constants weigh less than the call (callCost).
func TestBaselinePinnedIntConstListing(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		if tier == compile.TierOptimized && os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
			continue // the SSA pipeline builds the constants at their uses
		}
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name          string
			build         func(*n.Builder)
			harden, built bool
		}{
			{"vars", intConstBuild(4, 0, callEvery, false), false, false},
			{"literals", intConstBuild(4, 0, callEvery, true), false, false},
			{"call-rare", intConstBuild(4, 0x1000, callRare, false), false, false},
			{"call-every", intConstBuild(4, 0x1000, callEvery, false), false, true},
			{"entry", entryIntLoopBuild, false, false},
			{"hardened", intConstBuild(4, 0, callEvery, false), true, true},
		} {
			b := n.NewBuilder()
			c.build(b)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			f := compile.Func{ABI: abi.C, Harden: c.harden, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			if strings.HasPrefix(c.name, "call") {
				f.Context = compile.ContextForeign
			}
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatal(err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if got := movksInLoops(listing); (got != 0) != c.built {
				t.Errorf("tier %d %s: %d MOVK inside the loop:\n%s", tier, c.name, got, listing)
			}
		}
	}
}

// intConstVarsBuild builds two loops in turn, each updating its own vars
// Var accumulators with general constants, so that the Vars outnumber the
// registers and parts of the two loops share them. With callee, each loop
// calls it with an accumulator and a constant.
func intConstVarsBuild(vars int, callee uintptr) func(*n.Builder) {
	return func(b *n.Builder) {
		count, seed := b.Param(), b.Param()
		result := seed
		var is [2]n.Var
		var vss [2][]n.Var
		for half := range 2 {
			is[half] = b.Var(b.Const(0))
			for range vars {
				vss[half] = append(vss[half], b.Var(b.Const(0)))
			}
		}
		for half := range 2 {
			i, vs := is[half], vss[half]
			for k := range vs {
				b.Set(vs[k], b.Add(result, b.Const(uint64(k+half))))
			}
			loop, done := b.NewLabel(), b.NewLabel()
			b.Bind(loop)
			b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
			for k := range vs {
				x := b.Mul(b.Get(vs[k]), b.Const(intConstValue(k+half, 12)))
				b.Set(vs[k], b.Xor(x, b.ShiftRight(b.Get(vs[(k+1)%vars]), 7)))
			}
			if callee != 0 {
				r := b.CallC(b.ConstNative(uint64(callee)), b.Get(vs[1]), b.Const(intConstValue(half, 12)))
				b.Set(vs[0], b.Add(b.Get(vs[0]), r))
			}
			b.Set(i, b.Add(b.Get(i), b.Const(1)))
			b.Jump(loop)
			b.Bind(done)
			for k := range vs {
				result = b.Xor(b.Mul(result, b.Const(intConstValue(5, 12))), b.Get(vs[k]))
			}
		}
		b.Return(result)
	}
}

// intConstVarsModel computes intConstVarsBuild's result, with call as its
// callee.
func intConstVarsModel(vars int, call func(x, y uint64) uint64, count, seed uint64) uint64 {
	result := seed
	for half := range 2 {
		vs := make([]uint64, vars)
		for k := range vs {
			vs[k] = result + uint64(k+half)
		}
		for range count {
			for k := range vs {
				vs[k] = vs[k]*intConstValue(k+half, 12) ^ vs[(k+1)%vars]>>7
			}
			if call != nil {
				vs[0] += call(vs[1], intConstValue(half, 12))
			}
		}
		for k := range vs {
			result = result*intConstValue(5, 12) ^ vs[k]
		}
	}
	return result
}

// TestBaselineFoldedIntConstListing checks that on arm64 a loop's wide
// constant that its operations encode as an immediate, here a logical
// mask, takes no register: the listing builds it nowhere.
func TestBaselineFoldedIntConstListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	count, seed := b.Param(), b.Param()
	i, acc := b.Var(b.Const(0)), b.Var(seed)
	loop, done := b.NewLabel(), b.NewLabel()
	b.Bind(loop)
	b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
	x := b.And(b.Add(b.Get(acc), b.Get(i)), b.Const(0x00ff00ff00ff00ff))
	b.Set(acc, b.Xor(x, b.ShiftRight(x, 5)))
	b.Set(i, b.Add(b.Get(i), b.Const(1)))
	b.Jump(loop)
	b.Bind(done)
	b.Return(b.Get(acc))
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
	if strings.Contains(listing, "movk") {
		t.Errorf("the mask is built:\n%s", listing)
	}
}
