package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// C conventions extend a narrow integer by its type, which a boundary
// Signature gives as WordSigned or WordUnsigned. Inside a body every narrow
// value is zero-extended in its register, which already is the extension of
// a WordUnsigned word; lowering adds the sign extensions of WordSigned words
// that the psABIs require, as GCC and Clang do:
//
//   - C call arguments (the caller extends): amd64, 386 and arm64
//     sign-extend 8- and 16-bit arguments to at least 32 bits (Clang's
//     amd64 callees rely on it, and so do Apple's arm64 ones; AAPCS64
//     leaves the upper bits unspecified, so Linux callees accept it, and
//     arm64 keeps one rule on both); riscv64, loong64 and ppc64le
//     sign-extend 8-, 16- and 32-bit arguments to 64 bits (their callees
//     rely on it; riscv64 and loong64 extend every 32-bit argument, of
//     either kind, from bit 31, which lowering already did).
//   - C entry results (the callee extends): a narrow WordSigned result is
//     sign-extended to the register, and so is a 32-bit WordUnsigned one on
//     riscv64 and loong64, whose psABIs extend unsigned int from bit 31.
//     riscv64, loong64 and ppc64le callers rely on it. A 32-bit result on
//     arm64 and amd64 is left as the body has it (the psABIs leave the upper
//     half unspecified); the 8- and 16-bit ones are extended on every target.
//     Code.Call and CallPair return narrow results extended by kind whatever
//     the register holds.
//   - C entry parameters and C call results are zero-extended at their
//     width as before, whatever the caller or callee left above them.
//
// Go boundaries extend nothing. Func.ZeroExtendedNarrow and a CallEffect's
// ZeroExtendedNarrow replace these rules: such functions pass and return
// narrow integers zero-extended whatever their kind.

// signExtendsArgument reports whether lowering for architecture sign-extends
// a WordSigned C argument of width bits, beyond the zero extension every
// narrow value has.
func signExtendsArgument(architecture string, bits uint8) bool {
	switch architecture {
	case "amd64", "386", "arm64", "riscv64", "loong64":
		// riscv64 and loong64 sign-extend every 32-bit argument already
		// (bridgeManagedCCalls, fixCallArguments).
		return bits == 8 || bits == 16
	case "ppc64le":
		return bits == 8 || bits == 16 || bits == 32
	case "wasm":
		// A WordSigned word of up to 32 bits travels in an i32 extended by
		// its kind (backend/target/wasm's canonical types).
		return bits == 8 || bits == 16
	}
	return false
}

// signedCallArguments returns the arguments of call ins that lowering for
// architecture sign-extends: bit n marks ins.Args[n+1]. A C call whose
// CallEffect promises ZeroExtendedNarrow, a Go call and a call without a
// Signature have none.
func signedCallArguments(architecture string, ins *ir.Instruction) uint32 {
	if ins.Op != ir.OpCallC || ins.Signature == nil || ins.Effect != nil && ins.Effect.ZeroExtendedNarrow {
		return 0
	}
	var mask uint32
	for n, w := range ins.Signature.Params {
		if n < 32 && n+1 < len(ins.Args) && w.Kind == abi.WordSigned && signExtendsArgument(architecture, w.Bits) {
			mask |= 1 << n
		}
	}
	return mask
}

// entryResultExtension returns the width from which a C entry on
// architecture sign-extends its narrow integer result to the register of
// registerBits bits before returning, as the callee's psABI rule: a narrow
// WordSigned result (except a 32-bit one on arm64 and amd64), and a 32-bit WordUnsigned one on
// riscv64 and loong64, whose psABIs return unsigned int sign-extended from
// bit 31 too. It returns 0 when the entry returns its result as it is,
// zero-extended: a Go entry, a Func.ZeroExtendedNarrow one, and any other
// result.
func entryResultExtension(options compileOptions, architecture string, registerBits uint8) uint8 {
	if options.ABI != abi.C || options.ZeroExtendedNarrow || len(options.signature.Results) != 1 || architecture == "ebpf" {
		// eBPF has no psABI that extends: its narrow results stay
		// zero-extended.
		return 0
	}
	switch w := options.signature.Results[0]; {
	case w.Kind == abi.WordSigned && w.Bits < registerBits:
		if w.Bits == 32 && (architecture == "arm64" || architecture == "amd64") {
			// AAPCS64 and the System V psABI leave the upper half of a
			// 32-bit result unspecified, and their callers extend it
			// themselves, as Code.Call does by the word's kind.
			return 0
		}
		return w.Bits
	case w.Kind == abi.WordUnsigned && w.Bits == 32 && (architecture == "riscv64" || architecture == "loong64"):
		return 32
	}
	return 0
}

// entryResultMoves returns the instructions that convert the entry's result
// in the target's result register at a return: floatResultMoves for a float
// result, and the sign extension of a narrow C result
// (entryResultExtension).
func entryResultMoves(target machineTarget, options compileOptions, slot int) []physicalInsn {
	if options.Floats.ResultBits() != 0 {
		return floatResultMoves(target, options.Floats, slot)
	}
	if bits := entryResultExtension(options, target.Architecture(), target.RegisterBits()); bits != 0 {
		result := target.ResultRegister()
		return []physicalInsn{{Op: pSignExtend, A: result, B: result, Imm: uint64(bits)}}
	}
	return nil
}
