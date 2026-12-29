package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// checkEBPFLowering refuses, with ErrUnsupported, what eBPF code cannot do
// (.agents/docs/ebpf-target-design.md, section 3): it runs in a VM, so it
// is a ContextExternal C function without hardening, fault edges,
// checkpoints, frame queries, tail calls, Go or system calls, or calls
// through an address. Floating point becomes softfloat calls
// (ebpf_softfloat.go), but the portable math intrinsics, hundreds of such
// operations each with a data table, are refused.
//
// Under RegionBits a stack area's address may only be an access's address,
// or that plus a constant (checkEBPFRegion).
func checkEBPFLowering(program ir.Input, f Func, region uint8) error {
	if err := checkEBPFFunc(f); err != nil {
		return err
	}
	var view ir.Program
	p, ok := program.(*ir.Program)
	if !ok {
		sealed, ok := program.(*ir.SealedProgram)
		if !ok || sealed == nil {
			return nil
		}
		sealedView(sealed, &view)
		p = &view
	}
	if p == nil {
		return nil
	}
	for id := range p.Instructions {
		ins := &p.Instructions[id]
		why := ebpfRefusal(ins)
		if why == "" && ins.Op == ir.OpCallC && (len(ins.Args) == 0 || ins.Args[0] < 0 || ins.Args[0] >= id || p.Instructions[ins.Args[0]].Op != ir.OpConst || p.Instructions[ins.Args[0]].Symbol == "") {
			why = ebpfIndirectCall
		}
		if why != "" {
			return unsupportedf("%s at value %d on ebpf", why, id)
		}
	}
	if programHasCheckpoints(p) {
		return unsupportedf("checkpoints on ebpf")
	}
	if region != 0 {
		if _, err := checkEBPFRegion(p); err != nil {
			return err
		}
	}
	if p.Control != nil {
		for _, step := range p.Control.Steps {
			if why := ebpfStepRefusal(&step); why != "" {
				return unsupportedf("%s on ebpf", why)
			}
		}
	}
	return nil
}

// checkEBPFFunc refuses the Func options eBPF code cannot have: it is a
// ContextExternal C function without hardening.
func checkEBPFFunc(f Func) error {
	if f.ABI != abi.C {
		return unsupportedf("ebpf functions use the C ABI")
	}
	if f.Context != ContextExternal {
		return unsupportedf("ebpf code runs in a VM, outside this process: it needs ContextExternal")
	}
	if f.Harden {
		return unsupportedf("Harden on ebpf")
	}
	return nil
}

// ebpfIndirectCall is the refusal of an OpCallC whose target is not a
// symbol constant.
const ebpfIndirectCall = "call through an address (eBPF calls are direct, to a symbol)"

// ebpfRefusal returns why eBPF code cannot hold instruction ins, or "". It
// does not check a call's target, which the caller finds a symbol or
// refuses with ebpfIndirectCall.
func ebpfRefusal(ins *ir.Instruction) string {
	switch ins.Op {
	case ir.OpCallGo:
		return "Go call"
	case ir.OpSyscall:
		return "system call"
	case ir.OpReturnAddress, ir.OpFrameAddress:
		return "frame query"
	case ir.OpCheckpoint, ir.OpCheckpointStart, ir.OpFaultAddress:
		return "checkpoint or fault operation"
	case ir.OpIntrinsic:
		if isMath(ins) || isEstimate(ins) {
			return "floating-point intrinsic"
		}
	}
	return ""
}

// ebpfStepRefusal returns why eBPF code cannot end a block with step, or
// "": a tail call, a fault edge or a checkpoint's resume.
func ebpfStepRefusal(step *ir.ControlStep) string {
	switch {
	case step.IsLabel:
	case step.Term == ir.TermTailCall:
		return "tail call"
	case step.Term == ir.TermAccess:
		return "fault edge"
	case step.Term == ir.TermResume:
		return "checkpoint resume"
	}
	return ""
}
