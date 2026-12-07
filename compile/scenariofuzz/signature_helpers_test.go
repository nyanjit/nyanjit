package scenariofuzz

import (
	"fmt"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// Float marks in the scenarios' compact form: bit i marks argument i, and
// fResult32 or fResult64 a binary32 or binary64 result.
const (
	fResult32 uint64 = 1 << 62
	fResult64 uint64 = 1 << 63
)

// fArg marks argument i.
func fArg(i int) uint64 { return 1 << i }

// floatCall emits a C call of target with args whose Signature floats
// marks: marked arguments are WordFloat words of their widths, the others
// WordUnsigned, and the result a WordFloat of the marked width or one
// 64-bit WordUnsigned word. Without marks it is CallC.
func floatCall(b *n.Builder, target n.Value, floats uint64, args ...n.Value) n.Value {
	if floats == 0 {
		return b.CallC(target, args...)
	}
	sig := abi.Signature{Results: []abi.Word{{Bits: 64}}}
	for i, arg := range args {
		w := abi.Word{Bits: arg.Type().LaneBits}
		if floats&fArg(i) != 0 {
			w.Kind = abi.WordFloat
		}
		sig.Params = append(sig.Params, w)
	}
	switch {
	case floats&fResult32 != 0:
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: 32}
	case floats&fResult64 != 0:
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: 64}
	}
	return b.Call(abi.C, target, sig, args...)[0]
}

// signatureMarks returns the float marks of sig's words.
func signatureMarks(sig abi.Signature) uint64 {
	var marks uint64
	for i, w := range sig.Params {
		if w.Kind == abi.WordFloat {
			marks |= fArg(i)
		}
	}
	if len(sig.Results) != 0 && sig.Results[0].Kind == abi.WordFloat {
		marks |= fResult64
		if sig.Results[0].Bits == 32 {
			marks = marks&^fResult64 | fResult32
		}
	}
	return marks
}

// markedSignature returns the Signature of a boundary whose words have
// widths, marked by floats, with a float result of the marked width or
// result.
func markedSignature(widths []uint8, floats uint64, result []abi.Word) (abi.Signature, error) {
	sig := abi.Signature{Params: make([]abi.Word, len(widths)), Results: result}
	for i := len(widths); i < 62; i++ {
		if floats&fArg(i) != 0 {
			return abi.Signature{}, fmt.Errorf("float mark %d beyond %d words: %w", i, len(widths), ir.ErrInvalidProgram)
		}
	}
	for i, w := range widths {
		sig.Params[i] = abi.Word{Bits: w}
		if floats&fArg(i) != 0 {
			sig.Params[i].Kind = abi.WordFloat
		}
	}
	switch {
	case floats&fResult32 != 0:
		sig.Results = []abi.Word{{Kind: abi.WordFloat, Bits: 32}}
	case floats&fResult64 != 0:
		sig.Results = []abi.Word{{Kind: abi.WordFloat, Bits: 64}}
	}
	return sig, nil
}
