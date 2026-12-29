package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// checkEBPFLowering refuses, with ErrUnsupported, what eBPF code cannot do
// (.agents/docs/ebpf-target-design.md, section 3): it runs in a VM, so it
// is a ContextExternal C function without hardening, fault edges,
// checkpoints, frame queries, tail calls, Go or system calls, or calls
// through an address. Floating point waits for the softfloat functions, and
// the portable math intrinsics are refused outright.
func checkEBPFLowering(program ir.Input, f Func) error {
	if f.ABI != abi.C {
		return unsupportedf("ebpf functions use the C ABI")
	}
	if f.Context != ContextExternal {
		return unsupportedf("ebpf code runs in a VM, outside this process: it needs ContextExternal")
	}
	if f.Harden {
		return unsupportedf("Harden on ebpf")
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
	if floatWords(p.Signature) {
		return unsupportedf("a floating-point parameter or result on ebpf")
	}
	for id := range p.Instructions {
		ins := &p.Instructions[id]
		why := ""
		switch ins.Op {
		case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMA, ir.OpFSqrt, ir.OpFConvert, ir.OpFProductError,
			ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned, ir.OpFCompare, ir.OpFMin, ir.OpFMax:
			why = "floating-point operation"
		case ir.OpCallGo:
			why = "Go call"
		case ir.OpSyscall:
			why = "system call"
		case ir.OpCallC:
			if ins.Signature != nil && floatWords(*ins.Signature) {
				why = "call with a floating-point word"
			} else if len(ins.Args) == 0 || ins.Args[0] < 0 || ins.Args[0] >= id || p.Instructions[ins.Args[0]].Op != ir.OpConst || p.Instructions[ins.Args[0]].Symbol == "" {
				why = "call through an address (eBPF calls are direct, to a symbol)"
			}
		case ir.OpReturnAddress, ir.OpFrameAddress:
			why = "frame query"
		case ir.OpIntrinsic:
			if isMath(ins) || isEstimate(ins) {
				why = "floating-point intrinsic"
			}
		}
		if why != "" {
			return unsupportedf("%s at value %d on ebpf", why, id)
		}
	}
	if programHasCheckpoints(p) {
		return unsupportedf("checkpoints on ebpf")
	}
	if p.Control != nil {
		for _, step := range p.Control.Steps {
			switch {
			case step.IsLabel:
			case step.Term == ir.TermTailCall:
				return unsupportedf("tail call on ebpf")
			case step.Term == ir.TermAccess:
				return unsupportedf("fault edge on ebpf")
			}
		}
	}
	return nil
}

// floatWords reports whether sig has a WordFloat parameter or result.
func floatWords(sig abi.Signature) bool {
	for _, w := range sig.Params {
		if w.Kind == abi.WordFloat {
			return true
		}
	}
	for _, w := range sig.Results {
		if w.Kind == abi.WordFloat {
			return true
		}
	}
	return false
}
