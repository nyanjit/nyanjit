package compile_test

import (
	"fmt"
	"strconv"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// Float marks in the tests' compact form: bit i marks argument i, and
// fResult32 or fResult64 a binary32 or binary64 result.
const (
	fResult32 uint64 = 1 << 62
	fResult64 uint64 = 1 << 63
)

// fArg marks argument i.
func fArg(i int) uint64 { return 1 << i }

// fResultBits returns the float result width floats marks, or zero.
func fResultBits(floats uint64) uint8 {
	switch {
	case floats&fResult32 != 0:
		return 32
	case floats&fResult64 != 0:
		return 64
	}
	return 0
}

// floatCall emits a call of target with args whose Signature floats marks:
// marked arguments are WordFloat words of their widths, the others
// WordUnsigned, and the result a WordFloat of the marked width or one
// 64-bit WordUnsigned word. Without marks it is CallC or CallGo.
func floatCall(b *nyanjit.Builder, flavor abi.Flavor, target nyanjit.Value, floats uint64, args ...nyanjit.Value) nyanjit.Value {
	if floats == 0 {
		if flavor == abi.Go {
			return b.CallGo(target, args...)
		}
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
	if bits := fResultBits(floats); bits != 0 {
		sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: bits}
	}
	return b.Call(flavor, target, sig, args...)[0]
}

// withFloats returns p with the entry Signature floats marks: its
// parameters WordFloat where marked, and a float result of the marked width.
// A mark beyond the parameters, or words that do not fit the program, return
// an error wrapping ir.ErrInvalidProgram.
func withFloats(p *ir.SealedProgram, floats uint64) (*ir.SealedProgram, error) {
	if floats == 0 {
		return p, nil
	}
	sig := p.Signature()
	for i := len(sig.Params); i < 62; i++ {
		if floats&fArg(i) != 0 {
			return nil, fmt.Errorf("float mark %d beyond %d parameters: %w", i, len(sig.Params), ir.ErrInvalidProgram)
		}
	}
	for i := range sig.Params {
		if floats&fArg(i) != 0 {
			sig.Params[i].Kind = abi.WordFloat
		}
	}
	sig.Results = nil
	if bits := fResultBits(floats); bits != 0 {
		sig.Results = []abi.Word{{Kind: abi.WordFloat, Bits: bits}}
	}
	return withSignature(p, sig)
}

// withSignature returns p with the entry Signature sig.
func withSignature(p *ir.SealedProgram, sig abi.Signature) (*ir.SealedProgram, error) {
	q := p.Clone()
	q.Signature = sig.Clone()
	return ir.SealOwned(q)
}

// paramCount counts p's entry parameters.
func paramCount(p *ir.Program) int {
	n := 0
	for i := range p.Instructions {
		if p.Instructions[i].Op == ir.OpParam {
			n++
		}
	}
	return n
}

// wordsSignature is n WordUnsigned parameters of bits each and one 64-bit
// WordUnsigned result.
func wordsSignature(n int, bits uint8) abi.Signature {
	sig := abi.Signature{Params: make([]abi.Word, n), Results: []abi.Word{{Bits: 64}}}
	for i := range sig.Params {
		sig.Params[i] = abi.Word{Bits: bits}
	}
	return sig
}

// nativeSignature is wordsSignature with the host's native word.
func nativeSignature(n int) abi.Signature { return wordsSignature(n, uint8(strconv.IntSize)) }
