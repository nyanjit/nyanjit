package foreign

import (
	"reflect"
	"runtime"
	"strconv"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
)

// ForeignFunc is a C ABI scalar function target. A callback created with
// RegisterCallback is retained by purego for the process lifetime.
type ForeignFunc struct {
	address  uintptr
	sig      abi.Signature
	effect   *abi.CallEffect
	callback any
}

// New describes an externally managed C ABI function pointer with signature
// sig: the caller must ensure the target takes and returns the words sig
// lists. WordFloat words are binary32 or binary64 values that travel in
// floating point registers, as in Builder.Call. A nil effect uses the
// conservative platform C ABI call contract; a supplied effect must list the
// same Signature, or none when sig has no WordFloat word. More parameter
// words than abi.MaxArguments, more than eight WordFloat words, a
// WordPointer, more than one result word or a malformed word return
// backend.ErrInvalidFunction.
func New(address uintptr, sig abi.Signature, effect *abi.CallEffect) (ForeignFunc, error) {
	if address == 0 || len(sig.Params) > abi.MaxArguments() || !validSignature(sig) {
		return ForeignFunc{}, backend.ErrInvalidFunction
	}
	var copyEffect *abi.CallEffect
	if effect != nil {
		listed := len(effect.Signature.Params) != 0 || len(effect.Signature.Results) != 0
		if listed && !effect.Signature.Equal(sig) || !listed && hasFloat(sig) {
			return ForeignFunc{}, backend.ErrInvalidFunction
		}
		value := effect.Clone()
		value.Signature = sig.Clone()
		copyEffect = &value
	}
	return ForeignFunc{address: address, sig: sig.Clone(), effect: copyEffect}, nil
}

// validSignature checks sig's words for a C call: integers and floats of
// valid widths, at most eight floats and at most one result word.
func validSignature(sig abi.Signature) bool {
	floats := 0
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			switch w.Kind {
			case abi.WordUnsigned, abi.WordSigned:
				if w.Bits != 8 && w.Bits != 16 && w.Bits != 32 && w.Bits != 64 {
					return false
				}
			case abi.WordFloat:
				if w.Bits != 32 && w.Bits != 64 {
					return false
				}
			default:
				return false
			}
		}
	}
	for _, w := range sig.Params {
		if w.Kind == abi.WordFloat {
			floats++
		}
	}
	return floats <= 8 && len(sig.Results) <= 1
}

// hasFloat reports whether sig lists a WordFloat word.
func hasFloat(sig abi.Signature) bool {
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			if w.Kind == abi.WordFloat {
				return true
			}
		}
	}
	return false
}

// RegisterCallback registers a Go function as a C ABI callback. Arguments
// and the single result must be uintptr; the function must not be variadic.
// Registration is process-long because purego has no unregister API.
func RegisterCallback(fn any) (ForeignFunc, error) {
	if fn == nil {
		return ForeignFunc{}, backend.ErrInvalidFunction
	}
	typeOf := reflect.TypeOf(fn)
	if typeOf.Kind() != reflect.Func || reflect.ValueOf(fn).IsNil() || typeOf.IsVariadic() ||
		typeOf.NumIn() > abi.MaxArguments() || typeOf.NumOut() != 1 || typeOf.Out(0).Kind() != reflect.Uintptr {
		return ForeignFunc{}, backend.ErrInvalidFunction
	}
	for i := 0; i < typeOf.NumIn(); i++ {
		if typeOf.In(i).Kind() != reflect.Uintptr {
			return ForeignFunc{}, backend.ErrInvalidFunction
		}
	}
	address, err := execution.RegisterForeignCallback(fn)
	if err != nil {
		return ForeignFunc{}, backend.ErrInvalidFunction
	}
	word := abi.Word{Bits: uint8(strconv.IntSize)}
	sig := abi.Signature{Params: make([]abi.Word, typeOf.NumIn()), Results: []abi.Word{word}}
	for i := range sig.Params {
		sig.Params[i] = word
	}
	return ForeignFunc{address: address, sig: sig, callback: fn}, nil
}

// Call emits a call to a signature-checked C ABI target. Each argument is a
// Value of its Signature word's width; a WordFloat argument holds the IEEE
// bit pattern, and a float result is a Value of its width. A target without
// result words returns the zero Value.
func Call(b *nyanjit.Builder, target ForeignFunc, args ...nyanjit.Value) (nyanjit.Value, error) {
	if target.address == 0 {
		return nyanjit.Value{}, backend.ErrInvalidFunction
	}
	if len(args) != len(target.sig.Params) {
		return nyanjit.Value{}, execution.ErrArity
	}
	if runtime.GOARCH == "386" {
		// The 386 builder's C boundary uses uint64 stack slots and EDX:EAX
		// results, while ForeignFunc describes uintptr signatures.
		return nyanjit.Value{}, execution.ErrUnsupported
	}
	if b == nil {
		return nyanjit.Value{}, backend.ErrInvalidFunction
	}
	address := b.ConstNative(uint64(target.address))
	var results []nyanjit.Value
	if target.effect != nil {
		results = b.CallWithEffect(address, *target.effect, args...)
	} else {
		results = b.Call(abi.C, address, target.sig, args...)
	}
	if len(results) == 0 {
		return nyanjit.Value{}, nil
	}
	return results[0], nil
}
