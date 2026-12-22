package compile

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineEncodeErrorClassification: an operand the encoder rejects for
// a validated program is a compiler bug, so it is not reported as a backend
// limit; other encoder failures and real limits keep their classes.
func TestBaselineEncodeErrorClassification(t *testing.T) {
	t.Run("retry", checkEncodingRetry)
	t.Run("stack retry", checkStackRetryClear)
	t.Run("sizing", checkSizingRetry)
	t.Run("sizing state", checkSizeErrorState)
	t.Run("late sizing", checkLateSizing)
	err := baselineEncodeError(fmt.Errorf("loong64 addi immediate 2048: %w", machine.ErrInvalidInstruction))
	if errors.Is(err, ErrBackendLimit) || errors.Is(err, ErrInvalidFunction) || errors.Is(err, ErrUnsupported) {
		t.Fatalf("invalid operand classified as a user-facing error: %v", err)
	}
	var limit *LimitError
	if errors.As(err, &limit) || !errors.Is(err, machine.ErrInvalidInstruction) {
		t.Fatalf("invalid operand error lost its cause or became a LimitError: %v", err)
	}
	limit = &LimitError{Kind: LimitBranchRange}
	if got := baselineEncodeError(limit); !errors.Is(got, ErrBackendLimit) || !errors.As(got, new(*LimitError)) {
		t.Fatalf("LimitError changed class: %v", got)
	}
	if got := baselineEncodeError(errors.New("other")); !errors.Is(got, ErrBackendLimit) {
		t.Fatalf("other encoder error lost ErrBackendLimit: %v", got)
	}
}

type rejectingARM64Encoder struct {
	arm64BaselineArch
	err error
}

func (a rejectingARM64Encoder) encode(*baselineEngine, baselineEncoder, []bPhys, int, []int32) (int, error) {
	return 0, a.err
}

func checkEncodingRetry(t *testing.T) {
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
	if optimizedSSA || target.resolved().ssa {
		t.Skip("shared engine disabled")
	}
	for _, cause := range []error{machine.ErrInvalidInstruction, machine.ErrUnsupportedOperation, &LimitError{Kind: LimitBranchRange}, ErrUnsupported} {
		s, err := NewStream(target, Func{})
		if err != nil {
			t.Fatal(err)
		}
		seg := ir.Segment{Code: []ir.Instruction{{Op: ir.OpConst, Bits: 64, Imm: 7}}, Step: ir.ControlStep{End: 1, Term: ir.TermReturn}}
		if err := s.Segment(&seg); err != nil {
			t.Fatal(err)
		}
		s.baseline.arch = rejectingARM64Encoder{err: cause}
		u, err := s.Unit()
		if allocationCheckEnabled && (cause == machine.ErrInvalidInstruction || cause == machine.ErrUnsupportedOperation) {
			if u != nil || !errors.Is(err, cause) {
				t.Errorf("lost encoder failure %v: %v", cause, err)
			}
		} else if err != nil || u == nil {
			t.Errorf("retry after %v: %v", cause, err)
		}
	}
}

func checkStackRetryClear(t *testing.T) {
	target := mustTarget(t, TargetSpec{Architecture: "amd64", Tier: TierOptimized, CPU: abi.CPUProfile{Extensions: []string{"avx"}}})
	f := Func{ABI: abi.C, Context: ContextNative, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, op := range []ir.Opcode{ir.OpVZeroUpper, ir.OpVZeroAll} {
		p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: 1024, Align: 8}}, Instructions: []ir.Instruction{{Op: op}, {Op: ir.OpConst, Bits: 64, Imm: 7}}, Result: 1}
		u, err := Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		if u.baseline == nil || !u.baseline.exceedsGoroutineStack(f) {
			t.Fatalf("%v: expected oversized shared-engine frame", op)
		}
	}
}

func checkSizingRetry(t *testing.T) {
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
	e, err := newBaselineEngine(target.resolved(), Func{})
	if err != nil {
		t.Fatal(err)
	}
	defer e.recycle()
	p := bPhys{k: pkOp, sub: uint8(ir.OpSignExtend), w: 64, imm: 0}
	e.arch.size(e, &p)
	if e.emit.sizeErr == nil {
		t.Fatal("invalid sign extension was not rejected")
	}
	_, err = e.finish()
	if !errors.Is(err, machine.ErrInvalidInstruction) || errors.Is(err, ErrBackendLimit) {
		t.Fatalf("lost invalid instruction classification: %v", err)
	}
	if baselineCheckFailure(err) != allocationCheckEnabled {
		t.Fatalf("sizing failure: %v", err)
	}
}

