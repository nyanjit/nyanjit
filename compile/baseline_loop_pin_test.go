package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// loopPinShapes are loopPinBuild's shapes.
var loopPinShapes = []string{"basic", "write", "ownerwrite", "exit", "nested", "twice", "yield", "skip"}

// loopPinBuild builds f(buf, count, callee) over the uint64 words at buf.
// Nine heavy Vars, read in a loop nested two deep, take the pinned
// registers; the light Vars of the loop that follows, which calls callee,
// take them inside it (loopPins). Every Var is set from buf at entry and
// read at the end, so each spans the function. By shape, the light loop
// also writes a light Var ("write"), writes a heavy Var every 8th
// iteration ("ownerwrite"), leaves from a second block ("exit"), reads the
// light Vars in an inner loop ("nested"), is followed by a second light loop
// over other Vars ("twice"), or calls only every 8th iteration from a block
// that jumps back to the header ("yield"). "skip" writes a light Var before
// the loop and branches around it to its exit block when count is below 8,
// and writes the Var in the loop.
func loopPinBuild(shape string) func(*n.Builder) {
	return func(b *n.Builder) {
		buf, count, callee := b.Param(), b.Param(), b.Param()
		word := func(k int) n.Value { return b.Add(buf, b.Const(uint64(8*k))) }
		heavy := make([]n.Var, 9)
		for k := range heavy {
			heavy[k] = b.Var(b.Load64(word(k)))
		}
		lights := make([]n.Var, 6)
		for k := range lights {
			lights[k] = b.Var(b.Load64(word(10 + k)))
		}
		acc, i, j := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
		b.CallC(callee, count)
		outer, inner, innerDone, outerDone := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(outer)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), outerDone)
		b.Set(j, b.Const(0))
		b.Bind(inner)
		b.Branch(b.CompareImmediate(b.Get(j), ir.BranchAboveEqual, 4), innerDone)
		sum := b.Get(acc)
		for _, h := range heavy {
			sum = b.Add(b.Xor(sum, b.Get(h)), b.Get(j))
		}
		b.Set(acc, sum)
		b.Set(j, b.Add(b.Get(j), b.Const(1)))
		b.Jump(inner)
		b.Bind(innerDone)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(outer)
		b.Bind(outerDone)
		light := func(ls []n.Var) {
			b.Set(i, b.Const(0))
			loop, done := b.NewLabel(), b.NewLabel()
			if shape == "skip" {
				b.Set(ls[0], b.Add(b.Get(ls[0]), b.Const(1)))
				b.Branch(b.CompareImmediate(count, ir.BranchBelow, 8), done)
			}
			b.Bind(loop)
			b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
			at := b.Add(buf, b.ShiftLeft(b.Add(b.And(b.Get(i), b.Const(3)), b.Const(40)), 3))
			mix := func() {
				v := b.Load64(at)
				for _, l := range ls {
					v = b.Add(b.RotateLeft(v, 7), b.Get(l))
				}
				b.Store64(at, v)
			}
			if shape == "nested" {
				b.Set(j, b.Const(0))
				in, inDone := b.NewLabel(), b.NewLabel()
				b.Bind(in)
				b.Branch(b.CompareImmediate(b.Get(j), ir.BranchAboveEqual, 3), inDone)
				mix()
				b.Set(j, b.Add(b.Get(j), b.Const(1)))
				b.Jump(in)
				b.Bind(inDone)
			} else {
				mix()
			}
			switch shape {
			case "write":
				b.Set(ls[1], b.Add(b.Get(ls[1]), b.Const(3)))
			case "skip":
				b.Set(ls[0], b.Add(b.Get(ls[0]), b.Const(5)))
			case "ownerwrite":
				write, skip := b.NewLabel(), b.NewLabel()
				b.Branch(b.IsZero(b.And(b.Get(i), b.Const(7))), write)
				b.Jump(skip)
				b.Bind(write)
				b.Set(heavy[0], b.Add(b.Get(heavy[0]), b.Get(i)))
				b.Bind(skip)
			case "exit":
				b.Branch(b.CompareImmediate(b.Get(i), ir.BranchEqual, 50), done)
				b.Store64(b.Add(at, b.Const(64)), b.Add(b.Get(ls[2]), b.Get(i)))
			}
			if shape == "yield" {
				next, slow := b.NewLabel(), b.NewLabel()
				b.Set(i, b.Add(b.Get(i), b.Const(1)))
				b.Branch(b.IsZero(b.And(b.Get(i), b.Const(7))), slow)
				b.Jump(next)
				b.Bind(slow)
				b.CallC(callee, b.Get(i))
				b.Bind(next)
				b.Jump(loop)
			} else {
				b.CallC(callee, b.Get(i))
				b.Set(i, b.Add(b.Get(i), b.Const(1)))
				b.Jump(loop)
			}
			b.Bind(done)
		}
		light(lights[:3])
		if shape == "twice" {
			light(lights[3:])
		}
		// The Vars cross a call to the end: a stale home shows.
		b.CallC(callee, count)
		total := b.Get(acc)
		for _, h := range heavy {
			total = b.Add(total, b.Get(h))
		}
		for _, l := range lights {
			total = b.Add(total, b.Get(l))
		}
		b.Store64(b.Add(buf, b.Const(8*79)), total)
		b.Return(total)
	}
}

// TestBaselineLoopPinListing checks that the light loop of each
// loopPinBuild shape keeps its Vars in pinned registers on arm64: at most
// two stack accesses in it, the reloads of the values its call clobbers
// (count and callee). The loop is the smallest one around its first ROR.
func TestBaselineLoopPinListing(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("the Builder checks the 64-bit call target against a 32-bit host")
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`^\s*([0-9a-f]+):?\s+(.*)$`)
	branch := regexp.MustCompile(`^(?:b|b\.\w+) 0x([0-9a-f]+)$`)
	for _, shape := range loopPinShapes {
		b := n.NewBuilder()
		loopPinBuild(shape)(b)
		p, err := testFinishRaw(b)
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
		type l struct {
			at   int64
			text string
		}
		var lines []l
		ror := int64(-1)
		for _, s := range strings.Split(listing, "\n") {
			if m := line.FindStringSubmatch(s); m != nil {
				at, _ := strconv.ParseInt(m[1], 16, 64)
				lines = append(lines, l{at, m[2]})
				if ror < 0 && strings.HasPrefix(m[2], "ror ") {
					ror = at
				}
			}
		}
		lo, hi := int64(-1), int64(-1)
		for _, x := range lines {
			if m := branch.FindStringSubmatch(x.text); m != nil {
				to, _ := strconv.ParseInt(m[1], 16, 64)
				if to <= ror && ror <= x.at && (lo < 0 || x.at-to < hi-lo) {
					lo, hi = to, x.at
				}
			}
		}
		got := 0
		for _, x := range lines {
			if x.at >= lo && x.at <= hi && strings.Contains(x.text, "[SP") {
				got++
			}
		}
		if lo < 0 || got > 2 {
			t.Errorf("%s: %d stack accesses in the light loop, want at most 2:\n%s", shape, got, listing)
		}
	}
}
