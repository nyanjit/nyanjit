package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// loopEntryStackStore matches, per 64-bit target, a store to the stack.
var loopEntryStackStore = map[string]*regexp.Regexp{
	"arm64":   regexp.MustCompile(`^st[rp]\S* .*\[SP`),
	"amd64":   regexp.MustCompile(`^mov \S+ ptr \[RSP`),
	"riscv64": regexp.MustCompile(`^s[dw] .*\(x2\)`),
	"loong64": regexp.MustCompile(`^st\.[dw] .*\(r3\)`),
	"ppc64le": regexp.MustCompile(`^stw?d?u? .*\(r1\)`),
}

// loopEntryStackLoad matches, per 64-bit target, a load from the stack.
var loopEntryStackLoad = map[string]*regexp.Regexp{
	"arm64":   regexp.MustCompile(`^ld[rp]\S* .*\[SP`),
	"amd64":   regexp.MustCompile(`^mov \S+, \S+ ptr \[RSP`),
	"riscv64": regexp.MustCompile(`^l[dw] .*\(x2\)`),
	"loong64": regexp.MustCompile(`^ld\.[dw] .*\(r3\)`),
	"ppc64le": regexp.MustCompile(`^(ld|lwz) .*\(r1\)`),
}

var loopEntryLine = regexp.MustCompile(`^\s*([0-9a-f]{4,}):?\s+(.*)$`)

// loopEntryBody returns the instructions from the target of the listing's
// last conditional backward branch to that branch.
func loopEntryBody(listing string) []string {
	type line struct {
		at   uint64
		text string
	}
	var lines []line
	for _, l := range strings.Split(listing, "\n") {
		m := loopEntryLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		at, _ := strconv.ParseUint(m[1], 16, 64)
		lines = append(lines, line{at, strings.TrimSpace(m[2])})
	}
	var body []string
	for i, l := range lines {
		f := strings.Fields(l.text)
		if len(f) < 2 || f[0] == "b" || f[0] == "jmp" || !strings.HasPrefix(f[0], "b") && !strings.HasPrefix(f[0], "j") && !strings.HasPrefix(f[0], "cb") {
			continue
		}
		target, ok := strings.CutPrefix(f[len(f)-1], "0x")
		if !ok {
			continue
		}
		to, err := strconv.ParseUint(target, 16, 64)
		if err != nil || to >= l.at {
			continue
		}
		body = body[:0]
		for _, k := range lines[:i+1] {
			if k.at >= to {
				body = append(body, k.text)
			}
		}
	}
	return body
}

// TestBaselineLoopEntryFreesRegisters checks that a one-block copy loop,
// entered with every register holding a Var it never reads, touches no
// stack per iteration: those Vars go to their homes once, before the loop,
// instead of the body storing them and the back edge reloading them on
// every iteration (nyanheft's lifted REP MOVSQ), and the pointer parameter
// the loop reads, which waits in its home, is loaded once on entry rather
// than in every iteration.
func TestBaselineLoopEntryFreesRegisters(t *testing.T) {
	for _, c := range []struct {
		arch  string
		scale bool
	}{{"arm64", false}, {"amd64", false}, {"riscv64", false}, {"loong64", false}, {"ppc64le", false},
		{"arm64", true}, {"amd64", true}, {"riscv64", true}, {"loong64", true}, {"ppc64le", true}} {
		arch, name := c.arch, c.arch
		if c.scale {
			name += "/scale"
		}
		tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		b := n.NewBuilderFor(tg, compile.Func{ABI: abi.C, Context: compile.ContextForeign,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
		p := b.Param()
		field := func(i int) n.Value { return b.Add(p, b.Const(uint64(i*8))) }
		si, di, count := b.Var(b.Load64(field(0))), b.Var(b.Load64(field(1))), b.Var(b.Load64(field(2)))
		var other [40]n.Var
		for i := range other {
			other[i] = b.Var(b.Load64(field(4 + i)))
		}
		loop, end := b.NewLabel(), b.NewLabel()
		b.Branch(b.IsZero(b.Get(count)), end)
		b.Bind(loop)
		from := b.Add(b.Get(si), b.Load64(field(3)))
		to := b.Add(b.Get(di), b.Load64(field(3)))
		w := b.Load64(from)
		if c.scale {
			// The multiplier is a 64-bit constant no instruction takes as
			// an immediate: the body needs a register for it too.
			w = b.Mul(w, b.Const(0x9e3779b97f4a7c15))
		}
		b.Store64(to, w)
		b.Set(si, b.Add(b.Get(si), b.Const(8)))
		b.Set(di, b.Add(b.Get(di), b.Const(8)))
		left := b.Sub(b.Get(count), b.Const(1))
		b.Set(count, left)
		b.Branch(b.Compare(left, ir.BranchNotEqual, b.Const(0)), loop)
		b.Bind(end)
		for i, v := range []n.Var{si, di, count} {
			b.Store64(field(i), b.Get(v))
		}
		for i := range other {
			b.Store64(field(4+i), b.Get(other[i]))
		}
		b.Return(b.Const(0))
		u, err := b.Lower()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s, err := u.Listing()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body := loopEntryBody(s)
		if len(body) == 0 {
			t.Fatalf("%s: no loop in\n%s", name, s)
		}
		for _, l := range body {
			if loopEntryStackStore[arch].MatchString(l) {
				t.Errorf("%s: the loop stores to the stack: %q in\n%s", name, l, strings.Join(body, "\n"))
				break
			}
		}
		for _, l := range body {
			if loopEntryStackLoad[arch].MatchString(l) {
				t.Errorf("%s: the loop loads from the stack: %q in\n%s", name, l, strings.Join(body, "\n"))
				break
			}
		}
	}
}
