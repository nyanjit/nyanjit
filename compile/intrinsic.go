package compile

import (
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

const intrinsicOpcode = ir.OpIntrinsic

const checkOpcodeEnd = ir.OpVZeroAll + 1

func validIntrinsic(i *ir.Instruction, input func(int) ir.Type) bool {
	if len(i.Args) > 3 {
		return false
	}
	var types [3]ir.Type
	for k, id := range i.Args {
		types[k] = input(id)
	}
	t, ok := intrinsic.ID(i.Imm).Result(types[:len(i.Args)]...)
	return ok && i.Bits == t.LaneBits && i.ValueType() == t
}

// carrylessSelector decodes only the four complete IDs. A truncated ID
// could turn an unknown function into a valid hardware instruction.
func carrylessSelector(i *ir.Instruction) (uint64, bool) {
	selector := i.Imm - uint64(intrinsic.VCarrylessMul(0, 0))
	return selector, i.Op == ir.OpIntrinsic && selector < 4
}

func isCRC(i *ir.Instruction) bool {
	return i.Op == ir.OpIntrinsic && intrinsic.ID(i.Imm) == intrinsic.CRC32C
}

// isAES reports an AES round step, which has no portable expansion.
func isAES(i *ir.Instruction) bool {
	id := intrinsic.ID(i.Imm)
	return i.Op == ir.OpIntrinsic && id >= intrinsic.AESE && id <= intrinsic.AESIMC
}

func hasCRC(p *ir.Program) bool {
	for j := range p.Instructions {
		if isCRC(&p.Instructions[j]) {
			return true
		}
	}
	return false
}
