package ir

// Frame values: OpReturnAddress and OpFrameAddress take no operands and
// produce a scalar of the target's pointer width: native, or 32 or 64 bits,
// which lowering checks against the target.

// validateFrameValue checks OpReturnAddress and OpFrameAddress.
func validateFrameValue(ins *Instruction, index int, ops []Instruction) error {
	if width := instructionWidth(ins); !addressWidth(width) {
		return invalidAt(ops, index, "%v needs the pointer width, native, 32 or 64 bits, not %d", ins.Op, width)
	}
	return nil
}
