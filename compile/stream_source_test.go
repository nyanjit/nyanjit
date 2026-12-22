package compile

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// Compare with eager recording, including noncanonical fields that the
// validator must still see when an engine refusal sends us to Seal.
func checkStreamSource(t *testing.T) {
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
