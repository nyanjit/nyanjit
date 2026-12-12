package op

// OpIntrinsic identifies an inline intrinsic. Imm holds its intrinsic.ID.
const OpIntrinsic Opcode = OpFaultAddress + 1

// Ordered amd64 AVX register clears have no value or operands.
const (
	OpVZeroUpper Opcode = OpIntrinsic + 1 + iota
	OpVZeroAll
)
const opcodeEnd = OpVZeroAll + 1

func isIntrinsic(o Opcode) bool { return o == OpIntrinsic }
