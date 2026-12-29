package compile

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// Runtime, frame-pointer, workspace and instruction-expansion registers remain
// reserved. Preserved registers are added only when volatile capacity runs out.
func preservedAllocatable(t machineTarget) []physReg { return cachedPreservedRegisters(t) }
func buildPreservedAllocatable(t machineTarget) []physReg {
	var registers []physReg
	switch t.Architecture() {
	case "amd64":
		registers = []physReg{3, 12, 13, 15}
		if t.ABIFlavor() == abi.C && !t.managedFrames() {
			registers = append(registers, 5)
		}
	case "386":
		// EBX, ESI and EDI. A 386 frame saves them with EBP on entry, so its
		// policy allocates them already; without a frame they are added here
		// and saved individually. EBP stays the workspace base.
		registers = []physReg{3, 6, 7}
	case "arm64":
		for r := physReg(19); r <= 27; r++ {
			registers = append(registers, r)
		}
	case "loong64":
		registers = []physReg{24, 25, 26, 27, 28, 31}
	case "riscv64":
		for r := physReg(18); r <= 26; r++ {
			registers = append(registers, r)
		}
	case "ppc64le":
		for r := physReg(14); r <= 28; r++ {
			registers = append(registers, r)
		}
		registers = append(registers, 31)
	}
	var present [256]bool
	var availableScanBuffer [64]physReg
	for _, r := range t.Registers().AppendTo(availableScanBuffer[:0]) {
		present[r] = true
	}
	if r, ok := asyncWithheldRegister(t); ok {
		present[r] = true
	}
	out := []physReg{}
	for _, r := range registers {
		if !present[r] {
			out = append(out, r)
		}
	}
	return out
}
func planAllocatedPreservation(t machineTarget, e machineEmitter, written *registerWrites) {
	physical := e.(*physicalEmitter)
	for _, r := range preservedWrites(t, written) {
		if backend.IsVectorRegister(r) {
			if n := physReg(backend.VectorNumber(r)); !slices.Contains(physical.entryFloatSaves, n) {
				physical.entryFloatSaves = append(physical.entryFloatSaves, n)
			}
		} else if !slices.Contains(physical.allocatedSaves, r) {
			physical.allocatedSaves = append(physical.allocatedSaves, r)
		}
	}
}

// unsavedPreservedWrites returns the registers in written that the C ABI
// requires the callee to preserve but e does not save.
func unsavedPreservedWrites(t machineTarget, e machineEmitter, written *registerWrites) []physReg {
	physical := e.(*physicalEmitter)
	var missing []physReg
	for _, r := range preservedWrites(t, written) {
		saved := slices.Contains(physical.allocatedSaves, r)
		if backend.IsVectorRegister(r) {
			saved = slices.Contains(physical.entryFloatSaves, physReg(backend.VectorNumber(r)))
		}
		if !saved {
			missing = append(missing, r)
		}
	}
	return missing
}

// preservedWrites returns the registers in written that a C callee must
// preserve and that its frame saves: the allocatable ones, and the
// floating-point registers of the C convention's preserved set, which only
// a call whose effect clobbers them marks written. A call's effect may not
// clobber the general registers outside these banks (reservedClobbers).
func preservedWrites(t machineTarget, written *registerWrites) []physReg {
	if t.ABIFlavor() != abi.C || t.Architecture() == "ebpf" {
		// An eBPF VM restores r6-r9 for the caller itself, so a function
		// saves none of them.
		return nil
	}
	effect, err := cachedCall(t.Architecture(), abi.FunctionCall, abi.C, 0, nil, 0)
	if err != nil {
		return nil
	}
	var out []physReg
	var registerBuffer [64]physReg
	banks := [2][]physReg{t.Registers().AppendTo(registerBuffer[:0]), preservedAllocatable(t)}
	if t.Architecture() == "386" {
		// The 386 frame prologue saves every preserved register its policy
		// allocates; only the added ones need their own saves.
		banks[0] = nil
	}
	for _, bank := range banks {
		for _, r := range bank {
			if written[r] && !slices.Contains(effect.ClobberedRegisters, t.RegisterName(r)) {
				out = append(out, r)
			}
		}
	}
	for n := range uint8(32) {
		r := backend.VectorRegister(n)
		if written[r] && !slices.Contains(effect.ClobberedFPRegisters, t.RegisterName(r)) {
			out = append(out, r)
		}
	}
	return out
}
func allocationRegisters(t machineTarget, p *machine.HomePlan, stack ...abi.StackPractice) []physReg {
	return cachedAllocationRegisters(t, p, stack...)
}
func buildAllocationRegisters(t machineTarget, p *machine.HomePlan, stack ...abi.StackPractice) []physReg {
	out := t.Registers().AppendTo(nil)
	if p != nil {
		out = append(out, p.AdditionalRegisters...)
	}
	if len(stack) > 0 && stack[0] == abi.StackNoUse {
		available := out[:0]
		for _, r := range out {
			if r != t.WorkspaceRegister() {
				available = append(available, r)
			}
		}
		out = available
	}
	return out
}

// savedOnFirstUse returns regalloc.Config.Preserved for the added preserved
// registers: those a C entry must save before it writes them. A managed C
// entry saves them all regardless.
func savedOnFirstUse(t machineTarget, e machineEmitter, added []physReg) backend.RegisterSet {
	if t.ABIFlavor() != abi.C {
		return backend.RegisterSet{}
	}
	var buffer [64]physReg // the set copies the list
	list := buffer[:0]
	for _, r := range added {
		if !slices.Contains(e.(*physicalEmitter).entrySaves, r) {
			list = append(list, r)
		}
	}
	return backend.NewRegisterSet(list...)
}
