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
// extension. Calls through an address (call_indirect), function symbols as
// values (table indices), stack areas (the shadow stack), vectors (SIMD128),
// OpFMA (a softfloat function), the math functions' data table and memory64
// are not lowered yet (step 4c), and are refused too.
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
	if len(p.StackAreas) != 0 {
		return unsupportedf("stack areas on wasm, which need the shadow stack")
	}
	for _, v := range p.Variables {
		if v.Type.Kind == ir.VectorKind || v.Type.Kind == ir.MaskKind {
			return unsupportedf("a vector Var on wasm")
		}
	}
	symbol := func(id int) bool {
		return id >= 0 && id < len(p.Instructions) && p.Instructions[id].Op == ir.OpConst && p.Instructions[id].Symbol != ""
	}
	var buffer [4]int
	for id := range p.Instructions {
		ins := &p.Instructions[id]
		why := ""
		switch {
		case ins.IsVector() || ins.Op == ir.OpVReinterpret || ins.Op == ir.OpVFCompare || ins.Op == ir.OpVMaskVector ||
			ins.Op == ir.OpVNarrowSigned || ins.Op == ir.OpVNarrowUnsigned || ins.Op == ir.OpVZeroUpper || ins.Op == ir.OpVZeroAll:
			why = "vector operation"
		case ins.Op == ir.OpCallGo:
			why = "Go call"
		case ins.Op == ir.OpSyscall:
			why = "system call"
		case ins.Op == ir.OpCallC && (len(ins.Args) == 0 || !symbol(ins.Args[0])):
			why = "call through an address (call_indirect)"
		case ins.Op == ir.OpReturnAddress || ins.Op == ir.OpFrameAddress:
			why = "frame query"
		case ins.Op == ir.OpStorePointer:
			why = "Go pointer store"
		case ins.Op == ir.OpFMA:
			why = "fused multiply-add (a softfloat function)"
		case ins.Op >= ir.OpAtomicLoad && ins.Op <= ir.OpFence:
			why = "atomic operation"
		case ins.Op == ir.OpFaultAddress:
			why = "fault address"
		case ins.Op == ir.OpIntrinsic && !isMath(ins) && !isSign(ins):
			why = "intrinsic"
		}
		if why == "" {
			// A function symbol is a value only as a direct call's target;
			// any other use would need its table index.
			for k, input := range ins.InputsInto(buffer[:0]) {
				if symbol(input) && (ins.Op != ir.OpCallC || k != 0) {
					why = "function symbol as a value (a table index)"
					break
				}
			}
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
			case step.Term == ir.TermTailCall:
				// TODO(wasm step 4c): return_call with "tail-call".
				return unsupportedf("tail call on wasm")
			case step.Term == ir.TermAccess:
				return unsupportedf("fault edge on wasm")
			case step.Term == ir.TermResume:
				return unsupportedf("checkpoints on wasm")
			}
			for _, ids := range [][]int{step.Values, step.Args, step.OtherArgs, step.ResultParts} {
				for _, id := range ids {
					if symbol(id) {
						return unsupportedf("function symbol as a value (a table index) on wasm")
					}
				}
			}
			if !step.IsLabel && (step.Term == ir.TermReturn || step.Term == ir.TermBranch) && symbol(step.Result) {
				return unsupportedf("function symbol as a value (a table index) on wasm")
			}
		}
	} else if symbol(p.Result) {
		return unsupportedf("function symbol as a value (a table index) on wasm")
	}
	return nil
}
