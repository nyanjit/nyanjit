package execution

import (
	"encoding/binary"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// Entry boundaries are described by CodeOptions.Signature. The helpers
// below derive what the call paths need from it.

const (
	// floatResult32 and floatResult64 mark a float result in floatMarks.
	floatResult32 uint64 = 1 << 62
	floatResult64 uint64 = 1 << 63
)

// arity is the number of entry parameter words.
func (o *CodeOptions) arity() int { return len(o.Signature.Params) }

// argumentWords is the native word count of the entry parameters: two for a
// 64-bit word on a 32-bit host, otherwise one.
func (o *CodeOptions) argumentWords() int {
	words := 0
	for _, w := range o.Signature.Params {
		words += nativeWords(w)
	}
	return words
}

// resultWords is the number of result words, one when Results is empty.
func (o *CodeOptions) resultWords() int { return max(1, len(o.Signature.Results)) }

// floatParam reports whether parameter i travels in an FP register.
func (o *CodeOptions) floatParam(i int) bool { return o.Signature.Params[i].Kind == abi.WordFloat }

// floatResultBits is the width of a float result, or zero.
func (o *CodeOptions) floatResultBits() uint8 {
	if len(o.Signature.Results) == 1 && o.Signature.Results[0].Kind == abi.WordFloat {
		return o.Signature.Results[0].Bits
	}
	return 0
}

// hasFloats reports whether any parameter or result word is a WordFloat.
func (o *CodeOptions) hasFloats() bool { return floatMarks(o.Signature) != 0 }

// floatMarks packs sig's float words: bit i marks parameter i, and
// floatResult32 or floatResult64 a float result.
func floatMarks(sig abi.Signature) uint64 {
	var marks uint64
	for i, w := range sig.Params {
		if w.Kind == abi.WordFloat && i < 62 {
			marks |= 1 << i
		}
	}
	if len(sig.Results) != 0 && sig.Results[0].Kind == abi.WordFloat {
		marks |= floatResult64
		if sig.Results[0].Bits == 32 {
			marks ^= floatResult64 | floatResult32
		}
	}
	return marks
}

// nativeWords is the number of native words w occupies on this host.
func nativeWords(w abi.Word) int {
	if strconv.IntSize == 32 && w.Bits == 64 {
		return 2
	}
	return 1
}

// pointerBits is the host's pointer width.
const pointerBits = uint8(unsafe.Sizeof(uintptr(0)) * 8)

// hostWord returns w with a NativeWidth integer or pointer width replaced
// by this host's pointer width.
func hostWord(w abi.Word) abi.Word {
	if w.Bits == abi.NativeWidth && w.Kind != abi.WordFloat {
		w.Bits = pointerBits
	}
	return w
}

// hostSignature returns sig with its NativeWidth words at this host's
// pointer width: sig itself when it has none, else a copy.
func hostSignature(sig abi.Signature) abi.Signature {
	native := func(w abi.Word) bool { return w.Bits == abi.NativeWidth }
	if !slices.ContainsFunc(sig.Params, native) && !slices.ContainsFunc(sig.Results, native) {
		return sig
	}
	sig = sig.Clone()
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for i := range words {
			words[i] = hostWord(words[i])
		}
	}
	return sig
}

// validWord reports whether w is well formed on this host.
func validWord(w abi.Word) bool {
	switch w.Kind {
	case abi.WordUnsigned, abi.WordSigned:
		return w.Bits == 8 || w.Bits == 16 || w.Bits == 32 || w.Bits == 64
	case abi.WordFloat:
		return w.Bits == 32 || w.Bits == 64
	case abi.WordPointer:
		return w.Bits == pointerBits
	}
	return false
}

// validSignature checks options.Signature: well-formed words within the
// host's entry limits, at most eight float parameters, a pointer result
// only for Go, and at most one result word except the two 64-bit words of
// a 128-bit C result on a 64-bit host and a Go entry's several results
// within Go's registers (on 386 its ABI0 result area).
func validSignature(options CodeOptions) bool {
	sig := options.Signature
	if len(sig.Params) > abi.MaxArgumentsFor(runtime.GOARCH) || options.argumentWords() > MaxArgumentWords {
		return false
	}
	if len(sig.Results) > 1 && options.ABI == abi.Go {
		if options.Foreign {
			return false
		}
		if _, err := abi.ClassifyEntry(runtime.GOARCH, abi.Go, abi.Signature{Results: sig.Results}); err != nil {
			return false
		}
	} else if len(sig.Results) > 2 {
		return false
	}
	floats := 0
	for _, w := range sig.Params {
		if !validWord(w) {
			return false
		}
		if w.Kind == abi.WordFloat {
			floats++
		}
	}
	for _, w := range sig.Results {
		if !validWord(w) || w.Kind == abi.WordPointer && options.ABI != abi.Go {
			return false
		}
	}
	if len(sig.Results) == 2 && options.ABI != abi.Go {
		pair := sig.Results[0] == abi.Word{Bits: 64} && sig.Results[1] == abi.Word{Bits: 64}
		switch {
		case !pair || options.ABI != abi.C || options.Foreign:
			return false
		case runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" && runtime.GOARCH != "riscv64" && runtime.GOARCH != "ppc64le" && runtime.GOARCH != "loong64":
			return false
		}
	}
	return floats <= maxFloatArguments
}

