package compile

import (
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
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
	t.Run("cross-block live sets", checkCrossLiveness)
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

// checkCrossLiveness puts definitions in block zero and all uses in the
// last block. The middle block gets its live set solely from its successor.
func checkCrossLiveness(t *testing.T) {
	for _, n := range []int{1, 63, 64, 65, 127, 128, 129} {
		end := uint32(n)
		e := baselineEngine{
			scopes: make([]bScope, 1), recs: make([]bRec, n), vblock: make([]uint32, n),
			blocks: []bBlock{
				{reach: true, end: end, term: ir.TermJump, to: 1},
				{reach: true, first: end, end: end, term: ir.TermJump, to: 2},
				{reach: true, first: end, end: end, term: ir.TermReturn, nArgs: 2 * end},
			},
		}
		e.alloc.rpo = []int32{0, 1, 2}
		for i := range n {
			e.args = append(e.args, uint32(i), uint32(i))
		}
		if err := e.analyzeUses(); err != nil {
			t.Fatal(err)
		}
		a := &e.alloc
		if len(a.cross) != n || a.words != (n+63)/64 {
			t.Fatalf("%d values: got %d cross IDs and %d words", n, len(a.cross), a.words)
		}
		for b := range e.blocks {
			for id := range a.words * 64 {
				live := a.liveIn[b*a.words+id/64]&(1<<(id%64)) != 0
				if live != (b != 0 && id < n) {
					t.Fatalf("%d values: block %d ID %d live=%t", n, b, id, live)
				}
			}
		}
	}
}
