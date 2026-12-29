package compile

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
)

// ebpfTarget is eBPF (RFC 9669) for userspace virtual machines: ContextExternal
// C functions whose calls are direct, with no FP registers, no vectors and no
// flags (.agents/docs/ebpf-target-design.md).
type ebpfTarget struct {
	targetebpf.Policy
	stack abi.StackPractice
}

type ebpfByteAdapter struct{ *targetebpf.ByteAssembler }
type ebpfTextAdapter struct{ *targetebpf.TextAssembler }

func (e *ebpfByteAdapter) artifact() emissionArtifact {
	return emissionArtifact{code: e.Bytes(), relocations: e.Relocations()}
}
func (e *ebpfTextAdapter) artifact() emissionArtifact { return emissionArtifact{assembly: e.Text()} }

func (t *ebpfTarget) ImplicitWrites(i machine.Instruction) []backend.Register {
	return targetebpf.ImplicitWrites(i, t.stack, 0)
}

func (*ebpfTarget) managedFrames() bool { return false }

func newEBPFMachineTarget(o compileOptions) machineTarget {
	return &ebpfTarget{Policy: targetebpf.NewPolicy(o.ABI, o.Stack), stack: o.Stack}
}

func initEBPFMachineEmitter(e *physicalEmitter, o compileOptions) {
	stack := o.Stack
	*e = physicalEmitter{
		size:          func(i physicalInsn) int { return targetebpf.PhysicalSize(i, stack, 0) },
		modifiedFlags: targetebpf.ModifiedFlags,
		frameBytes: func(slots int, call bool) int {
			return targetebpf.FrameBytes(slots, call)
		},
		callBytes: func(bool) int { return 0 },
		stack:     o.Stack, budget: o.StackBytesAvailable,
		resultReg: 0,
	}
	e.zeroExtended = zeroExtended64
}

func newEBPFMachineAssembler(o compileOptions, k emissionKind) machineAssembler {
	switch k {
	case emitText:
		return &ebpfTextAdapter{targetebpf.NewTextAssembler(o.Stack, 0)}
	case emitNative:
		return &ebpfByteAdapter{targetebpf.NewByteAssembler(o.Stack, 0)}
	}
	return nil
}
