package ir

// validateTailCall checks a TermTailCall step's call operands: a native,
// 32-bit or 64-bit scalar target and scalar arguments of at most 64 bits or
// native, as OpCallC takes them. The step's Args are already known to be available values.
func validateTailCall(spec *Program, stepIndex int, step ControlStep) error {
	target := spec.Instructions[step.Args[0]].ValueType()
	if target.Kind != ScalarKind || !addressWidth(target.LaneBits) {
		return invalidRule("step %d: tail call target %d must be a 32-bit, 64-bit or native scalar", stepIndex, step.Args[0])
	}
	for _, id := range step.Args[1:] {
		if t := spec.Instructions[id].ValueType(); !integerScalar(t) {
			return invalidRule("step %d: tail call argument %d must be a scalar of at most 64 bits or native", stepIndex, id)
		}
	}
	return nil
}
