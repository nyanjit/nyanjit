package compile

import (
	"regexp"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

// partLivenessLoop builds a loop that updates vars Vars and, after the
// updates, leaves for a block that calls a C function and returns 0
// without reading them (a trap path), and otherwise returns their sum.
func partLivenessLoop(t *testing.T, vars int) *ir.SealedProgram {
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
	vs := make([]builder.Var, vars)
	for k := range vs {
		v, err := b.Var(must(b.Add(n, must(b.Const(uint64(k))))))
		if err != nil {
			t.Fatal(err)
		}
		vs[k] = v
	}
	i, err := b.Var(n)
	if err != nil {
		t.Fatal(err)
	}
	head, trap, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Bind(head)
	z, err := b.CompareImmediate(must(b.Get(i)), ir.BranchEqual, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.Branch(z, done)
	early, err := b.CompareImmediate(must(b.Load64(n)), ir.BranchEqual, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.Branch(early, trap)
	for _, v := range vs {
		b.Set(v, must(b.Add(must(b.Get(v)), must(b.Const(1)))))
	}
	must(b.CallC(must(b.ConstNative(0x2000))))
	bad, err := b.CompareImmediate(must(b.Load64(ptr)), ir.BranchEqual, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.Branch(bad, trap)
	b.Set(i, must(b.Sub(must(b.Get(i)), must(b.Const(1)))))
	b.Jump(head)
	b.Bind(trap)
	must(b.CallC(must(b.ConstNative(0x1000))))
	b.Return(must(b.Const(0)))
	b.Bind(done)
	sum := must(b.Get(vs[0]))
	for _, v := range vs[1:] {
		sum = must(b.Add(sum, must(b.Get(v))))
	}
	b.Return(sum)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestBaselineDeadPartsOnEdges checks that an edge into a block that reads
// no Var moves no Var content: on arm64 every branch to the trap block goes
// to it directly, with no stub that reloads or moves the Vars first. The
// trap block's state is fixed by an edge taken before the loop's call, so
// without part liveness the edge after the call reloads every Var the call
// spilled.
func TestBaselineDeadPartsOnEdges(t *testing.T) {
	f := Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
	trapCall := regexp.MustCompile(`^([0-9a-f]+)\s+movz X16, #0x1000$`)
	jump := regexp.MustCompile(`\sb 0x([0-9a-f]+)$`)
	for _, vars := range []int{4, 12, 20} {
		l, err := lowerListing(partLivenessLoop(t, vars), TargetSpec{Architecture: "arm64", Tier: TierBaseline}, f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(l, "\n")
		trap := ""
		for _, line := range lines {
			if m := trapCall.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				trap = strings.TrimLeft(m[1], "0")
			}
		}
		if trap == "" {
			t.Fatalf("vars=%d: no trap call in\n%s", vars, l)
		}
		for _, line := range lines {
			if m := jump.FindStringSubmatch(line); m != nil && m[1] == trap {
				t.Errorf("vars=%d: a stub moves Vars into the trap block, which reads none: %q\n%s", vars, line, l)
			}
		}
	}
}
