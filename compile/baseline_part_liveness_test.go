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
	t.Run("loop summaries", checkLoopSummaries)
	t.Run("part words", checkPartWords)
	t.Run("skipped liveness", checkSkippedPartLiveness)
	t.Run("shared Var homes", checkSharedVarHomes)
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

// Compare each summary with an independent reverse walk. Header 2's
// loop has a second entry through block 1 when the extra edge is present.
// That block's call and write must then reach the outer summary via 3.
func checkLoopSummaries(t *testing.T) {
	for _, extra := range []bool{false, true} {
		e := baselineEngine{blocks: make([]bBlock, 6)}
		a := &e.alloc
		preds := [][]int32{{4}, {0}, {0, 3}, {2}, {2}, {3}}
		if extra {
			preds[3] = append(preds[3], 1)
		}
		for b, ps := range preds {
			e.blocks[b].reach = true
			a.predStart = append(a.predStart, int32(len(a.preds)))
			a.preds = append(a.preds, ps...)
			a.lread = append(a.lread, 1<<b)
			a.lset = append(a.lset, 1<<(b+8))
		}
		a.predStart = append(a.predStart, int32(len(a.preds)))
		e.blocks[1].calls = true
		e.findLoops()
		for _, h := range []int{0, 2} {
			var want uint64
			var visit func(int32)
			visit = func(b int32) {
				if int(b) < h || want&(1<<b) != 0 {
					return
				}
				want |= 1 << b
				for _, p := range preds[b] {
					visit(p)
				}
			}
			visit(int32(h))
			if a.loopReads[h] != want || a.loopSets[h] != want<<8 || a.loopCalls[h] != (want&2 != 0) {
				t.Fatalf("second entry %t, header %d: reads %x sets %x calls %t, want blocks %x", extra, h, a.loopReads[h], a.loopSets[h], a.loopCalls[h], want)
			}
		}
	}
}

// A later predecessor can ask about first reads even when pinVars
// skipped liveness. Neither missing nor stale masks answer that query.
func checkSkippedPartLiveness(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reuse bool
	}{
		{"reused", true}, {"fresh", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := baselineEngine{blocks: make([]bBlock, 3), partVar: []int32{0, 1}}
			if tc.reuse {
				defs := e.alloc.resetPartLiveness(len(e.blocks), 1)
				e.hasCall = true
				e.alloc.markPart(defs, 0, 0, false)
				e.partFirstReads()
			}
			e.hasGoCall = true
			e.pinVars()
			if e.alloc.pwords != 0 {
				t.Fatal("expected skipped liveness")
			}
			for p := range int32(2) {
				if !e.partReadFirst(1, p) {
					t.Errorf("part %d must conservatively count as read", p)
				}
			}
		})
	}
}

// Block 1 propagates into the later block 3, which must then propagate
// through 2. Kill different parts on either side of the back edge.
func checkPartWords(t *testing.T) {
	e := baselineEngine{blocks: make([]bBlock, 4)}
	a := &e.alloc
	a.predStart = []int32{0, 0, 2, 3, 4}
	a.preds = []int32{0, 3, 1, 2}
	reset := func(words int) []uint64 {
		t.Helper()
		defs := a.resetPartLiveness(len(e.blocks), words)
		if len(a.partIn) != len(e.blocks)*words || len(defs) != len(a.partIn) {
			t.Fatalf("%d words per block: live length %d, definitions length %d", words, len(a.partIn), len(defs))
		}
		return defs
	}
	defs := reset(3)
	for p := range int32(129) {
		a.markPart(defs, 1, p, false)
	}
	a.markPart(defs, 3, 63, true)
	a.markPart(defs, 2, 64, true)
	e.partLiveness(defs)
	e.hasCall = true
	e.partFirstReads()
	for b := range 4 {
		for p := range 129 {
			want := !(b >= 2 && p == 63 || b == 2 && p == 64)
			if e.partReadFirst(int32(b), int32(p)) != (b == 1) {
				t.Fatalf("block %d part %d: wrong first read", b, p)
			}
			if e.partLiveIn(int32(b), int32(p)) != want {
				t.Fatalf("block %d part %d: want live %t", b, p, want)
			}
		}
	}
	// Reuse the same allocation with a shorter stride. Block 1 has only a
	// later predecessor, so it needs first reads even without a call.
	start := &a.partIn[0]
	defs = reset(1)
	if &a.partIn[0] != start {
		t.Fatal("lost reusable mask storage")
	}
	for i, word := range a.partIn {
		if word != 0 || defs[i] != 0 {
			t.Fatalf("stale masks in block %d", i)
		}
	}
	e.hasCall = false
	e.blocks[1].reach, e.blocks[3].reach = true, true
	a.markPart(defs, 1, 63, false)
	a.markPart(defs, 1, 63, true)
	a.markPart(defs, 1, 0, true)
	a.markPart(defs, 1, 0, false)
	e.partLiveness(defs)
	e.partFirstReads()
	if !e.partReadFirst(1, 63) || e.partReadFirst(1, 0) || !e.partLiveIn(3, 63) || e.partReadFirst(3, 63) {
		t.Fatal("late entry lost local read order or propagated liveness")
	}
}

