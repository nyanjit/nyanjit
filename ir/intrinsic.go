package ir

import (
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/op"
)

// OpIntrinsic applies the intrinsic ID in Imm to the ordered inputs in Args.
const OpIntrinsic = op.OpIntrinsic

// Ordered AVX register clears preserve logical values across the operation.
const (
	OpVZeroUpper = op.OpVZeroUpper
	OpVZeroAll   = op.OpVZeroAll
)
const opcodeEnd = OpVZeroAll + 1

func validIntrinsic(i *Instruction, input func(int) Type) bool {
	if len(i.Args) > 3 {
		return false
	}
	var types [3]Type
	for k, id := range i.Args {
		types[k] = input(id)
	}
	t, ok := intrinsic.ID(i.Imm).Result(types[:len(i.Args)]...)
	return ok && i.Bits == t.LaneBits && i.ValueType() == t
}

func isIntrinsic(o Opcode) bool { return o == OpIntrinsic }
