package compile

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

// fpBankLoop builds x = 1.0; for i := n; i != 0; i-- { x = x*0.5 + 2 }, or,
// with load, x = x*0.5 + *p, and returns x.
func fpBankLoop(t *testing.T, load bool) *ir.SealedProgram {
	t.Helper()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	b := builder.NewBuilder()
	n := must(b.Param())
	ptr := must(b.Param())
	x, err := b.Var(must(b.Float64(1)))
	if err != nil {
		t.Fatal(err)
	}
	i, err := b.Var(n)
	if err != nil {
		t.Fatal(err)
	}
	head, done := b.NewLabel(), b.NewLabel()
	b.Bind(head)
	z, err := b.CompareImmediate(must(b.Get(i)), ir.BranchEqual, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.Branch(z, done)
	addend := must(b.Float64(2))
	if load {
		addend = must(b.Load64(ptr))
	}
	b.Set(x, must(b.FAdd(must(b.FMul(must(b.Get(x)), must(b.Float64(0.5)))), addend)))
	b.Set(i, must(b.Sub(must(b.Get(i)), must(b.Const(1)))))
	b.Jump(head)
	b.Bind(done)
	b.Return(must(b.Get(x)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// loopBody returns the listing lines from the target of the last backward
// jump up to that jump.
func loopBody(t *testing.T, listing string, jump *regexp.Regexp) []string {
	t.Helper()
	lines := strings.Split(listing, "\n")
	address := func(line string) int64 {
		f := strings.Fields(line)
		if len(f) == 0 {
			return -1
		}
		v, err := strconv.ParseInt(strings.TrimSuffix(f[0], ":"), 16, 64)
		if err != nil {
			return -1
		}
		return v
	}
	for k := len(lines) - 1; k >= 0; k-- {
		m := jump.FindStringSubmatch(lines[k])
		if m == nil {
			continue
		}
		target, _ := strconv.ParseInt(m[1], 0, 64)
		if target >= address(lines[k]) {
			continue
		}
		var body []string
		for _, line := range lines[:k+1] {
			if a := address(line); a >= target {
				body = append(body, line)
			}
		}
		return body
	}
	t.Fatalf("no backward jump in\n%s", listing)
	return nil
}

// TestBaselineFPVarBanks checks that a float Var set from a constant and
// updated by FP arithmetic in a loop stays in an FP register at the
// baseline tier: the loop moves nothing from the FP bank to the general one.
func TestBaselineFPVarBanks(t *testing.T) {
	cases := []struct {
		arch       string
		jump, move *regexp.Regexp
	}{
		{"arm64", regexp.MustCompile(`\sb (0x[0-9a-f]+)$`), regexp.MustCompile(`fmov [XW]\d+, [DS]\d+`)},
		{"amd64", regexp.MustCompile(`\sjmp (0x[0-9a-f]+)$`), regexp.MustCompile(`movq R\w+, xmm`)},
		{"loong64", regexp.MustCompile(`\sb (0x[0-9a-f]+)$`), regexp.MustCompile(`movfr2gr`)},
	}
	for _, load := range []bool{false, true} {
		p := fpBankLoop(t, load)
		for _, c := range cases {
			l, err := lowerListing(p, TargetSpec{Architecture: c.arch, Tier: TierBaseline}, Func{})
			if err != nil {
				t.Fatalf("%s: %v", c.arch, err)
			}
			for _, line := range loopBody(t, l, c.jump) {
				if c.move.MatchString(line) {
					t.Errorf("%s load=%v: the loop moves the Var out of the FP bank: %q\n%s", c.arch, load, line, l)
				}
			}
		}
	}
}

// TestBaselineFPLoads checks that on arm64 a load whose first use is FP
// arithmetic loads into an FP register, with no move from a general one.
func TestBaselineFPLoads(t *testing.T) {
	l, err := lowerListing(fpBankLoop(t, true), TargetSpec{Architecture: "arm64", Tier: TierBaseline}, Func{})
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Join(loopBody(t, l, regexp.MustCompile(`\sb (0x[0-9a-f]+)$`)), "\n")
	if !regexp.MustCompile(`ldr D\d+, \[X\d+\]`).MatchString(body) || regexp.MustCompile(`fmov [DS]\d+, [XW]\d+`).MatchString(body) {
		t.Errorf("the load does not go straight to an FP register:\n%s", l)
	}
}
