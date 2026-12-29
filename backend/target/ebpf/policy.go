package ebpf

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Policy describes eBPF to instruction selection and register allocation.
// r0-r8 are allocated; r9 is the expansions' scratch register and r10 the
// frame pointer. Arguments are in r1-r5 and the result in r0; the VM keeps
// r6-r9 and r10 for the caller across a call.
type Policy struct {
	flavor abi.Flavor
	stack  abi.StackPractice
}

// NewPolicy returns the policy for a function of flavor on stack.
func NewPolicy(f abi.Flavor, s abi.StackPractice) Policy { return Policy{flavor: f, stack: s} }

var registerNames = func() (names [256]string) {
	for r := range 11 {
		names[r] = fmt.Sprintf("R%d", r)
	}
	return
}()

var (
	physicalRegisters = backend.NewNamedRegisterSet(&registerNames, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10)
	// The allocator's order: the caller-saved registers first, then the
	// ones the VM keeps across calls.
	policyRegisters = backend.NewNamedRegisterSet(&registerNames, 1, 2, 3, 4, 5, 0, 6, 7, 8)
)

func (Policy) Architecture() string    { return "ebpf" }
func (p Policy) ABIFlavor() abi.Flavor { return p.flavor }
func (Policy) RegisterBits() uint8     { return 64 }
func (Policy) GoCallMaxArguments() int { return 0 }
func (Policy) SupportsOrdinalSP() bool { return false }

// PhysicalRegisters returns an immutable value.
func (Policy) PhysicalRegisters() backend.RegisterSet { return physicalRegisters }

// Registers returns the allocatable registers, an immutable value.
func (Policy) Registers() backend.RegisterSet { return policyRegisters }

// ParamRegister returns r1-r5 for the first five integer parameters.
func (Policy) ParamRegister(index int) (backend.Register, bool) {
	if index < 0 || index >= 5 {
		return 0, false
	}
	return r1 + backend.Register(index), true
}

func (Policy) ResultRegister() backend.Register  { return r0 }
func (Policy) ScratchRegister() backend.Register { return scratch }

// WorkspaceRegister is the frame pointer: eBPF has no workspace other than
// the frame.
func (Policy) WorkspaceRegister() backend.Register { return framePointer }

func (Policy) RegisterName(r backend.Register) string { return registerNames[r] }

func (Policy) CanScaled(scale, disp uint64) bool { return disp == 0 && scale != 0 && fitsInt32(scale) }
func (Policy) CanCombineScaled() bool            { return false }
func (Policy) CanMulAdd() bool                   { return true }
func (Policy) SupportsFloatFMA() bool            { return false }

// CanBinaryImmediate takes a sign-extended 32-bit immediate.
func (Policy) CanBinaryImmediate(operation op.Opcode, w uint8, v uint64) bool {
	if _, ok := binaryOps[operation]; !ok || !validWidth(w) || w == 0 {
		return false
	}
	return fitsInt32(v)
}

// CanFoldAddress folds a scale and displacement that fit 32 bits.
func (Policy) CanFoldAddress(scale, disp uint64) bool {
	return scale != 0 && fitsInt32(scale) && fitsInt32(disp)
}

// CanFoldBaseOffset folds any displacement; one beyond 16 bits is added in
// the scratch register.
func (Policy) CanFoldBaseOffset(uint64) bool { return true }

// CallTargetRegister is r0, which every call writes: eBPF calls are direct,
// so no target is ever loaded.
func (Policy) CallTargetRegister() backend.Register   { return r0 }
func (Policy) LinkRegister() (backend.Register, bool) { return 0, false }

// PreservesRegister reports the registers the VM keeps across calls.
func (Policy) PreservesRegister(r backend.Register) bool { return r >= r6 && r <= r10 }

// CanReuse reports whether a result may take the register of input p.
// Every expansion either reads its inputs before it writes A or copies the
// one it reads later into r9 first.
func (Policy) CanReuse(i machine.SelectedInstruction, p int) bool {
	switch i.Op {
	case machine.SelectedMove, machine.SelectedBinaryImmediate, machine.SelectedDec, machine.SelectedNarrow,
		machine.SelectedSignExtend, machine.SelectedShift:
		return p == 0
	case machine.SelectedBinary, machine.SelectedShiftBy, machine.SelectedDivide:
		return p == 0 || p == 1
	case machine.SelectedScaled, machine.SelectedMulAdd, machine.SelectedLoad64, machine.SelectedLoad8,
		machine.SelectedLoadAddress, machine.SelectedLoadOffset:
		return true
	case machine.SelectedSelect:
		return p >= 0 && p < 3
	}
	return false
}

// ReturnAddress is the VM's: it is in no register or slot the code sees.
func (Policy) ReturnAddress() machine.ReturnAddress { return machine.ReturnAddress{} }

func (Policy) NativeByteOrder() op.ByteOrder                 { return op.ByteOrderLittleEndian }
func (Policy) Integer128Result() ([2]backend.Register, bool) { return [2]backend.Register{}, false }

func (Policy) CanShiftBy(w uint8) bool                              { return w == 8 || w == 16 || w == 32 || w == 64 }
func (Policy) CanMulHigh(uint8) bool                                { return false }
func (Policy) CanMulHighSigned(uint8) bool                          { return false }
func (Policy) CanWordCarry(uint8) bool                              { return false }
func (Policy) CanCountZeros(op.Opcode, uint8) bool                  { return false }
func (Policy) CanAndNot(uint8) bool                                 { return false }
func (Policy) CanReverseBytes(w uint8) bool                         { return w == 16 || w == 32 || w == 64 }
func (Policy) CanAtomic(op.Opcode, uint8) bool                      { return false }
func (Policy) SpecialWrites(machine.Instruction) []machine.Resource { return nil }

// BranchFits reports whether a branch at from reaches to: 16 bits of slots
// from the next one. There are no long forms.
func (Policy) BranchFits(i machine.Instruction, from, to, _ int) bool {
	d := int64(to) - int64(from) - 8
	if d%8 != 0 || i.Long || i.Far && i.Op != machine.OpJump {
		return false
	}
	return fitsInt16(d / 8)
}

// FuseLoops leaves loops as they are: eBPF has no loop counter.
func (Policy) FuseLoops(s *machine.Stream, labels []int, bound []bool) ([]int, []bool, error) {
	return labels, bound, nil
}

func (Policy) ResourceName(r machine.Resource) string {
	if r.Class == machine.ResourceGeneralRegister && r.Number < 11 {
		return registerNames[r.Number]
	}
	return ""
}

// Barrier reports which barriers the target provides. Without the atomics
// extension it runs one thread, so ordering holds by itself; code cannot be
// changed while it runs, and nothing bounds speculation.
func (Policy) Barrier(kind machine.Barrier) machine.BarrierContract {
	switch kind {
	case machine.BarrierMemory, machine.BarrierLoad, machine.BarrierStore:
		return machine.BarrierArchitectural
	}
	return machine.BarrierUnavailable
}
