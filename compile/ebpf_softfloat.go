package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// eBPF has no floating point. Before selection, the legalizer replaces
// every floating-point operation, scalar or a scalarized vector lane, by a
// direct call to a software floating-point function, which ebpf.Link adds
// to the program (.agents/docs/ebpf-target-design.md, section 3). The
// functions take their operands as 64-bit bit patterns and return one, so
// after the pass no value is floating point, and a WordFloat word travels
// in an integer register (ebpfIntegerWords).

// ebpfSoftfloatPrefix begins the functions' names; ebpf.Link knows the
// same prefix.
const ebpfSoftfloatPrefix = "__nyanjit_softfloat_"

// ebpfFloatOperation reports whether o is a floating-point operation the
// softfloat pass replaces.
func ebpfFloatOperation(o ir.Opcode) bool {
	switch o {
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMA, ir.OpFSqrt, ir.OpFConvert, ir.OpFProductError,
		ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned, ir.OpFCompare, ir.OpFMin, ir.OpFMax:
		return true
	}
	return false
}

// ebpfSoftfloatName is the function for an operation: its name and the
// widths it is named for, as builder's generator names the recipes:
// add32 ... max64, compare<condition>_<format>, convert<from>to<to>, and
// fromsigned, fromunsigned, tosigned and tounsigned <from>to<to>.
func ebpfSoftfloatName(operation string, widths ...uint8) string {
	switch len(widths) {
	case 1:
		return fmt.Sprintf("%s%s%d", ebpfSoftfloatPrefix, operation, widths[0])
	}
	return fmt.Sprintf("%s%s%dto%d", ebpfSoftfloatPrefix, operation, widths[0], widths[1])
}

// ebpfSoftfloat emits floating-point operation ins, on legalized scalar
// operands, as a call of its software function and returns the result. On
// WebAssembly it serves OpFMA (wasmSoftfloat).
func (l *vectorLegalizer) ebpfSoftfloat(ins ir.Instruction) int {
	width := func(v int) uint8 { return selectedInstructionBits(l.out.Instructions[v]) }
	w := selectedInstructionBits(ins)
	var name string
	args := []int{ins.A}
	switch ins.Op {
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax:
		names := map[ir.Opcode]string{ir.OpFAdd: "add", ir.OpFSub: "sub", ir.OpFMul: "mul", ir.OpFDiv: "div", ir.OpFMin: "min", ir.OpFMax: "max"}
		name, args = ebpfSoftfloatName(names[ins.Op], w), []int{ins.A, ins.B}
	case ir.OpFSqrt:
		name = ebpfSoftfloatName("sqrt", w)
	case ir.OpFMA:
		name, args = ebpfSoftfloatName("fma", w), []int{ins.A, ins.B, ins.C}
	case ir.OpFProductError:
		// The exact residual A×B − C is fma(A, B, −C), C being A×B rounded.
		negated := l.binary(ir.OpXor, 64, ins.C, l.constant(64, 1<<63))
		name, args = ebpfSoftfloatName("fma", 64), []int{ins.A, ins.B, negated}
	case ir.OpFConvert:
		name = ebpfSoftfloatName("convert", 96-w, w)
	case ir.OpFFromSigned, ir.OpFFromUnsigned:
		operation := "fromsigned"
		if ins.Op == ir.OpFFromUnsigned {
			operation = "fromunsigned"
		}
		name = ebpfSoftfloatName(operation, width(ins.A), w)
	case ir.OpFToSigned, ir.OpFToUnsigned:
		// Both conversion semantics saturate, NaN giving 0: the recipe's
		// rule is eBPF's native one.
		operation := "tosigned"
		if ins.Op == ir.OpFToUnsigned {
			operation = "tounsigned"
		}
		name = ebpfSoftfloatName(operation, width(ins.A), w)
	case ir.OpFCompare:
		name, args = fmt.Sprintf("%scompare%d_%d", ebpfSoftfloatPrefix, ins.Imm, width(ins.A)), []int{ins.A, ins.B}
	}
	call := ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: make([]int, 0, len(args)+1)}
	call.Args = append(call.Args, l.emit(ir.Instruction{Op: ir.OpConst, Bits: l.bits, Symbol: name}))
	for _, a := range args {
		if width(a) != 64 {
			a = l.cast(a, 64)
		}
		call.Args = append(call.Args, a)
	}
	result := l.emit(call)
	if w != 64 {
		result = l.cast(result, w)
	}
	return result
}

// ebpfIntegerWords is sig with its WordFloat words made WordUnsigned: on
// eBPF a float word travels in an integer register, as in a soft-float C
// ABI.
func ebpfIntegerWords(sig abi.Signature) abi.Signature {
	if !ebpfFloatWords(sig) {
		return sig
	}
	sig = sig.Clone()
	for _, words := range [][]abi.Word{sig.Params, sig.Results} {
		for i := range words {
			if words[i].Kind == abi.WordFloat {
				words[i].Kind = abi.WordUnsigned
			}
		}
	}
	return sig
}

// ebpfFloatWords reports whether sig has a WordFloat word.
func ebpfFloatWords(sig abi.Signature) bool {
	for _, words := range [][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			if w.Kind == abi.WordFloat {
				return true
			}
		}
	}
	return false
}

// ebpfLegalized reports whether lowering for arch with cpu hands ins to
// the legalizer on eBPF: an operation it expands, an atomic operation it
// makes plain, or a call with float words, whose signature it gives
// integer words.
func ebpfLegalized(arch string, cpu ebpfCPU, ins *ir.Instruction) bool {
	return ebpfExpands(arch, cpu, ins) || arch == "ebpf" && plainAtomics(arch, cpu, ins) ||
		arch == "ebpf" && ins.Signature != nil && ebpfFloatWords(*ins.Signature)
}
