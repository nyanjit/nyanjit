package compile_test

import (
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

// vectorVarBuild builds a loop that carries the vector Var y = (y ^ x) + x
// over count vectors at base, with integer lanes every engine target
// lowers natively. By shape, the loop also calls callee: "yield" every
// 64th iteration, from a block that jumps back to the header; "latch"
// likewise, but the calling block falls into a latch block that the loop
// body also jumps to, so the call joins the loop away from its header.
// "inner" runs, per vector, an inner loop that calls in every iteration
// and reads no vector. "home" calls once before the loop, so y enters it
// from its home. "many" carries 20 vector Vars and yields like "yield".
func vectorVarBuild(callee uintptr, shape string) func(*n.Builder) {
	return func(b *n.Builder) {
		typ := ir.Vec(4, 32)
		base, count := b.ParamNative(), b.ParamNative()
		nv := 1
		if shape == "many" {
			nv = 20
		}
		ys := make([]n.Var, nv)
		for k := range ys {
			ys[k] = b.Var(b.VLoad(typ, b.Add(base, b.ConstNative(uint64(16*k)))))
		}
		i, j := b.Var(b.ConstNative(0)), b.Var(b.ConstNative(0))
		if shape == "home" {
			b.CallC(b.ConstNative(uint64(callee)), count)
		}
		loop, done := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
		x := b.VLoad(typ, b.Add(base, b.ShiftLeft(b.Get(i), 4)))
		for k, y := range ys {
			if k != 0 {
				x = b.Add(x, b.Get(ys[k-1]))
			}
			b.Set(y, b.Add(b.Xor(b.Get(y), x), x))
		}
		if shape == "inner" {
			b.Set(j, b.ConstNative(0))
			inner, innerDone := b.NewLabel(), b.NewLabel()
			b.Bind(inner)
			b.Branch(b.CompareImmediate(b.Get(j), ir.BranchAboveEqual, 3), innerDone)
			b.CallC(b.ConstNative(uint64(callee)), b.Get(j))
			b.Set(j, b.Add(b.Get(j), b.ConstNative(1)))
			b.Jump(inner)
			b.Bind(innerDone)
		}
		b.Set(i, b.Add(b.Get(i), b.ConstNative(1)))
		switch shape {
		case "yield", "many":
			slow := b.NewLabel()
			b.Branch(b.IsZero(b.And(b.Get(i), b.ConstNative(63))), slow)
			b.Jump(loop)
			b.Bind(slow)
			b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
		case "latch":
			slow, latch := b.NewLabel(), b.NewLabel()
			b.Branch(b.IsZero(b.And(b.Get(i), b.ConstNative(63))), slow)
			b.Jump(latch)
			b.Bind(slow)
			b.CallC(b.ConstNative(uint64(callee)), b.Get(i))
			b.Bind(latch)
			b.Set(i, b.Add(b.Get(i), b.ConstNative(0)))
		}
		b.Jump(loop)
		b.Bind(done)
		for k, y := range ys {
			b.VStore(b.Add(base, b.ConstNative(uint64(16*k))), b.Get(y))
		}
		b.Return(b.ConstNative(0))
	}
}

// vectorVarListing holds a target's listing patterns: stack accesses of
// vector registers, calls, returns and branches to an address.
type vectorVarListing struct {
	access, call, ret, branch *regexp.Regexp
}

var (
	listingLine       = regexp.MustCompile(`^\s*([0-9a-f]+):?\s+(.*)$`)
	vectorVarListings = map[string]vectorVarListing{
		"arm64":   {regexp.MustCompile(`^(?:ldr|str|ldur|stur) Q\d+, \[SP`), regexp.MustCompile(`^blr `), regexp.MustCompile(`^ret$`), regexp.MustCompile(`^(?:b|b\.\w+|cbn?z \w+,|tbn?z \w+, #\d+,) 0x([0-9a-f]+)$`)},
		"amd64":   {regexp.MustCompile(`^movdqu (?:xmm\d+, \[RSP|\[RSP[^\]]*\], xmm)`), regexp.MustCompile(`^call `), regexp.MustCompile(`^ret$`), regexp.MustCompile(`^j\w+ 0x([0-9a-f]+)$`)},
		"loong64": {regexp.MustCompile(`^v(?:ld|st) vr\d+, -?\d+\(r3\)`), regexp.MustCompile(`^jirl r1,`), regexp.MustCompile(`^jirl r0, r1, 0$`), regexp.MustCompile(`^(?:b|beq|bne|blt|bge|bltu|bgeu|beqz|bnez)\b.* 0x([0-9a-f]+)$`)},
		"ppc64le": {regexp.MustCompile(`^(?:lxvd2x|stxvd2x) vs\d+, r1,`), regexp.MustCompile(`^bctrl`), regexp.MustCompile(`^blr$`), regexp.MustCompile(`^(?:b|bc|beq|bne|blt|bge|bgt|ble|bdnz)\b.* 0x([0-9a-f]+)$`)},
	}
)

// vectorStackAccesses counts the stack accesses of vector registers in a
// listing: inside innermost loops, apart from the straight-line runs that
// contain a call (fast), and in those runs (call). Loops are backward
// branches, except from edge stubs after a return.
func vectorStackAccesses(arch, listing string) (fast, call int) {
	pat := vectorVarListings[arch]
	type line struct {
		at   int64
		text string
	}
	var lines []line
	for _, s := range strings.Split(listing, "\n") {
		if m := listingLine.FindStringSubmatch(s); m != nil {
			at, _ := strconv.ParseInt(m[1], 16, 64)
			lines = append(lines, line{at, m[2]})
		}
	}
	targets := map[int64]bool{}
	var loops [][2]int64
	var rets []int64
	for _, l := range lines {
		if pat.ret.MatchString(l.text) {
			rets = append(rets, l.at)
		}
		if m := pat.branch.FindStringSubmatch(l.text); m != nil {
			to, _ := strconv.ParseInt(m[1], 16, 64)
			targets[to] = true
			if to <= l.at && !slices.ContainsFunc(rets, func(r int64) bool { return to < r && r < l.at }) {
				loops = append(loops, [2]int64{to, l.at})
			}
		}
	}
	innermost := func(at int64) bool {
		for _, o := range loops {
			if o[0] <= at && at <= o[1] && !slices.ContainsFunc(loops, func(i [2]int64) bool { return i != o && o[0] <= i[0] && i[1] <= o[1] }) {
				return true
			}
		}
		return false
	}
	// Runs end at branches and returns and start at branch targets.
	start := 0
	for k := range lines {
		end := k == len(lines)-1 || targets[lines[k+1].at] || pat.branch.MatchString(lines[k].text) || pat.ret.MatchString(lines[k].text)
		if !end {
			continue
		}
		run := lines[start : k+1]
		calls := slices.ContainsFunc(run, func(l line) bool { return pat.call.MatchString(l.text) })
		for _, l := range run {
			switch {
			case !pat.access.MatchString(l.text):
			case calls:
				call++
			case innermost(l.at):
				fast++
			}
		}
		start = k + 1
	}
	return fast, call
}

// TestBaselineVectorVarListing checks that a vector Var a loop reads stays
// in a register on the loop's paths without calls, on every target with
// native vectors: the calling paths store it before the call and reload
// it after; a loop that calls on every iteration but reads no vector (the
// inner loop of "inner") keeps it in memory; a Var that enters the loop
// from its home is loaded once, before it (after the call that put it
// there). The 20 Vars of "many" fit in arm64's and loong64's registers;
// amd64 and ppc64le keep some of them in memory.
func TestBaselineVectorVarListing(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker lowers vectors as lanes")
	}
	for _, arch := range []string{"arm64", "amd64", "loong64", "ppc64le"} {
		spec := compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}
		if arch == "loong64" {
			spec.CPU = abi.CPUProfile{Extensions: []string{"lsx"}}
		}
		target, err := compile.NewTarget(spec)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			shape string
			call  int
		}{
			{"", 0},
			{"yield", 2},
			{"latch", 2},
			{"inner", 0},
			{"home", 2},
			{"many", 40},
		} {
			if c.shape == "many" && (arch == "amd64" || arch == "ppc64le") {
				continue
			}
			b := n.NewBuilder()
			vectorVarBuild(0x10000, c.shape)(b)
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
			if fast, call := vectorStackAccesses(arch, listing); fast != 0 || call != c.call {
				t.Errorf("%s %q: %d vector stack accesses in loops without calls, %d with; want 0, %d:\n%s", arch, c.shape, fast, call, c.call, listing)
			}
		}
	}
}
