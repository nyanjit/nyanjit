//go:build !nyanjit_alloc_check

package compile

import (
	"github.com/nyanjit/nyanjit/backend/regalloc"
)

const allocationCheckEnabled = false

type allocationChecker struct{}

func checkLoopConstantEdge(machineTarget, *physicalEmitter, *loopConstantHomes, *loopConstantHomes, int) error {
	return nil
}

func newAllocationChecker(machineProgram, machineTarget, *physicalEmitter, *regalloc.Residency) *allocationChecker {
	return nil
}
func (*allocationChecker) step(int, machineInstruction, int, int) error { return nil }
func (*allocationChecker) end(int, int) error                           { return nil }

func (*allocationChecker) operands([]int, []physReg, bool) error { return nil }

type allocationMoverCheck struct{}

func (*allocationMoverCheck) bindChecker(*allocationChecker) {}
func (*allocationMoverCheck) checkGroup(int, regalloc.Group) {}

type allocationEdgeChecker struct{}

func newAllocationEdgeChecker(machineTarget, *physicalEmitter, []int, map[int]exportLocation, map[int]int, []int, []int, []uint8) *allocationEdgeChecker {
	return nil
}
func (*allocationEdgeChecker) end() error     { return nil }
func (*allocationEdgeChecker) catchUp() error { return nil }
func (*allocationEdgeChecker) skip()          {}

func (*allocationChecker) cycle(int, int, int, bool)               {}
func (*allocationChecker) cycleCandidate(physReg, int, bool, bool) {}

func checkAllocationUnit(*Unit) error                                  { return nil }
func checkBaselineAllocationFrame(*baselineEngine, []bPhys, int) error { return nil }

func allocationCheckFailure(error) bool { return false }

func checkBlockEntries(*Emitter, machineTarget) error { return nil }

func (*allocationChecker) allocationResult(err error) error { return err }
func (*allocationChecker) recordedError() error             { return nil }

func (*allocationChecker) defined(int, regalloc.Group) {}
func (*allocationChecker) beginResult()                {}

type allocationSnapshot struct{}
type allocationProgramCheck struct{}

func (*physicalProgram) attachAllocationSnapshot(*allocationChecker)   {}
func (allocationProgramCheck) allocationSnapshot() *allocationSnapshot { return nil }
func newAllocationEdgeCheckerFromSnapshot(t machineTarget, e *physicalEmitter, ids []int, homes map[int]exportLocation, slots map[int]int, registers, destSlots []int, words []uint8, snapshot *allocationSnapshot) *allocationEdgeChecker {
	return nil
}

func (*allocationChecker) aliasSource(int, regalloc.Group) {}

func (*allocationMoverCheck) beginTransfer() int                     { return -1 }
func (*allocationMoverCheck) checkTransfer(int, regalloc.Group, int) {}
func (*allocationMoverCheck) checkSpill(int, int, int)               {}

type allocationCallSummary struct{}

func (allocationProgramCheck) allocationCalls() []allocationCallSummary { return nil }
func (*physicalProgram) setAllocationCalls([]allocationCallSummary)     {}
func allocationCallOp(physicalInsn) bool                                { return false }

type allocationBaselineCheck struct{}

func (*baselineEngine) resetAllocationContracts()                   {}
func (*baselineEngine) allocationRecord(uint32)                     {}
func (*baselineEngine) recordAllocationContract(bPhys)              {}
func (*baselineEngine) checkFaultEdge(int32, []bPhys, uint64) error { return nil }

func (*allocationEdgeChecker) checkEntry(*allocationSnapshot) {}

func checkPairExit([]physicalInsn, physReg, physReg, physReg, physReg, int, int) error { return nil }

type onlineImageCheck struct{}

func (*onlineSetup) checkExtract(int, int, physReg, physReg) {}
func (*onlineSetup) imageError() error                       { return nil }

func (*physicalProgram) checkOnlineCalls(machineTarget, *machineProgram) error { return nil }

func (*baselineEngine) checkSkippedLoopPadding([]bPhys) error { return nil }
