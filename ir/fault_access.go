package ir

// Faulting accesses (§4.13): a TermAccess step ends its segment with a load,
// store or atomic operation, its last instruction, and has two edges: To, taken when the
// access completes, and Other, the fault edge, taken when the access faults
// and the program's signal handler resumes the function at the access's
// fault target. OpFaultAddress, the first instruction of a block that only
// fault edges enter, reads the fault address that handler passed.

// faultingAccess reports whether o may end a TermAccess segment: a plain
// load or store, scalar or vector, or an atomic operation. OpFence and
// OpStorePointer may not.
func faultingAccess(o Opcode) bool {
	switch o {
	case OpLoad8, OpLoad16, OpLoad32, OpLoad64, OpStore8, OpStore16, OpStore32, OpStore64, OpVLoad, OpVStore,
		OpAtomicLoad, OpAtomicStore, OpAtomicAdd, OpAtomicAnd, OpAtomicOr, OpAtomicXor, OpAtomicSwap, OpAtomicCompareSwap:
		return true
	}
	return false
}

// validateAccessStep checks the TermAccess rules of step that need no other
// step: a nonempty segment that ends with a faulting access, a fault target
// in range, and no OtherArgs operand that is the access's value.
func validateAccessStep(spec *Program, stepIndex int, step *ControlStep) error {
	if step.End <= step.Start || !faultingAccess(spec.Instructions[step.End-1].Op) {
		return invalidRule("step %d: an access step's segment must end with a load, store or atomic operation", stepIndex)
	}
	if step.Other < 0 || step.Other >= len(spec.Control.Labels) {
		return invalidRule("step %d: fault target %d out of range", stepIndex, step.Other)
	}
	for _, id := range step.OtherArgs {
		if id == step.End-1 {
			return invalidRule("step %d: the access's value is not defined on its fault edge", stepIndex)
		}
	}
	return nil
}

// validateFaultAddress checks OpFaultAddress at index of the segment
// [start, end): a native-width, 32-bit or 64-bit value that only
// OpLabelParams precede in the segment.
func validateFaultAddress(ins *Instruction, index, start int, ops []Instruction) error {
	if width := instructionWidth(ins); !addressWidth(width) {
		return invalidAt(ops, index, "OpFaultAddress needs the pointer width, native, 32 or 64 bits, not %d", width)
	}
	for k := start; k < index; k++ {
		if ops[k].Op != OpLabelParam {
			return invalidAt(ops, index, "OpFaultAddress must be its block's first instruction after its label parameters")
		}
	}
	return nil
}

// validateFaultEdges checks the rules of a program's faulting accesses
// that need the whole graph, given each label's block and each block's
// incoming edge count: each access step's continuation has no other
// incoming edge, differs from its fault block and is not the entry; each
// OpFaultAddress comes first in its block after its label parameters, in a
// block that only fault edges enter. It returns each access's value's
// definition block, its continuation's, for the dominance rule.
func validateFaultEdges(spec *Program, blockOf, incoming []int) (map[int]int, error) {
	control := spec.Control
	accessTo := map[int]int{}
	faults := make([]int, len(incoming))
	for stepIndex := range control.Steps {
		step := &control.Steps[stepIndex]
		if step.IsLabel || step.Term != TermAccess {
			continue
		}
		if to := blockOf[step.To]; incoming[to] != 1 || step.To == step.Other || to == 0 {
			return nil, invalidRule("step %d: an access step's continuation label %d must have no other incoming edge and not be the entry", stepIndex, step.To)
		}
		accessTo[step.End-1] = blockOf[step.To]
		faults[blockOf[step.Other]]++
	}
	block := -1
	for stepIndex := range control.Steps {
		step := &control.Steps[stepIndex]
		if step.IsLabel {
			continue
		}
		block++
		for index := step.Start; index < step.End; index++ {
			ins := &spec.Instructions[index]
			if ins.Op != OpFaultAddress {
				continue
			}
			if err := validateFaultAddress(ins, index, step.Start, spec.Instructions); err != nil {
				return nil, err
			}
			// OpFaultAddress reads the register the resuming signal
			// handler wrote, which only fault edges define.
			if block == 0 || incoming[block] != faults[block] {
				return nil, invalidRule("block %d reads OpFaultAddress but an edge other than a fault edge, or the function entry, enters it", block)
			}
		}
	}
	return accessTo, nil
}
