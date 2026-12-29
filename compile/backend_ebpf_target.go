package compile

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
	"github.com/nyanjit/nyanjit/ir"
)

// ebpfTarget is eBPF (RFC 9669) for userspace virtual machines: ContextExternal
// C functions whose calls are direct, with no FP registers, no vectors and no
// flags (.agents/docs/ebpf-target-design.md). The CPU's "v4" forms and
// "atomics" (ebpfCPU) are this side's to ask for: the encoder takes them
// whenever asked.
type ebpfTarget struct {
	targetebpf.Policy
	stack abi.StackPractice
	cpu   ebpfCPU
}

type ebpfByteAdapter struct {
	*targetebpf.ByteAssembler
	cpu ebpfCPU
}
type ebpfTextAdapter struct {
	*targetebpf.TextAssembler
	cpu ebpfCPU
}

func (e *ebpfByteAdapter) artifact() emissionArtifact {
	return emissionArtifact{code: e.Bytes(), relocations: e.Relocations()}
}
func (e *ebpfTextAdapter) artifact() emissionArtifact { return emissionArtifact{assembly: e.Text()} }

func (e *ebpfByteAdapter) emitInstruction(ins machine.Instruction) error {
	return ebpfEmitInstruction(e.ByteAssembler, e.cpu, ins)
}

func (e *ebpfTextAdapter) emitInstruction(ins machine.Instruction) error {
	return ebpfEmitInstruction(e.ByteAssembler, e.cpu, ins)
}

// ebpfEmitInstruction encodes ins, asking for the CPU's forms: with
// "atomics" an ordering barrier is a fence, and with "v4" a jump beyond 16
// bits of instructions a gotol, as long as a ja (ebpfTarget.BranchFits).
func ebpfEmitInstruction(a *targetebpf.ByteAssembler, cpu ebpfCPU, ins machine.Instruction) error {
	switch {
	case ins.Op == machine.OpBarrier && cpu.atomics && ebpfOrdering(ins.Barrier):
		ebpfFence(a)
		return a.Err()
	case ins.Op == machine.OpJump && cpu.v4 && !ins.Long:
		ins.Long = !ebpfFits16((int64(ins.Imm) - int64(a.AssembledSize()) - 8) / 8)
	}
	return machine.Visit(ins, a)
}

// ebpfOrdering reports whether kind is a memory ordering barrier, which the
// "atomics" extension makes a fence.
func ebpfOrdering(kind machine.Barrier) bool {
	return kind == machine.BarrierMemory || kind == machine.BarrierLoad || kind == machine.BarrierStore
}

func (t *ebpfTarget) ImplicitWrites(i machine.Instruction) []backend.Register {
	return targetebpf.ImplicitWrites(i, t.stack, 0)
}

func (*ebpfTarget) managedFrames() bool { return false }

// CanAtomic: with the "atomics" extension, every atomic operation at every
// width (backend/target/ebpf/atomic.go). Without it the legalizer has made
// them plain accesses before selection.
func (t *ebpfTarget) CanAtomic(operation ir.Opcode, width uint8) bool {
	return t.cpu.atomics && isAtomic(operation) && (width == 8 || width == 16 || width == 32 || width == 64)
}

func (t *ebpfTarget) FixedClobbers(ins machineInstruction) []physReg {
	if ins.Op == mAtomic {
		return atomicFixedRegisters("ebpf", ins.Arithmetic, ins.Bits)
	}
	return nil
}

// BranchFits: with "v4" a jump reaches 32 bits of instructions as a gotol,
// and a long conditional branch is the inverted condition over one.
func (t *ebpfTarget) BranchFits(i machine.Instruction, from, to, size int) bool {
	if t.cpu.v4 && !i.Far && (i.Op == machine.OpJump || i.Long && (i.Op == machine.OpJumpIf || i.Op == machine.OpBranchZero)) {
		d := int64(to) - int64(from) - 8
		if i.Op != machine.OpJump {
			d -= 8
		}
		return d%8 == 0 && d/8 == int64(int32(d/8))
	}
	return t.Policy.BranchFits(i, from, to, size)
}

func newEBPFMachineTarget(o compileOptions) machineTarget {
	return &ebpfTarget{Policy: targetebpf.NewPolicy(o.ABI, o.Stack), stack: o.Stack, cpu: ebpfCPUOf(o)}
}

func initEBPFMachineEmitter(e *physicalEmitter, o compileOptions) {
	stack := o.Stack
	cpu := ebpfCPUOf(o)
	*e = physicalEmitter{
		size: func(i physicalInsn) int {
			if i.Op == machine.OpBarrier && cpu.atomics && ebpfOrdering(i.Barrier) {
				return 16 // ebpfFence
			}
			return targetebpf.PhysicalSize(i, stack, 0)
		},
		modifiedFlags: targetebpf.ModifiedFlags,
		frameBytes: func(slots int, call bool) int {
			return targetebpf.FrameBytes(slots, call)
		},
		callBytes: func(bool) int { return 0 },
		stack:     o.Stack, budget: o.StackBytesAvailable,
		resultReg: 0,
		// A conditional branch starts long and relaxes to its short form
		// where that reaches (BranchFits).
		longJumpIf: cpu.v4,
	}
	e.zeroExtended = zeroExtended64
}

func newEBPFMachineAssembler(o compileOptions, k emissionKind) machineAssembler {
	cpu := ebpfCPUOf(o)
	switch k {
	case emitText:
		return &ebpfTextAdapter{targetebpf.NewTextAssembler(o.Stack, 0), cpu}
	case emitNative:
		return &ebpfByteAdapter{targetebpf.NewByteAssembler(o.Stack, 0), cpu}
	}
	return nil
}
