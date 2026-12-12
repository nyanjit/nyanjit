package op

// OpIntrinsic identifies an inline intrinsic. Imm holds its intrinsic.ID.
const OpIntrinsic Opcode = OpFaultAddress + 1
const opcodeEnd = OpIntrinsic + 1

func isIntrinsic(o Opcode) bool { return o == OpIntrinsic }
