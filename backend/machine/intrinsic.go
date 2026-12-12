//go:build nyanjit_crypto

package machine

// OpIntrinsic identifies an inline intrinsic. Imm holds its intrinsic.ID.
const OpIntrinsic Opcode = OpCallSymbol + 1
const opcodeEnd = OpIntrinsic + 1
