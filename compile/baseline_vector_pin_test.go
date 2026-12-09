package compile_test

import (
	"encoding/binary"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// vectorPinBuild builds wao's float loop, y = y*0.999 + x*0.5 over count
// vectors at base, with 0.999 a vector constant and 0.5 a splat of a
// constant. By shape, the loop also calls callee: "yield" every 64th
// iteration, as wao's loops yield; "hot" twice in every iteration, after
// the arithmetic; "first" once in every iteration, before it; "before" in
// every iteration of a loop that runs first and reads no vector; "fork"
// likewise, a bottom-tested loop, after which an odd count runs a second
// copy of the float loop instead, so that the branch between them reloads
// on both of its edges. "branch" calls first and then branches: only one
// side reads the constants, and reloads them at its start. "split"
// multiplies by 0.999 twice, in two blocks,
// each after a call, with one vector constant record: pinning would reload
// it twice per iteration where the loop loads it once, so it is not pinned.
func vectorPinBuild(callee uintptr, shape string) func(*n.Builder) {
	return func(b *n.Builder) {
		typ := ir.Vec(4, 32)
		base, count := b.ParamNative(), b.ParamNative()
		y, j := b.Var(b.VLoad(typ, base)), b.Var(b.ConstNative(0))
		// One counter per loop, set where declared: the branch before a
		// loop goes straight to its header.
		i, i2 := b.Var(b.ConstNative(0)), b.Var(b.ConstNative(0))
		k := make([]byte, 16)
		for l := 0; l < 16; l += 4 {
			binary.LittleEndian.PutUint32(k[l:], math.Float32bits(0.999))
		}
		floatLoop := func(i n.Var) {
			loop, done := b.NewLabel(), b.NewLabel()
			b.Bind(loop)
			b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
			if shape == "first" {
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
			}
			x := b.VLoad(typ, b.Add(base, b.ShiftLeft(b.Get(i), 4)))
			if shape == "branch" {
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
				odd, join := b.NewLabel(), b.NewLabel()
				b.Branch(b.IsZero(b.And(b.Get(i), b.ConstNative(1))), odd)
				b.Set(y, b.FAdd(b.FMul(b.Get(y), b.ConstVector(typ, k)), b.FMul(x, b.Splat(typ, b.Float32(0.5)))))
				b.Jump(join)
				b.Bind(odd)
				b.Set(y, b.FAdd(b.Get(y), x))
				b.Bind(join)
			} else if shape == "split" {
				c := b.ConstVector(typ, k)
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
				t := b.FAdd(b.FMul(b.Get(y), c), x)
				next := b.NewLabel()
				b.Jump(next)
				b.Bind(next)
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
				b.Set(y, b.FMul(t, c))
			} else {
				b.Set(y, b.FAdd(b.FMul(b.Get(y), b.ConstVector(typ, k)), b.FMul(x, b.Splat(typ, b.Float32(0.5)))))
			}
			b.Set(i, b.Add(b.Get(i), b.ConstNative(1)))
			switch shape {
			case "hot":
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
			case "yield":
				join := b.NewLabel()
				b.Branch(b.IsZero(b.And(b.Get(i), b.ConstNative(63))), join)
				b.Jump(loop)
				b.Bind(join)
				b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
			}
			b.Jump(loop)
			b.Bind(done)
		}
		switch shape {
		case "before":
			first, next := b.NewLabel(), b.NewLabel()
			b.Bind(first)
			b.Branch(b.Compare(b.Get(j), ir.BranchAboveEqual, count), next)
			b.CallC(b.ConstNative(uint64(callee)), b.Get(j))
			b.Set(j, b.Add(b.Get(j), b.ConstNative(1)))
			b.Jump(first)
			b.Bind(next)
		case "fork":
			first, other, end := b.NewLabel(), b.NewLabel(), b.NewLabel()
			b.Bind(first)
			b.CallC(b.ConstNative(uint64(callee)), b.Get(j))
			b.Set(j, b.Add(b.Get(j), b.ConstNative(1)))
			b.Branch(b.Compare(b.Get(j), ir.BranchBelow, count), first)
			b.Branch(b.IsZero(b.And(count, b.ConstNative(1))), other)
			floatLoop(i)
			b.Jump(end)
			b.Bind(other)
			floatLoop(i2)
			b.Bind(end)
			b.VStore(base, b.Get(y))
			b.Return(b.ConstNative(0))
			return
		}
		floatLoop(i)
		b.VStore(base, b.Get(y))
		b.Return(b.ConstNative(0))
	}
}

var (
	vectorLiteral = regexp.MustCompile(`^([0-9a-f]+)\s+(?:ldr Q\d+, 0x[0-9a-f]+|movdqu xmm\d+, \[rip \+ \d+\]) # literal`)
	backBranch    = regexp.MustCompile(`^([0-9a-f]+)\s+(?:b|jmp) 0x([0-9a-f]+)$`)
	callLine      = regexp.MustCompile(`^[0-9a-f]+\s+(?:blr|call) `)
	retLine       = regexp.MustCompile(`^([0-9a-f]+)\s+ret$`)
)

// TestBaselineVectorPinListing checks where arm64 and amd64 load the
// constants of wao's float loop: never inside a loop but right after a
// call. Without a call they load once, before the loop; with the call that
// yields, again after it; with calls in every iteration, after the last
// call before the arithmetic or the loop's next iteration (one load per
// constant and iteration, as the loop had before); after a loop that calls
// in every iteration, on the edge out of it into the next loop, not after
// its calls, on each edge of a branch into two loops; and not at all where
// reloads after two calls per iteration would outnumber the loads.
func TestBaselineVectorPinListing(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker lowers vectors as lanes")
	}
	for _, arch := range []string{"arm64", "amd64"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			shape             string
			afterCall, others int
		}{
			{"", 0, 2},
			{"yield", 2, 2},
			{"hot", 2, 2},
			{"first", 2, 2},
			{"before", 0, 4},
			{"fork", 0, 6},
			{"branch", 0, 2},
			{"split", 0, 0},
		} {
			b := n.NewBuilder()
			vectorPinBuild(0x10000, c.shape)(b)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}})
			if err != nil {
				t.Fatal(err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(listing, "\n")
			// Loops: backward branches, except from edge stubs after the
			// return, which jump back into the body.
			var loops [][2]int64
			var rets []int64
			for _, line := range lines {
				if m := retLine.FindStringSubmatch(line); m != nil {
					at, _ := strconv.ParseInt(m[1], 16, 64)
					rets = append(rets, at)
				}
				if m := backBranch.FindStringSubmatch(line); m != nil {
					at, _ := strconv.ParseInt(m[1], 16, 64)
					to, _ := strconv.ParseInt(m[2], 16, 64)
					if to < at && !slices.ContainsFunc(rets, func(r int64) bool { return to < r && r < at }) {
						loops = append(loops, [2]int64{to, at})
					}
				}
			}
			inLoop, afterCall, others := 0, 0, 0
			for k, line := range lines {
				m := vectorLiteral.FindStringSubmatch(line)
				if m == nil {
					continue
				}
				at, _ := strconv.ParseInt(m[1], 16, 64)
				switch {
				case k > 0 && (callLine.MatchString(lines[k-1]) || k > 1 && callLine.MatchString(lines[k-2]) && vectorLiteral.MatchString(lines[k-1])):
					afterCall++
				case slices.ContainsFunc(loops, func(l [2]int64) bool { return l[0] <= at && at <= l[1] }):
					inLoop++
				default:
					others++
				}
			}
			wantIn := 0
			switch c.shape {
			case "branch":
				wantIn = 2 // the reloads at the start of the side that reads them
			case "split":
				wantIn = 1 // the vector constant, unpinned
			}
			if inLoop != wantIn || afterCall != c.afterCall || others != c.others {
				t.Errorf("%s %q: %d loads inside loops, %d after calls, %d others; want %d, %d, %d:\n%s", arch, c.shape, inLoop, afterCall, others, wantIn, c.afterCall, c.others, listing)
			}
		}
	}
}
