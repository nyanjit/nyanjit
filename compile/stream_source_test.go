package compile

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// Compare with eager recording, including noncanonical fields that the
// validator must still see when an engine refusal sends us to Seal.
func checkStreamSource(t *testing.T) {
	t.Run("sparse labels", checkSparseLabels)
	t.Run("label overflow orders", checkLabelOverflowOrders)
	t.Run("failed recording releases borrowed data", func(t *testing.T) {
		WithSSAPipeline(t)
		target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
		for _, op := range []ir.Opcode{ir.OpGet, ir.OpStackAddress} {
			s, err := NewStream(target, Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			code := []ir.Instruction{{Op: op, Bits: 64}, {Op: ir.OpConst, Data: []byte{42}}}
			err = s.Segment(&ir.Segment{Code: code, Step: ir.ControlStep{Term: ir.TermReturn, End: 2, Result: 1}})
			if !errors.Is(err, ErrInvalidFunction) {
				t.Fatalf("%v: %v", op, err)
			}
			if s.recorder != nil {
				t.Errorf("%v: failed Stream retained the recorder", op)
			}
			if again := s.Segment(nil); again != err {
				t.Errorf("%v: Segment lost error: %v", op, again)
			}
			if _, again := s.Unit(); again != err {
				t.Errorf("%v: Unit lost error: %v", op, again)
			}
		}
	})
	t.Run("binding limit", func(t *testing.T) {
		const limit = 1 << 24
		if err := checkStreamBinding(limit); err != nil {
			t.Fatalf("inclusive label limit: %v", err)
		}
		seg := ir.Segment{Labels: []ir.Label{limit + 1}}
		c := getStreamChecker()
		defer putStreamChecker(c)
		if err := c.begin(&seg); !errors.Is(err, ErrInvalidFunction) || len(c.binding) != 0 || len(c.bindScope) != 0 {
			t.Fatalf("checker grew label tables to %d/%d: %v", len(c.binding), len(c.bindScope), err)
		}
		var r segmentRecorder
		if err := r.segment(&seg); !errors.Is(err, ErrInvalidFunction) || len(r.bindings) != 0 || len(r.labelScope) != 0 {
			t.Fatalf("recorder grew label tables to %d/%d: %v", len(r.bindings), len(r.labelScope), err)
		}
	})

	t.Run("explicit destinations", func(t *testing.T) {
		wantRule := func(err error, rule string) {
			t.Helper()
			var detail *ir.ValidationError
			if !errors.Is(err, ErrInvalidFunction) || !errors.As(err, &detail) || detail.Rule != rule {
				t.Fatalf("got %v, want %q", err, rule)
			}
		}
		first := ir.Segment{Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Term: ir.TermJump, End: 1, To: 1}}
		last := ir.Segment{Base: 1, Labels: []ir.Label{0}, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Term: ir.TermReturn, Start: 1, End: 2, Result: 1}}
		// Check independently of the engine, which rejects the missing label too.
		c := getStreamChecker()
		defer putStreamChecker(c)
		for _, seg := range []*ir.Segment{&first, &last} {
			if err := c.segment(seg); err != nil {
				t.Fatal(err)
			}
		}
		wantRule(c.finish(), "segment 0: jump target 1 out of range")
		first.Step.To = 1<<24 + 1
		checker := getStreamChecker()
		defer putStreamChecker(checker)
		wantRule(checker.segment(&first), "segment 0: jump target 16777217 out of range")
		var e baselineEngine
		_, _, err := e.recordEdge(0, first.Step.To, nil)
		wantRule(err, "segment 0 jumps to label 16777217")
	})
	t.Run("recorded edge diagnostics", func(t *testing.T) {
		for _, tc := range []struct {
			step ir.ControlStep
			rule string
		}{
			{ir.ControlStep{Term: ir.TermBranch, To: 2, Other: 3}, "step 1: jump target 2 out of range"},
			{ir.ControlStep{Term: ir.TermBranch, Other: 1}, "step 1: false branch target 1 out of range"},
			{ir.ControlStep{Term: ir.TermAccess, Other: 1}, "step 1: fault target 1 out of range"},
			{ir.ControlStep{Term: ir.TermSwitch, Cases: []int{0, 1, 2}}, "step 1: switch case target 1 out of range"},
		} {
			var r segmentRecorder
			// Reconstruction inserts a label at step 0. Only label 0 is explicit.
			tc.step.End = 1
			if err := r.segment(&ir.Segment{Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: tc.step}); err != nil {
				t.Fatal(err)
			}
			if err := r.segment(&ir.Segment{Base: 1, Labels: []ir.Label{0}, Step: ir.ControlStep{Term: ir.TermReturn, Start: 1, End: 1}}); err != nil {
				t.Fatal(err)
			}
			_, err := r.program()
			var detail *ir.ValidationError
			if !errors.Is(err, ErrInvalidFunction) || !errors.As(err, &detail) || detail.Rule != tc.rule {
				t.Errorf("got %v, want %q", err, tc.rule)
			}
		}
	})
	t.Run("late mutable declaration", func(t *testing.T) {
		c := getStreamChecker()
		defer putStreamChecker(c)
		err := c.declare(&ir.Variable{Declaration: 0}, 1)
		var detail *ir.ValidationError
		if !errors.As(err, &detail) || detail.Rule != "Var 0 is declared before its segment" {
			t.Fatalf("late declaration: %v", err)
		}
	})
	t.Run("owned comparison widths", func(t *testing.T) {
		target, err := NewTarget(TargetSpec{Architecture: "arm64", Tier: TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		e, err := newBaselineEngine(target.resolved(), Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		defer e.recycle()
		code := []ir.Instruction{
			{Op: ir.OpParam, Bits: 32},
			{Op: ir.OpSignExtend, A: 0, Imm: 32, Bits: 64},
			{Op: ir.OpConst, Bits: 64},
			{Op: ir.OpCompare, A: 1, B: 2, Bits: 64},
			{Op: ir.OpConst, Bits: 32},
			{Op: ir.OpCompare, A: 0, B: 4, Bits: 32},
		}
		seg := ir.Segment{Code: code, Step: ir.ControlStep{Arity: 1, End: len(code), Term: ir.TermReturn, Result: 3}}
		if err := e.segment(&seg); err != nil {
			t.Fatal(err)
		}
		if e.recs[3].bits != 32 {
			t.Fatal("comparison was not narrowed")
		}
		c := streamChecker{e: e, n: len(code)}
		c.own()
		if c.val(3).width != 64 || c.val(5).width != 32 {
			t.Fatalf("owned comparison widths %d, %d", c.val(3).width, c.val(5).width)
		}
	})

	t.Run("owned arithmetic inputs", func(t *testing.T) {
		// Check the simple arithmetic path without a recording engine,
		// as after scalarization takes ownership of the source values.
		c := getStreamChecker()
		defer putStreamChecker(c)
		seg := ir.Segment{
			Code: []ir.Instruction{
				{Op: ir.OpConst, Bits: 64},
				{Op: ir.OpCallGo, Bits: 64, Args: []int{0}, Signature: &abi.Signature{}},
				{Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
			},
			Step: ir.ControlStep{End: 3, Term: ir.TermReturn, Result: 2},
		}
		var v *ir.ValidationError
		if err := c.segment(&seg); !errors.Is(err, ErrInvalidFunction) || !errors.As(err, &v) ||
			v.Index != 1 || v.Op != ir.OpCallGo || !strings.Contains(v.Rule, "lists no result") {
			t.Fatalf("using an unspecified Go call result: %v", err)
		}
	})

	code := []ir.Instruction{
		{Op: ir.OpAdd, Type: ir.Scalar(32), A: -1 << 31, B: 1<<31 - 1, C: -1, Variable: -32768, Imm: ^uint64(0), Aligned: true, Contract: true, ByteOrder: 2, Bits: 64},
		{Op: ir.OpConst, Symbol: "late", EntryReg: -1, Variable: 1 << 16},
		{Op: ir.OpCallC, Args: []int{1, 2}, Data: []byte{3}, Effect: &abi.CallEffect{ArgumentRegisters: []string{"a"}}, Signature: &abi.Signature{Params: []abi.Word{{Bits: 32}}}},
		{Op: ir.OpLabelParam, EntryReg: -1},
		{Op: ir.OpConst, A: int(^uint(0) >> 1), B: -int(^uint(0) >> 1), C: int(^uint(0) >> 1)},
		{Op: ir.OpIntrinsic, Args: []int{7, 9}, Imm: 32},
		{Op: ir.OpIntrinsic, A: 1, Args: []int{4, 6}, Imm: 32},
	}
	seg := ir.Segment{Code: code, Step: ir.ControlStep{End: len(code), Term: ir.TermReturn}}
	var eager segmentRecorder
	compact := segmentRecorder{compact: true}
	if err := eager.segment(&seg); err != nil {
		t.Fatal(err)
	}
	if err := compact.segment(&seg); err != nil {
		t.Fatal(err)
	}
	if compact.rows[len(code)-2].flags&sourcePair == 0 || compact.rows[len(code)-1].flags&sourceFull == 0 {
		t.Fatal("wrong intrinsic storage")
	}
	want, err := eager.program()
	if err != nil {
		t.Fatal(err)
	}
	code[len(code)-2].Args[0] = 99
	code[len(code)-1].Args[1] = 99
	code[2].Args[0] = 99
	code[2].Data[0] = 99
	code[2].Effect.ArgumentRegisters[0] = "changed"
	code[2].Signature.Params[0].Bits = 64
	clear(code)
	got, err := compact.program()
	if err != nil {
		t.Fatal(err)
	}
	call := got.Instructions[2]
	if !reflect.DeepEqual(got, want) || call.Args[0] != 1 || call.Data[0] != 3 || call.Effect.ArgumentRegisters[0] != "a" || call.Signature.Params[0].Bits != 32 {
		t.Fatalf("recording changed after Segment: %+v", got.Instructions)
	}
}

func TestUnaryIntrinsicRecording(t *testing.T) {
	for _, ins := range []ir.Instruction{
		{Op: ir.OpIntrinsic, Imm: uint64(intrinsic.FExp), Args: []int{7}, Bits: 64, Type: ir.Scalar(64)},
		{Op: ir.OpIntrinsic, Imm: 1 << 63, Args: []int{-1}, B: 42, C: 13},
		{Op: ir.OpIntrinsic, Imm: 42, Args: []int{2}, A: 9},
		{Op: ir.OpIntrinsic, Imm: 42, Args: []int{int(^uint(0) >> 1)}},
	} {
		want := ins.Clone()
		var r segmentRecorder
		var row sourceRow
		r.record(&row, &ins)
		ins.Args[0] = 15
		if !reflect.DeepEqual(row.decode(r.full), want) {
			t.Fatalf("lost source fields: %+v", want)
		}
		if want.Bits == 64 && row.flags&sourceUnary == 0 {
			t.Fatal("unary intrinsic used full recording")
		}
	}
}

func TestOptimizedMathRecording(t *testing.T) {
	if optimizedSSA {
		t.Skip("engine disabled")
	}
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
	s, err := NewStream(target, Func{})
	if err != nil {
		t.Fatal(err)
	}
	code := []ir.Instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpIntrinsic, Bits: 64, Type: ir.Scalar(64), Imm: uint64(intrinsic.FExp), Args: []int{0}}}
	seg := ir.Segment{Code: code, Step: ir.ControlStep{End: 2, Arity: 1, Term: ir.TermReturn, Result: 1}}
	if err := s.Segment(&seg); err != nil {
		t.Fatal(err)
	}
	code[1].Args[0] = 99
	u, err := s.Unit()
	if err != nil {
		t.Fatal(err)
	}
	if u.baseline == nil || u.baseline.source == nil {
		t.Fatal("optimized math replayed the recording")
	}
	if _, err := u.RegisterScopes(); err != nil {
		t.Fatal(err)
	}
}

func checkSparseLabels(t *testing.T) {
	const high = maxStreamLabel
	first := ir.Segment{Labels: []ir.Label{0}, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Term: ir.TermJump, To: high, End: 1}}
	last := ir.Segment{Labels: []ir.Label{high}, Base: 1, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Term: ir.TermReturn, Start: 1, End: 2, Result: 1}}
	f := Func{ABI: abi.C}
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: tier})
		for _, check := range []bool{false, true} {
			f.CheckSegments = check
			s, err := NewStream(target, f)
			if err != nil {
				t.Fatal(err)
			}
			for _, seg := range []*ir.Segment{&first, &last} {
				if err := s.Segment(seg); err != nil {
					t.Fatal(err)
				}
			}
			if c := s.check; c != nil && len(c.binding) > 1 {
				t.Fatal("checker expanded through gap")
			}
			if r := s.recorder; r != nil && len(r.bindings) > 1 {
				t.Fatal("recorder expanded through gap")
			}
			if e := s.baseline; e != nil {
				if len(e.labelBlock) > 1 || e.labelTarget(high) != 1 || e.labelTarget(high-1) != -1 || e.labelTarget(0) != 0 {
					t.Fatal("wrong sparse engine binding")
				}
				if (&baselineStackSource{e: e}).block(high) != 1 {
					t.Fatal("stack analysis lost sparse edge")
				}
			}
			_, err = s.Unit()
			if tier == TierBaseline && !check {
				if err != nil {
					t.Fatalf("unchecked sparse jump: %v", err)
				}
			} else if !errors.Is(err, ErrInvalidFunction) || !strings.Contains(err.Error(), "label 1 is unbound") {
				t.Fatalf("gap: %v", err)
			}
		}
	}
	// Binding a high ID first is valid when every intervening label arrives.
	aliases := make([]ir.Label, denseLabelPrefix+1)
	for i := range aliases {
		aliases[i] = ir.Label(denseLabelPrefix - i)
	}
	seg := ir.Segment{Labels: aliases, Code: first.Code, Step: ir.ControlStep{Term: ir.TermReturn, End: 1}}
	c := getStreamChecker()
	defer putStreamChecker(c)
	if err := c.segment(&seg); err != nil {
		t.Fatal(err)
	}
	if len(c.over.entries) != 0 {
		t.Fatal("complete batch of aliases should stay dense")
	}
	if err := c.finish(); err != nil {
		t.Fatal(err)
	}
	if err := SealSegments([]ir.Segment{seg}); err != nil {
		t.Fatal(err)
	}
	// Across two segments a far first binding waits in the overflow list
	// until the second supplies the labels below it.
	const far = 3 * denseLabelPrefix
	reverse := make([]ir.Label, far+1)
	for i := range reverse {
		reverse[i] = ir.Label(far - i)
	}
	first.Labels, first.Step.To = reverse[:1], 0
	last.Labels = reverse[1:]
	split := getStreamChecker()
	defer putStreamChecker(split)
	if err := split.segment(&first); err != nil {
		t.Fatal(err)
	}
	if len(split.over.entries) != 1 || len(split.binding) != 0 {
		t.Fatalf("far binding: %d listed, table %d", len(split.over.entries), len(split.binding))
	}
	if err := split.segment(&last); err != nil {
		t.Fatal(err)
	}
	if len(split.over.entries) != 0 || len(split.binding) != far+1 {
		t.Fatalf("filled gap: %d listed, table %d", len(split.over.entries), len(split.binding))
	}
	if err := split.finish(); err != nil {
		t.Fatal(err)
	}
	if split.binding[0] != 2 || split.binding[far] != 1 || split.binding[denseLabelPrefix] != 2 {
		t.Fatal("wrong label owners after draining")
	}
	if err := SealSegments([]ir.Segment{first, last}); err != nil {
		t.Fatal(err)
	}
	seg.Labels = []ir.Label{high, high}
	if err := SealSegments([]ir.Segment{seg}); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("duplicate: %v", err)
	}
	// Scalarization undoes both bindings and records them again.
	v := ir.Type{Kind: ir.VectorKind, Lanes: 4, LaneBits: 32}
	seg.Labels = []ir.Label{0, high}
	seg.Code = []ir.Instruction{{Op: ir.OpVZero, Type: v, Bits: 32}, {Op: ir.OpSet, Type: v, Bits: 32}, {Op: ir.OpConst, Bits: 64}}
	seg.Variables = []ir.Variable{{Type: v, Declaration: 1, Initial: []int{0}}}
	seg.Step.End, seg.Step.Result = 3, 2
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierBaseline})
	s, err := NewStream(target, Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Segment(&seg); err != nil {
		t.Fatal(err)
	}
	if s.baseline.labelTarget(high) != 0 || s.baseline.labelTarget(0) != 0 {
		t.Fatal("lost entry aliases")
	}
	if _, err = s.Unit(); err != nil {
		t.Fatal(err)
	}
}

