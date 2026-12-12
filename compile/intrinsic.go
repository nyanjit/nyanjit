package compile

import (
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

const intrinsicOpcode = ir.OpIntrinsic

const checkOpcodeEnd = ir.OpIntrinsic + 1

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
