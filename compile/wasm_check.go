package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// checkWasmLowering refuses, with ErrUnsupported, what the WebAssembly
// emitter does not lower (.agents/docs/wasm-target-design.md, section 3):
// Wasm code runs in an engine, outside this process, so it is a
// ContextExternal C function without hardening, fault edges, checkpoints,
// frame queries, Go or system calls. Tail calls need the "tail-call"
// extension, and memory64 is not lowered.
func checkWasmLowering(program ir.Input, f Func, cpu abi.ResolvedCPU) error {
	if f.ABI != abi.C {
		return unsupportedf("wasm functions use the C ABI")
	}
	if f.Context != ContextExternal {
		return unsupportedf("wasm code runs in an engine, outside this process: it needs ContextExternal")
	}
	if f.Harden {
		return unsupportedf("Harden on wasm")
	}
	if cpu.Has("memory64") {
		return unsupportedf("memory64 on wasm")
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
		why := ""
		switch {
		case ins.Op == ir.OpCallGo:
			why = "Go call"
		case ins.Op == ir.OpSyscall:
			why = "system call"
		case ins.Op == ir.OpReturnAddress || ins.Op == ir.OpFrameAddress:
			why = "frame query"
		case ins.Op == ir.OpStorePointer:
			why = "Go pointer store"
		case ins.Op == ir.OpFaultAddress:
			why = "fault address"
		case ins.Op == ir.OpIntrinsic && !isMath(ins) && !isSign(ins):
			why = "intrinsic"
		}
		if why != "" {
			return unsupportedf("%s at value %d on wasm", why, id)
		}
	}
	if programHasCheckpoints(p) {
		return unsupportedf("checkpoints on wasm")
	}
	if p.Control != nil {
		for _, step := range p.Control.Steps {
			switch {
			case step.IsLabel:
			case step.Term == ir.TermTailCall && !cpu.Has("tail-call"):
				return unsupportedf("tail call on wasm without the tail-call extension")
			case step.Term == ir.TermAccess:
				return unsupportedf("fault edge on wasm")
			case step.Term == ir.TermResume:
				return unsupportedf("checkpoints on wasm")
			}
		}
	}
	return checkTailCalls(p, f, "wasm")
}
