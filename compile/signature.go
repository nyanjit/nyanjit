package compile

import (
	"math/bits"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// floatPassing is lowering's form of a boundary Signature's WordFloat words:
// bit i marks argument i, and floatResult32 or floatResult64 a binary32 or
// binary64 result. The selected OpCallC and OpCallGo instructions carry it in
// Imm. Lowering treats WordSigned and WordPointer words as integer words;
// signed_words.go adds the extensions of WordSigned ones at C boundaries.
type floatPassing uint64

const (
	floatResult32 floatPassing = 1 << 62
	floatResult64 floatPassing = 1 << 63
	// floatArgumentMask covers the argument marks.
	floatArgumentMask = floatResult32 - 1
)

// floatArgument returns the mark of argument i (0 ≤ i < 62).
func floatArgument(i int) floatPassing {
	if i < 0 || i >= 62 {
		return 0
	}
	return 1 << i
}

// Argument reports whether argument i travels in a floating point register.
func (p floatPassing) Argument(i int) bool { return p&floatArgument(i) != 0 }

// ResultBits returns 32 or 64 for a floating point result, else 0.
func (p floatPassing) ResultBits() uint8 {
	switch p &^ floatArgumentMask {
	case floatResult32:
		return 32
	case floatResult64:
		return 64
	}
	return 0
}

// arguments counts the marked arguments.
func (p floatPassing) arguments() int { return bits.OnesCount64(uint64(p & floatArgumentMask)) }

// signatureFloats returns the float passing of sig's words: its WordFloat
// arguments and a WordFloat first result.
func signatureFloats(sig abi.Signature) floatPassing {
	var p floatPassing
	for i, w := range sig.Params {
		if w.Kind == abi.WordFloat {
			p |= floatArgument(i)
		}
	}
	// With several result words this marks the first; the others carry
	// their kinds in the Signature (baseline_results.go, ssa_results.go).
	if len(sig.Results) != 0 && sig.Results[0].Kind == abi.WordFloat {
		p |= floatResult64
		if sig.Results[0].Bits == 32 {
			p ^= floatResult64 | floatResult32
		}
	}
	return p
}

// callFloats returns the float passing of an OpCallC or OpCallGo.
func callFloats(ins *ir.Instruction) floatPassing {
	if ins.Signature == nil || ins.Op != ir.OpCallC && ins.Op != ir.OpCallGo {
		return 0
	}
	return signatureFloats(*ins.Signature)
}

// callSpec describes a call with count arguments of words native words each
// (nil: one each) and float passing floats, as lowering preflights it: each
// argument a WordUnsigned or, when marked, a WordFloat of its native words'
// width (64 bits on 64-bit targets), and one result word.
func callSpec(architecture string, kind abi.CallKind, flavor abi.Flavor, count int, words []int, floats floatPassing) abi.CallSpec {
	sig := abi.Signature{Params: make([]abi.Word, count), Results: []abi.Word{{Bits: 64}}}
	for i := range sig.Params {
		w := abi.Word{Bits: 64}
		if architecture == "386" {
			n := 1
			if words != nil {
				n = words[i]
			}
			w.Bits = 0 // more than two words is no word
			if n == 1 || n == 2 {
				w.Bits = uint8(32 * n)
			}
		}
		if floats.Argument(i) {
			w.Kind = abi.WordFloat
		}
		sig.Params[i] = w
	}
	if bits := floats.ResultBits(); bits != 0 {
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: bits}
	}
	return abi.CallSpec{Architecture: architecture, Kind: kind, ABI: flavor, Signature: sig}
}

// resultRegister names an effect's first result register, or "".
func resultRegister(effect *abi.CallEffect) string {
	if len(effect.ResultRegisters) == 0 {
		return ""
	}
	return effect.ResultRegisters[0]
}

// resultWordRegister names the register of an effect's first result word:
// its first result register or, for a result that has a location but no
// result register (a 386 C integer result in EAX:EDX, whose ResultRegisters
// entry is ""), the register of the location's first word; "" for no
// result or one in memory (386 Go).
func resultWordRegister(effect *abi.CallEffect) string {
	if name := resultRegister(effect); name != "" {
		return name
	}
	if words := resultLocation(effect).Words; len(words) != 0 && words[0].Storage == abi.Register {
		return words[0].Register
	}
	return ""
}

// resultClobbered reports whether a custom effect lists among its clobbers
// (and, for a float result, its FP clobbers) the registers its first result
// arrives in: its first result register or, without one (""), every
// register word of its result location (386 EAX:EDX). A result in memory
// (386 Go) or in x87 ST0 (a 386 cdecl float result), outside the register
// files, needs none; no result at all is no match.
func resultClobbered(effect *abi.CallEffect, floatResult bool) bool {
	listed := func(name string) bool {
		for _, n := range effect.ClobberedRegisters {
			if n == name {
				return true
			}
		}
		if floatResult {
			for _, n := range effect.ClobberedFPRegisters {
				if n == name {
					return true
				}
			}
		}
		return name == "ST0" && floatResult
	}
	if name := resultRegister(effect); name != "" {
		return listed(name)
	}
	words := resultLocation(effect).Words
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if w.Storage == abi.Register && !listed(w.Register) {
			return false
		}
	}
	return true
}

// resultLocation returns an effect's first result location, or none.
func resultLocation(effect *abi.CallEffect) abi.ValueLocation {
	if len(effect.ResultLocations) == 0 {
		return abi.ValueLocation{}
	}
	return effect.ResultLocations[0]
}

// effectFloats returns the float passing a custom effect describes: that of
// its Signature, zero when it lists none.
func effectFloats(effect *abi.CallEffect) floatPassing { return signatureFloats(effect.Signature) }

// programParams counts p's entry parameters.
func programParams(p *ir.Program) int {
	n := 0
	for i := range p.Instructions {
		if p.Instructions[i].Op == ir.OpParam {
			n++
		}
	}
	return n
}

// floatsSignature is the Signature of a call with arguments of widths bits
// and float passing floats: WordFloat words where floats marks them, else
// WordUnsigned, and a float result of floats's width or a 64-bit
// WordUnsigned one.
func floatsSignature(floats floatPassing, bits []uint8) abi.Signature {
	sig := abi.Signature{Params: make([]abi.Word, len(bits)), Results: []abi.Word{{Bits: 64}}}
	for i, b := range bits {
		sig.Params[i] = abi.Word{Bits: b}
		if floats.Argument(i) {
			sig.Params[i].Kind = abi.WordFloat
		}
	}
	if w := floats.ResultBits(); w != 0 {
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: w}
	}
	return sig
}

// pairResults returns the result registers and locations of a 128-bit
// result: target's integer result pair, low word first.
func pairResults(target machineTarget) ([]string, []abi.ValueLocation) {
	pair, _ := target.Integer128Result()
	names := []string{target.RegisterName(pair[0]), target.RegisterName(pair[1])}
	return names, []abi.ValueLocation{abi.RegisterValue(names[0]), abi.RegisterValue(names[1])}
}
