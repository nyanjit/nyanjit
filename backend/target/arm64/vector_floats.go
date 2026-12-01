package arm64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// Float lanes (FORMS batch B): binary32 (.4S) or binary64 (.2D) lanes by
// Bits, one instruction each. FMIN and FMAX are the IEEE 754-2019 minimum
// and maximum; FCVTZS and FCVTZU saturate and give 0 for NaN, which is
// ConversionSaturate, so both conversion semantics take them.

// floatLaneWord maps a float lane operation to its .4S word (sz, bit 22,
// selects .2D) and mnemonic, and reports whether it is unary.
func floatLaneWord(o op.Opcode) (uint32, string, bool, bool) {
	switch o {
	case op.OpFAdd:
		return 0x4e20d400, "fadd", false, true
	case op.OpFSub:
		return 0x4ea0d400, "fsub", false, true
	case op.OpFMul:
		return 0x6e20dc00, "fmul", false, true
	case op.OpFDiv:
		return 0x6e20fc00, "fdiv", false, true
	case op.OpFMin:
		return 0x4ea0f400, "fmin", false, true
	case op.OpFMax:
		return 0x4e20f400, "fmax", false, true
	case op.OpFSqrt:
		return 0x6ea1f800, "fsqrt", true, true
	case op.OpFFromSigned:
		return 0x4e21d800, "scvtf", true, true
	case op.OpFFromUnsigned:
		return 0x6e21d800, "ucvtf", true, true
	case op.OpFToSigned:
		return 0x4ea1b800, "fcvtzs", true, true
	case op.OpFToUnsigned:
		return 0x6ea1b800, "fcvtzu", true, true
	}
	return 0, "", false, false
}

// floatLanePlan appends float lane operation ins (A = B op C, or op B).
func floatLanePlan(plan *concretePlan, ins machine.Instruction, text bool) error {
	word, name, unary, ok := floatLaneWord(ins.Arithmetic)
	if !ok || ins.Bits != 32 && ins.Bits != 64 {
		return machine.ErrUnsupportedOperation
	}
	arrangement, sz := "4S", uint32(0)
	if ins.Bits == 64 {
		arrangement, sz = "2D", 1
	}
	v := func(n uint32) string { return registerName(vq, n, 0) }
	a, b, c := uint32(backend.VectorNumber(ins.A)), uint32(backend.VectorNumber(ins.B)), uint32(backend.VectorNumber(ins.C))
	if unary {
		plan.parts[plan.n].word = word | sz<<22 | b<<5 | a
		if text {
			plan.parts[plan.n].text = name + " " + v(a) + "." + arrangement + ", " + v(b) + "." + arrangement
		}
	} else {
		plan.parts[plan.n].word = word | sz<<22 | c<<16 | b<<5 | a
		if text {
			plan.parts[plan.n].text = name + " " + v(a) + "." + arrangement + ", " + v(b) + "." + arrangement + ", " + v(c) + "." + arrangement
		}
	}
	plan.n++
	return nil
}
