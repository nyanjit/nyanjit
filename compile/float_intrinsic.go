package compile

import (
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// floatIntrinsicTarget is a selection target with an instruction of its
// own for some scalar floating-point intrinsics: the rounding functions
// that have IEEE 754's roundToIntegral semantics (FFloor, FCeil, FTrunc,
// FRound, FRoundToEven) and FCopySign. For each one it answers, the math expansion
// (expandMathSource) and the legalizer leave the call whole, and selection
// gives it as a machine.SelectedFloatUnary, or for FCopySign a
// machine.SelectedFloatBinary, whose Arithmetic is ir.OpIntrinsic and whose
// Imm is the intrinsic's ID; its emitter must then have the instruction.
// Only WebAssembly answers today (wasmSelection); arm64's FRINTM, FRINTP,
// FRINTZ and FRINTN, and SSE4.1's ROUNDSD, could answer the rounding
// functions once their emitters have the forms.
type floatIntrinsicTarget interface {
	floatIntrinsic(id intrinsic.ID, bits uint8) bool
}

// nativeFloatIntrinsic reports whether target, a floatIntrinsicTarget or
// anything else (nil included), selects ins, a scalar intrinsic call of
// either format, whole.
func nativeFloatIntrinsic(target any, ins *ir.Instruction) bool {
	t, ok := target.(floatIntrinsicTarget)
	return ok && ins.Op == ir.OpIntrinsic && !ins.IsVector() && (ins.Bits == 32 || ins.Bits == 64) && t.floatIntrinsic(intrinsic.ID(ins.Imm), ins.Bits)
}

// floatIntrinsicArity is the operand count of a whole float intrinsic.
func floatIntrinsicArity(id intrinsic.ID) int {
	if id == intrinsic.FCopySign {
		return 2
	}
	return 1
}

// wholeIntrinsic keeps a call that selection takes whole
// (floatIntrinsicTarget), on the legalized lanes of its scalar operands.
func (l *vectorLegalizer) wholeIntrinsic(id int, ins ir.Instruction) error {
	if len(ins.Args) != floatIntrinsicArity(intrinsic.ID(ins.Imm)) {
		return ErrInvalidFunction
	}
	copy := ins.Clone()
	for k, x := range ins.Args {
		if len(l.values[x].lanes) != 1 {
			return ErrInvalidFunction
		}
		copy.Args[k] = l.values[x].lanes[0]
	}
	l.values[id] = legalizedValue{lanes: l.lane(l.emit(copy))}
	return nil
}