func checkSizeErrorState(t *testing.T) {
	var e baselineEngine
	for _, cause := range []error{ErrUnsupported, &LimitError{Kind: LimitBranchRange}, ErrInvalidFunction} {
		e.emit.recordSizeError(cause, nil)
		if err := e.emit.takeSizeError("an operation"); baselineCheckFailure(err) || !errors.Is(err, ErrBackendLimit) {
			t.Errorf("unexpected size refusal: %v", err)
		}
	}
	// A pending limit and a direct refusal must not mask a sticky rejection.
	e.emit.recordSizeError(&LimitError{Kind: LimitBranchRange}, nil)
	e.emit.recordSizeError(ErrUnsupported, machine.ErrInvalidInstruction)
	if err := e.emit.takeSizeError("an operation"); !errors.Is(err, machine.ErrInvalidInstruction) || errors.Is(err, ErrBackendLimit) || baselineCheckFailure(err) != allocationCheckEnabled {
		t.Errorf("sticky rejection after limit: %v", err)
	}
	// The direct machine error takes precedence over a simultaneous sticky
	// error and remains the first rejection across subsequent trials.
	e.emit.recordSizeError(machine.ErrUnsupportedOperation, machine.ErrInvalidInstruction)
	e.emit.recordSizeError(nil, machine.ErrInvalidInstruction)
	e.emit.recordSizeError(ErrUnsupported, nil)
	err := e.emit.takeSizeError("an operation")
	if !errors.Is(err, machine.ErrUnsupportedOperation) || !errors.Is(err, ErrBackendLimit) || baselineCheckFailure(err) != allocationCheckEnabled || e.emit.sizeErr != nil {
		t.Errorf("direct rejection: %v", err)
	}
	e.emit.recordSizeError(nil, machine.ErrInvalidInstruction)
	e.reset()
	if e.emit.sizeErr != nil {
		t.Fatal("pooled engine retained a sizing failure")
	}
}

// Fail only the epilogue sizing pass. Its four-byte placeholder matches
// RET, so the final encoded length alone cannot detect the failure.
type lateSizingArch struct {
	arm64BaselineArch
	rejected, encoded, resizedFrame bool
}

func (a *lateSizingArch) size(e *baselineEngine, p *bPhys) int {
	if a.rejected && p.k == pkReturnAddress {
		a.resizedFrame = true
	}
	if p.k == pkRet {
		a.rejected = true
		return a.arm64BaselineArch.size(e, &bPhys{k: pkOp, sub: uint8(ir.OpSignExtend), w: 64, imm: 0})
	}
	return a.arm64BaselineArch.size(e, p)
}

func (a *lateSizingArch) encode(e *baselineEngine, enc baselineEncoder, ps []bPhys, pc int, labels []int32) (int, error) {
	a.encoded = true
	return a.arm64BaselineArch.encode(e, enc, ps, pc, labels)
}

func checkLateSizing(t *testing.T) {
	for _, op := range []ir.Opcode{ir.OpConst, ir.OpReturnAddress} {
		t.Run(op.String(), func(t *testing.T) { checkLateSizingOp(t, op) })
	}
}

// Only the Stream's engine is faulty. Ordinary optimized compilation
// retries through Lower with a fresh engine. This does not require SSA,
// which cannot lower frame values such as OpReturnAddress.
func checkLateSizingOp(t *testing.T, op ir.Opcode) {
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: tier})
		if tier == TierOptimized && (optimizedSSA || target.resolved().ssa) {
			continue
		}
		s, err := NewStream(target, Func{})
		if err != nil {
			t.Fatal(err)
		}
		seg := ir.Segment{Code: []ir.Instruction{{Op: op, Bits: 64}}, Step: ir.ControlStep{End: 1, Term: ir.TermReturn}}
		if err := s.Segment(&seg); err != nil {
			t.Fatal(err)
		}
		a := new(lateSizingArch)
		s.baseline.arch = a
		u, err := s.Unit()
		switch {
		case a.resizedFrame:
			t.Errorf("tier %v: epilogue error reached frame-value sizing", tier)
		case a.encoded:
			t.Errorf("tier %v encoded after a sizing failure", tier)
		case !a.rejected:
			t.Fatal("did not size the epilogue")
		case tier == TierBaseline || allocationCheckEnabled:
			if u != nil || baselineCheckFailure(err) != allocationCheckEnabled || !errors.Is(err, machine.ErrInvalidInstruction) || errors.Is(err, ErrBackendLimit) {
				t.Errorf("tier %v: lost sizing rejection: %v", tier, err)
			}
		case u == nil || err != nil:
			t.Errorf("optimized retry failed: %v", err)
		}
	}
}
