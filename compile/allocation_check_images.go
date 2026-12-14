//go:build nyanjit_alloc_check

package compile

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// A set bit means that some path carries a raw integer or binary64
// image here. A clear bit includes unknown ABI inputs. Only diagnose a
// conflicting image when an instruction consumes a native binary32 value.
// Registers come first, followed by the frame's spill slots.
type nonSingleImages []bool

const imageSlotBase = 256

func singleInputs(p physicalInsn) int {
	switch p.Op {
	case machine.OpFloatToInt:
		if p.Disp == 32 {
			return 1
		}
	case machine.OpFloatUnary:
		if p.Arithmetic == ir.OpFConvert {
			if p.Bits == 64 {
				return 1
			}
		} else if p.Bits == 32 {
			return 1
		}
	case machine.OpFloatMove, machine.OpFloatBits:
		if p.Bits == 32 {
			return 1
		}
	case machine.OpFloatBinary, machine.OpFloatCompare:
		if p.Bits == 32 {
			return 2
		}
	case machine.OpFloatFMA:
		if p.Bits == 32 {
			return 3
		}
	}
	return 0
}

func (s nonSingleImages) step(o *allocationFrameOp, loong bool) physReg {
	p := &o.ins
	inputs := [3]physReg{p.B, p.C, p.D}
	for _, r := range inputs[:singleInputs(*p)] {
		if backend.IsVectorRegister(r) && s[r] {
			return r
		}
	}
	slot := imageSlotBase + p.Slot
	switch p.Op {
	case machine.OpMove, machine.OpVectorMove:
		s[p.A] = s[p.B]
	case machine.OpFloatMove:
		if p.Bits == 32 {
			s[p.A] = !backend.IsVectorRegister(p.A)
		} else {
			s[p.A] = s[p.B]
		}
	case machine.OpSpill, machine.OpFloatSpill, machine.OpVectorSpill, machine.OpSaveCFloat, machine.OpSaveCVector:
		for k := range o.words {
			if p.Slot >= 0 && slot+k < len(s) {
				s[slot+k] = s[p.A]
			}
		}
	case machine.OpReload, machine.OpFloatReload, machine.OpVectorReload, machine.OpRestoreCFloat, machine.OpRestoreCVector:
		s[p.A] = !o.incoming && p.Slot >= 0 && slot < len(s) && s[slot]
		if loong && p.Op == machine.OpFloatReload && p.Bits == 32 {
			s[p.A] = false
		}
	case machine.OpFloatUnary, machine.OpFloatBinary, machine.OpFloatBits, machine.OpFloatFMA, machine.OpIntToFloat, machine.OpLiteralLoad, machine.OpLoad32, machine.OpLoad64, machine.OpLoadAddress, machine.OpLoadOffset:
		single := p.Bits == 32 || p.Op == machine.OpLoad32
		s[p.A] = !backend.IsVectorRegister(p.A) || !single
	default:
		if frameDefines(*p) {
			s[p.A] = !backend.IsVectorRegister(p.A)
		}
	}
	return backend.NoRegister
}
