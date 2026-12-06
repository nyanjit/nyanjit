package ir

// Frame values: OpReturnAddress and OpFrameAddress take no operands and
// produce a scalar of the native width, which the IR, being
// target-independent, checks as 32 or 64 bits; lowering checks it against
// the target.

// validateFrameValue checks OpReturnAddress and OpFrameAddress.
func validateFrameValue(ins *Instruction, index int, ops []Instruction) error {
	if width := instructionWidth(ins); width != 32 && width != 64 {
		return invalidAt(ops, index, "%v needs the native width, 32 or 64 bits, not %d", ins.Op, width)
	}
	return nil
}