// WordsOf returns the words a value of type t occupies in Go's register ABI
// on this host, in assignment order. It returns ErrSignature for a type Go
// assigns to the stack (an array longer than one, a zero-size type) and for
// types with no word form (complex numbers are two WordFloat words).
//
// Integers are WordSigned or WordUnsigned by their kind (a bool is an 8-bit
// WordUnsigned); pointers, unsafe.Pointer, maps, channels and functions are
// one WordPointer; a string is a WordPointer and a WordUnsigned length; an
// interface two WordPointers; a slice a WordPointer and two WordUnsigned
// lengths; a struct its fields in order and an array of one its element.
// int, uint, uintptr and pointer-shaped words (pointers, lengths and
// interface words) have Bits NativeWidth, the width of the IR's native
// values (abi.NativeWidth), which execution reads as this host's pointer
// width.
func WordsOf(t reflect.Type) ([]abi.Word, error) {
	if t == nil || t.Size() == 0 {
		return nil, ErrSignature
	}
	return appendWords(nil, t)
}

func appendWords(words []abi.Word, t reflect.Type) ([]abi.Word, error) {
	native := abi.NativeWidth
	pointer := abi.Word{Kind: abi.WordPointer, Bits: native}
	switch t.Kind() {
	case reflect.Bool, reflect.Uint8:
		return append(words, abi.Word{Bits: 8}), nil
	case reflect.Uint16:
		return append(words, abi.Word{Bits: 16}), nil
	case reflect.Uint32:
		return append(words, abi.Word{Bits: 32}), nil
	case reflect.Uint64:
		return append(words, abi.Word{Bits: 64}), nil
	case reflect.Uint, reflect.Uintptr:
		return append(words, abi.Word{Bits: native}), nil
	case reflect.Int:
		return append(words, abi.Word{Kind: abi.WordSigned, Bits: native}), nil
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return append(words, abi.Word{Kind: abi.WordSigned, Bits: uint8(t.Size() * 8)}), nil
	case reflect.Float32, reflect.Float64:
		return append(words, abi.Word{Kind: abi.WordFloat, Bits: uint8(t.Size() * 8)}), nil
	case reflect.Complex64, reflect.Complex128:
		w := abi.Word{Kind: abi.WordFloat, Bits: uint8(t.Size() * 4)}
		return append(words, w, w), nil
	case reflect.Pointer, reflect.UnsafePointer, reflect.Map, reflect.Chan, reflect.Func:
		return append(words, pointer), nil
	case reflect.String:
		return append(words, pointer, abi.Word{Bits: native}), nil
	case reflect.Interface:
		return append(words, pointer, pointer), nil
	case reflect.Slice:
		return append(words, pointer, abi.Word{Bits: native}, abi.Word{Bits: native}), nil
	case reflect.Array:
		switch t.Len() {
		case 0:
			return words, nil
		case 1:
			return appendWords(words, t.Elem())
		}
		return nil, ErrSignature
	case reflect.Struct:
		var err error
		for i := range t.NumField() {
			if words, err = appendWords(words, t.Field(i).Type); err != nil {
				return nil, err
			}
		}
		return words, nil
	}
	return nil, ErrSignature
}

// SignatureOf returns the Signature of function type t: the words of its
// parameters and of its results, each from WordsOf.
func SignatureOf(t reflect.Type) (abi.Signature, error) {
	if t == nil || t.Kind() != reflect.Func || t.IsVariadic() {
		return abi.Signature{}, ErrSignature
	}
	var sig abi.Signature
	for i := range t.NumIn() {
		words, err := WordsOf(t.In(i))
		if err != nil {
			return abi.Signature{}, err
		}
		sig.Params = append(sig.Params, words...)
	}
	for i := range t.NumOut() {
		words, err := WordsOf(t.Out(i))
		if err != nil {
			return abi.Signature{}, err
		}
		sig.Results = append(sig.Results, words...)
	}
	return sig, nil
}

// packGo386 rewrites slots, one native word per 32-bit or narrower parameter
// word of params and two per 64-bit one, into the 386 Go ABI0 frame those
// words make (go386Offsets): narrow words packed at their offsets, each
// zero-extended from its width. It returns the frame's argument words. The
// layout only differs from one word per slot when narrow words are adjacent.
func packGo386(params []abi.Word, slots *ArgumentWords) int {
	offsets, _ := go386Offsets(params, nil)
	words := 0
	packed := false
	for k, w := range params {
		packed = packed || offsets[k] != 4*words
		words += nativeWords(w)
	}
	end := 0
	if len(params) != 0 {
		end = offsets[len(params)-1] + max(1, int(params[len(params)-1].Bits)/8)
	}
	if !packed {
		return words
	}
	var frame [MaxArgumentWords * 4]byte
	slot := 0
	for k, w := range params {
		off := offsets[k]
		switch {
		case w.Bits == 64 && nativeWords(w) == 2:
			binary.LittleEndian.PutUint32(frame[off:], uint32(slots[slot]))
			binary.LittleEndian.PutUint32(frame[off+4:], uint32(slots[slot+1]))
		case w.Bits == 32:
			binary.LittleEndian.PutUint32(frame[off:], uint32(slots[slot]))
		case w.Bits == 16:
			binary.LittleEndian.PutUint16(frame[off:], uint16(slots[slot]))
		default:
			frame[off] = byte(slots[slot])
		}
		slot += nativeWords(w)
	}
	n := (end + 3) / 4
	for i := range slot {
		if i < n {
			slots[i] = uintptr(binary.LittleEndian.Uint32(frame[4*i:]))
		} else {
			slots[i] = 0
		}
	}
	return n
}