// checkSharedVarHomes decodes two words through the same temporary Var.
// The first snapshot must survive the second Set. If a successor reads
// the temporary too, its final content must still be written back.
func checkSharedVarHomes(t *testing.T) {
	for _, live := range []bool{false, true} {
		pb := ir.NewProgramBuilder()
		b := pb.Entry()
		word := abi.Word{Bits: 64}
		a, c := pb.Param(b, word), pb.Param(b, word)
		typ := ir.Scalar(64)
		left, right := pb.Var(b, typ, a), pb.Var(b, typ, c)
		local := func() int { return pb.Var(b, typ, pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: 64})) }
		x, l, r := local(), local(), local()
		get := func(v int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpGet, Bits: 64, Type: typ, Variable: v})
		}
		set := func(v, src int) {
			pb.Append(b, ir.Instruction{Op: ir.OpSet, Bits: 64, Type: typ, Variable: v, A: src})
		}
		decode := func(ptr, dst int) {
			load := pb.Append(b, ir.Instruction{Op: ir.OpLoad64, A: get(ptr), ByteOrder: ir.ByteOrderLittleEndian})
			set(x, pb.Append(b, ir.Instruction{Op: ir.OpReverseBytes, Bits: 64, A: load}))
			set(dst, get(x))
		}
		decode(left, l)
		decode(right, r)
		u, v := get(l), get(r)
		target := pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: ir.NativeWidth, Symbol: "cmp"})
		fp := abi.Word{Kind: abi.WordFloat, Bits: 64}
		sig := &abi.Signature{Params: []abi.Word{fp, fp}, Results: []abi.Word{word}}
		call := pb.Append(b, ir.Instruction{Op: ir.OpCallC, Signature: sig, Args: []int{target, u, v}})
		if live {
			exit := pb.NewBlock()
			pb.Jump(b, exit)
			b = exit
			call = get(x)
		}
		pb.Return(b, pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: call}))
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		f := Func{ABI: abi.C, Context: ContextExternal, PCRelativeSymbols: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}, SkipDeadVarInitializers: true}
		listing, err := lowerListing(p, TargetSpec{Architecture: "arm64", Tier: TierOptimized}, f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(listing, "rev X") != 2 || !strings.Contains(listing, "fmov D0, X0") || !strings.Contains(listing, "fmov D1, X") {
			t.Fatalf("live=%t: missing decoded arguments:\n%s", live, listing)
		}
		if live {
			if !strings.Contains(listing, "str X1, [SP,") {
				t.Errorf("missing writeback of the live second word:\n%s", listing)
			}
		} else if strings.Contains(listing, "str X") || !strings.Contains(listing, "fmov D1, X1") {
			t.Errorf("expected both decoded arguments directly from registers:\n%s", listing)
		}
	}
}
