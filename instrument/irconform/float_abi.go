package irconform

import (
	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// floatABIValues are binary32 or binary64 inputs for float passing: the
// float corpus plus signaling NaNs with payloads and subnormals.
func floatABIValues(bits uint8) []uint64 {
	values := floatValues(bits)
	if bits == 32 {
		return append(values, 0x7f800001, 0xffa00123, 0x7fc00005, 0x00000001, 0x807fffff)
	}
	return append(values, 0x7ff0000000000001, 0xfff4000000000123, 0x7ff8000000000005, 0x0000000000000001, 0x800fffffffffffff)
}

// floatABICases are entries whose parameters and result travel in floating
// point registers (Case.Signature): identity, integer and float arguments
// mixed in both orders (independent register sequences; ppc64le C skips a
// GPR for each float), float results computed from integers, and a float
// result returned from two blocks.
func floatABICases() []Case {
	var cases []Case
	for _, w := range []uint8{32, 64} {
		result := []abi.Word{{Kind: abi.WordFloat, Bits: w}}
		values := floatABIValues(w)
		var singles, pairs, mixed [][]uint64
		for i, x := range values {
			singles = append(singles, []uint64{x})
			y := values[(i+5)%len(values)]
			pairs = append(pairs, []uint64{x, y})
			mixed = append(mixed, []uint64{uint64(i) * 0x10001, x, ^uint64(i), y})
		}
		cases = append(cases,
			Case{Name: name("float-abi", "identity", w), Inputs: singles, Signature: abi.Signature{Params: floatWords(w), Results: result},
				Build: straight(params(w)...)},
			Case{Name: name("float-abi", "add", w), Inputs: pairs, Signature: abi.Signature{Params: floatWords(w, w), Results: result},
				Build: straight(append(params(w, w), ir.Instruction{Op: ir.OpFAdd, Bits: w, A: 0, B: 1})...)},
			// f(a int, x float, b int, y float) in each result kind.
			Case{Name: name("float-abi", "mixed-integers", w), Inputs: mixed, Signature: abi.Signature{Params: mixedWords(w)},
				Build: straight(append(params(64, w, 64, w), ir.Instruction{Op: ir.OpSub, Bits: 64, A: 0, B: 2})...)},
			Case{Name: name("float-abi", "mixed-floats", w), Inputs: mixed, Signature: abi.Signature{Params: mixedWords(w), Results: result},
				Build: straight(append(params(64, w, 64, w), ir.Instruction{Op: ir.OpFSub, Bits: w, A: 1, B: 3})...)},
			Case{Name: name("float-abi", "mixed-last", w), Inputs: mixed, Signature: abi.Signature{Params: mixedWords(w), Results: result},
				Build: straight(params(64, w, 64, w)...)},
			// f(x float, a int, y float, b int): the integers follow floats.
			Case{Name: name("float-abi", "floats-first", w), Inputs: swapped(mixed), Signature: abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: w}, {Bits: 64}, {Kind: abi.WordFloat, Bits: w}, {Bits: 64}}},
				Build: straight(append(params(w, 64, w, 64), ir.Instruction{Op: ir.OpXor, Bits: 64, A: 1, B: 3})...)},
			Case{Name: name("float-abi", "result", w), Inputs: unary(64), Signature: abi.Signature{Results: result},
				Build: straight(append(params(64), ir.Instruction{Op: ir.OpFFromSigned, Bits: w, A: 0})...)},
			Case{Name: name("float-abi", "control", w), Inputs: pairs, Signature: abi.Signature{Params: floatWords(w, w), Results: result},
				Build: built(func(b *nyanjit.Builder) {
					x, y := b.ParamBits(w), b.ParamBits(w)
					less := b.NewLabel()
					b.Branch(b.FComparePredicate(x, ir.FloatLess, y), less)
					b.Return(b.FSub(x, y))
					b.Bind(less)
					b.Return(y)
				})},
		)
	}
	return cases
}

// floatWords returns WordFloat words of widths.
func floatWords(widths ...uint8) []abi.Word {
	words := make([]abi.Word, len(widths))
	for i, w := range widths {
		words[i] = abi.Word{Kind: abi.WordFloat, Bits: w}
	}
	return words
}

// mixedWords are the words of f(a int, x float, b int, y float).
func mixedWords(w uint8) []abi.Word {
	return []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: w}, {Bits: 64}, {Kind: abi.WordFloat, Bits: w}}
}

// swapped exchanges each input's first two and last two values.
func swapped(inputs [][]uint64) [][]uint64 {
	out := make([][]uint64, len(inputs))
	for i, in := range inputs {
		out[i] = []uint64{in[1], in[0], in[3], in[2]}
	}
	return out
}

// x87Quiets reports a 386 C float result that differs from want only as
// x87 FLD quiets a signaling NaN, the documented exception to bit-exact
// float passing there.
func x87Quiets(target compile.Target, sig abi.Signature, want irinterp.Result, lo uint64) bool {
	if target.Architecture() != "386" || want.NaN || want.Unspecified || len(sig.Results) == 0 || sig.Results[0].Kind != abi.WordFloat {
		return false
	}
	switch sig.Results[0].Bits {
	case 32:
		x := uint32(want.Lo)
		return x&0x7f800000 == 0x7f800000 && x&0x007fffff != 0 && uint32(lo) == x|1<<22
	case 64:
		x := want.Lo
		return x&0x7ff0000000000000 == 0x7ff0000000000000 && x&0x000fffffffffffff != 0 && lo == x|1<<51
	}
	return false
}
