package ir

// Checkpoints: OpCheckpoint and OpCheckpointStart fill a resume record, and
// TermResume resumes one. Every operand is a scalar of the native width,
// which the IR, being target-independent, checks as one width of 32 or 64
// bits shared by all of them; lowering checks it against the target. The key
// is a secret the program supplies at run time, so it is never a
// compile-time constant: neither a number nor a symbol address.

// validateCheckpoint checks OpCheckpoint (A the record, B the key, a value
// of their width) and OpCheckpointStart (Args the record, the stack top, the
// entry and the key, and no value).
func validateCheckpoint(ins *Instruction, index int, ops []Instruction) error {
	operands := [2]int{ins.A, ins.B}
	ids := operands[:]
	width := instructionWidth(ins)
	if ins.Op == OpCheckpointStart {
		if ins.Bits != 0 || ins.Type != (Type{}) {
			return invalidAt(ops, index, "CheckpointStart has no width or type")
		}
		if len(ins.Args) != 4 {
			return invalidAt(ops, index, "CheckpointStart takes a record, a stack top, an entry and a key, not %d operands", len(ins.Args))
		}
		ids = ins.Args
		if ins.Args[0] >= 0 && ins.Args[0] < index {
			width = instructionWidth(&ops[ins.Args[0]])
		}
	}
	if width != 32 && width != 64 {
		return invalidAt(ops, index, "%v needs the native width, 32 or 64 bits, not %d", ins.Op, width)
	}
	for _, id := range ids {
		if id < 0 || id >= index || !variableValue(ops[id]) {
			return invalidAt(ops, index, "%v operand %d is not a preceding value", ins.Op, id)
		}
		if t := ops[id].ValueType(); t.Kind != ScalarKind || t.LaneBits != width {
			return invalidAt(ops, index, "%v operand %d must be a %d-bit scalar, as every operand", ins.Op, id, width)
		}
	}
	if key := ids[len(ids)-1]; ops[key].Op == OpConst {
		return invalidAt(ops, index, "%v key %d is a compile-time constant", ins.Op, key)
	}
	return nil
}

// validateResume checks a TermResume step's operands: the record, the value
// and the key, scalars of one native width (32 or 64 bits), and a key that is
// not a compile-time constant. controlStepFieldRule checked their count.
func validateResume(spec *Program, stepIndex int, step ControlStep) error {
	width := spec.Instructions[step.Args[0]].ValueType().LaneBits
	if width != 32 && width != 64 {
		return invalidRule("step %d: resume record %d must be a 32- or 64-bit scalar", stepIndex, step.Args[0])
	}
	for _, id := range step.Args {
		if t := spec.Instructions[id].ValueType(); t.Kind != ScalarKind || t.LaneBits != width {
			return invalidRule("step %d: resume operand %d must be a %d-bit scalar, as the record", stepIndex, id, width)
		}
	}
	if key := step.Args[2]; spec.Instructions[key].Op == OpConst {
		return invalidAt(spec.Instructions, key, "step %d: resume key is a compile-time constant", stepIndex)
	}
	return nil
}