// labelChain lays out one segment per label, in the given order, each
// jumping to the next.
func labelChain(labels []int) []ir.Segment {
	segs := make([]ir.Segment, len(labels))
	for i, l := range labels {
		segs[i] = ir.Segment{Base: i, Labels: []ir.Label{ir.Label(l)}, Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64}}, Step: ir.ControlStep{Term: ir.TermJump, Start: i, End: i + 1}}
		if i+1 < len(labels) {
			segs[i].Step.To = labels[i+1]
		} else {
			segs[i].Step = ir.ControlStep{Term: ir.TermReturn, Start: i, End: i + 1, Result: i}
		}
	}
	return segs
}

// Large layouts bind labels far from ID order across many segments. Each
// table stays within twice the labels bound past the dense prefix, the
// overflow list drains once the gap can be filled, and its duplicates and
// holes are reported as for the dense table.
func checkLabelOverflowOrders(t *testing.T) {
	const n = 3*denseLabelPrefix + 5
	reverse, zig, blocks := make([]int, n), make([]int, n), make([]int, 0, n)
	for i := range n {
		reverse[i] = n - 1 - i
		zig[i] = i / 2
		if i%2 == 0 {
			zig[i] = n - 1 - i/2
		}
	}
	// Ascending runs in descending order turn the list's direction.
	for b := (n + 63) / 64; b > 0; b-- {
		for l := (b - 1) * 64; l < min(b*64, n); l++ {
			blocks = append(blocks, l)
		}
	}
	type config struct {
		tier       Tier
		check, ssa bool
	}
	configs := []config{{TierBaseline, false, false}, {TierBaseline, true, false}, {TierOptimized, false, false}, {TierOptimized, true, false}, {TierOptimized, false, true}}
	stream := func(t *testing.T, c config) *Stream {
		t.Helper()
		s, err := NewStream(mustTarget(t, TargetSpec{Architecture: "arm64", Tier: c.tier}), Func{ABI: abi.C, CheckSegments: c.check})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	run := func(t *testing.T, c config) {
		if c.ssa {
			WithSSAPipeline(t)
		}
		for name, order := range map[string][]int{"reverse": reverse, "zig": zig, "blocks": blocks} {
			s := stream(t, c)
			for i, seg := range labelChain(order) {
				if err := s.Segment(&seg); err != nil {
					t.Fatalf("%s %d: %v", name, i, err)
				}
				limit := denseLabelPrefix + 2*(i+1)
				if s.check != nil && len(s.check.binding) > limit || s.recorder != nil && len(s.recorder.bindings) > limit || s.baseline != nil && len(s.baseline.labelBlock) > limit {
					t.Fatalf("%s %d: label table past %d", name, i, limit)
				}
			}
			if s.check != nil && len(s.check.over.entries) != 0 || s.recorder != nil && len(s.recorder.over.entries) != 0 || s.baseline != nil && len(s.baseline.labelOver.entries) != 0 {
				t.Fatalf("%s: overflow list not drained", name)
			}
			if _, err := s.Unit(); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		// A repeated label after the list turns is still reported by the
		// Segment that repeats it.
		const f = 5 * denseLabelPrefix
		repeat := labelChain([]int{0, f, f + 2, f + 1, f + 2})
		s := stream(t, c)
		for i := range repeat {
			err := s.Segment(&repeat[i])
			if i < len(repeat)-1 && err != nil {
				t.Fatalf("before repeat: %v", err)
			}
			if i == len(repeat)-1 && (!errors.Is(err, ErrInvalidFunction) || !strings.Contains(err.Error(), fmt.Sprintf("label %d bound twice", f+2))) {
				t.Fatalf("repeat: %v", err)
			}
		}
		// While a far label waits in the list, a batch that covers it
		// still binds high labels there, so the repeat is found.
		batch := make([]ir.Label, f)
		for i := range batch {
			batch[i] = ir.Label(i + 1)
		}
		cover := labelChain([]int{0, f, 1})
		cover[2].Labels = batch
		s = stream(t, c)
		for i := range cover {
			err := s.Segment(&cover[i])
			if i < 2 && err != nil {
				t.Fatalf("before cover: %v", err)
			}
			if i == 2 && (!errors.Is(err, ErrInvalidFunction) || !strings.Contains(err.Error(), fmt.Sprintf("label %d bound twice", f))) {
				t.Fatalf("cover: %v", err)
			}
		}
		// Far labels that never drain: the engine looks them up in the
		// sorted list, and checked streams report the first hole.
		const g = 1 << 20
		for _, order := range [][]int{{0, g + 2, g + 1, g}, {0, g + 1, g + 3, g + 2}} {
			segs := labelChain(order)
			s := stream(t, c)
			for i := range segs {
				if err := s.Segment(&segs[i]); err != nil {
					t.Fatal(err)
				}
			}
			if e := s.baseline; e != nil {
				for b, l := range order {
					if got := e.labelTarget(int32(l)); got != int32(b) {
						t.Fatalf("%v: label %d in block %d, want %d", order, l, got, b)
					}
				}
				if e.labelTarget(g-1) != -1 || e.labelTarget(maxStreamLabel) != -1 {
					t.Fatalf("%v: unbound label found", order)
				}
			}
			_, err := s.Unit()
			if c.tier == TierBaseline && !c.check {
				if err != nil {
					t.Fatalf("%v: unchecked sparse chain: %v", order, err)
				}
			} else if !errors.Is(err, ErrInvalidFunction) || !strings.Contains(err.Error(), "label 1 is unbound") {
				t.Fatalf("%v: %v", order, err)
			}
		}
		// A hole that draining moves into the table.
		hole := slices.Delete(slices.Clone(reverse), 7, 8)
		segs := labelChain(hole)
		s = stream(t, c)
		for i := range segs {
			if err := s.Segment(&segs[i]); err != nil {
				t.Fatal(err)
			}
		}
		_, err := s.Unit()
		if c.tier == TierBaseline && !c.check {
			if err != nil {
				t.Fatalf("unchecked hole: %v", err)
			}
		} else if want := fmt.Sprintf("label %d is unbound", reverse[7]); !errors.Is(err, ErrInvalidFunction) || !strings.Contains(err.Error(), want) {
			t.Fatalf("hole: %v, want %q", err, want)
		}
	}
	for _, c := range configs {
		t.Run(fmt.Sprintf("tier=%v check=%v ssa=%v", c.tier, c.check, c.ssa), func(t *testing.T) { run(t, c) })
	}
}
