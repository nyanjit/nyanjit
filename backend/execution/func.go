package execution

import (
	"errors"
	"reflect"
	"runtime"
	"slices"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// ErrSignature means a Go function type does not match a generated entry.
var ErrSignature = errors.New("execution: Go function signature does not match code")

// funcval mirrors the runtime's closure layout: a func value points to a
// record whose first word is the code address. Generated code has no
// captured variables, so it ignores the closure context register.
type funcval struct {
	fn    uintptr
	owner *Code
}

// Func sets the function variable addressed by fptr to call c's entry directly,
// without the Call trampoline. fptr must be a non-nil pointer to a function
// variable; invalid destinations return ErrSignature. On error, its value is
// unchanged. The code must use the Go ABI with no workspace (StackPlatform).
//
// The function type's Signature (SignatureOf) must list
// CodeOptions.Signature's parameter words exactly, kinds included: an int8
// parameter is a WordSigned word and a uint8 one WordUnsigned, a float64 a
// WordFloat, and a pointer a WordPointer, whose exact transferable struct or
// array type PointerParam recorded in ParameterTypes when it has an entry.
// By-value strings, slices, interfaces, structs and one-element arrays are
// their words in Go's register order (WordsOf), pointer-typed components at
// WordPointer words; booleans are rejected. The results must be the result
// words exactly, kinds included; with one result word the signature may
// also return nothing or one integer or float of the word's kind, and an
// integer of another width than the compiled result reads its low bits
// (bits wider than the compiled result are unspecified). Several result
// words need Go 1.26 or 1.27 (see builder.Builder.Call). On 386, Go's ABI0 frame of
// the type must place every word where the entry was compiled to find it
// (a struct's trailing padding can move later words), and one result must
// be a 64-bit value, since the generated epilogue stores both 32-bit words
// of its slot (a binary32 result has no Func signature there).
//
// Func retains c and permanently quarantines its executable mapping. Existing
// function values remain callable after Close; new calls through Code fail.
// Use it where the mapping may live for the process; LeafFunc is the
// reclaimable alternative for a trusted leaf, and Code.Callee serves calls
// that need neither a function value nor that restriction.
// Signatures with pointer words use a checked Go wrapper: nil PointerParam
// aggregates panic with ErrArgumentType before native entry, and the
// arguments remain reachable throughout the native call, including Go
// callbacks. Generated frames have no pointer maps. Callbacks must not
// replace reachable slices whose elements generated code is still using.
func (c *Code) Func(fptr any) error {
	target := reflect.ValueOf(fptr)
	if !target.IsValid() || target.Kind() != reflect.Pointer || target.IsNil() || target.Elem().Kind() != reflect.Func || !target.Elem().CanSet() {
		return ErrSignature
	}
	if c == nil {
		return ErrClosed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entry == 0 || c.state.Load()&codeClosed != 0 {
		return ErrClosed
	}
	switch runtime.GOARCH {
	case "amd64", "arm64", "riscv64", "ppc64le", "386", "loong64":
	default:
		return ErrUnsupported
	}
	if c.options.ABI != abi.Go || c.options.Foreign || c.options.WorkspaceBytes != 0 {
		return ErrInvalidCodeOptions
	}
	typ := target.Elem().Type()
	if err := checkFuncType(typ, c.options); err != nil {
		return err
	}
	// A typed, addressable function word has the same runtime layout as the
	// former generic return value. The funcval owns Code through its typed owner.
	holder := reflect.New(typ)
	*(*unsafe.Pointer)(holder.UnsafePointer()) = unsafe.Pointer(&funcval{fn: c.entry, owner: c})
	native := holder.Elem()
	exposed := native
	// Arguments with pointer words go through a wrapper that keeps them
	// reachable through the native call; PointerParam's aggregates must not
	// be nil.
	hasPointer := slices.Contains(c.options.Signature.Params, abi.Word{Kind: abi.WordPointer, Bits: pointerBits})
	checked := make([]bool, typ.NumIn())
	word := 0
	for i := range typ.NumIn() {
		words, _ := WordsOf(typ.In(i))
		checked[i] = typ.In(i).Kind() == reflect.Pointer && word < len(c.options.ParameterTypes) && c.options.ParameterTypes[word] != nil
		word += len(words)
	}
	if hasPointer {
		exposed = reflect.MakeFunc(typ, func(args []reflect.Value) []reflect.Value {
			for i, arg := range args {
				if checked[i] && arg.IsNil() {
					panic(ErrArgumentType)
				}
			}
			result := native.Call(args)
			runtime.KeepAlive(args)
			return result
		})
	}
	// All validation precedes the only write to the caller's variable.
	c.funcExposed = true
	target.Elem().Set(exposed)
	return nil
}

func checkFuncType(t reflect.Type, options CodeOptions) error {
	return checkFuncTypeFor(runtime.GOARCH, t, options)
}

// checkFuncTypeFor checks Go function type t against an entry with options
// on arch (Func): the words of its parameters (WordsOf) equal the entry's
// parameter words, a pointer parameter with a ParameterTypes entry has that
// exact transferable type, and its results are the entry's result words.
// One result word keeps the older rule: a Go integer of any width for an
// integer word, of the word's kind, or a float of its width. Booleans are
// rejected anywhere: generated code has no bool word. On 386, ABI0 lays out
// Go values by their types, so the word offsets of t's frame must equal
// those the entry was compiled for (go386Offsets), and one result must be a
// 64-bit value, whose slot the entry writes whole.
func checkFuncTypeFor(arch string, t reflect.Type, options CodeOptions) error {
	params := options.Signature.Params
	if t.Kind() != reflect.Func || t.IsVariadic() || len(options.ParameterTypes) != 0 && len(options.ParameterTypes) != len(params) {
		return ErrSignature
	}
	word := 0
	for i := range t.NumIn() {
		in := t.In(i)
		words, err := WordsOf(in)
		if err != nil || hasBool(in) || word+len(words) > len(params) {
			return ErrSignature
		}
		for k, w := range words {
			if hostWord(w) != hostWord(params[word+k]) {
				return ErrSignature
			}
			// A ParameterTypes entry belongs to a PointerParam: one word, a
			// pointer to exactly that transferable aggregate.
			if len(options.ParameterTypes) != 0 && options.ParameterTypes[word+k] != nil && (len(words) != 1 || in != options.ParameterTypes[word+k]) {
				return ErrSignature
			}
		}
		if in.Kind() == reflect.Pointer && len(options.ParameterTypes) != 0 && options.ParameterTypes[word] != nil &&
			!(in.Elem().Kind() == reflect.Struct || in.Elem().Kind() == reflect.Array) || in.Kind() == reflect.Pointer && len(options.ParameterTypes) != 0 && options.ParameterTypes[word] != nil && !transferable(in.Elem()) {
			return ErrSignature
		}
		word += len(words)
	}
	if word != len(params) {
		return ErrSignature
	}
	var results []abi.Word
	for i := range t.NumOut() {
		out := t.Out(i)
		words, err := WordsOf(out)
		if err != nil || hasBool(out) {
			return ErrSignature
		}
		for _, w := range words {
			results = append(results, hostWord(w))
		}
	}
	want := hostSignature(abi.Signature{Results: options.Signature.Results}).Results
	params = hostSignature(abi.Signature{Params: params}).Params
	if len(want) == 0 {
		want = []abi.Word{{Bits: 64}}
	}
	switch {
	case t.NumOut() == 0:
	case len(results) == 1 && len(want) == 1 && t.NumOut() == 1 && (integerKind(t.Out(0).Kind()) || floatKind(t.Out(0).Kind())):
		got := results[0]
		if got.Kind != want[0].Kind || want[0].Kind == abi.WordFloat && got.Bits != want[0].Bits {
			return ErrSignature
		}
	case !slices.Equal(results, want):
		return ErrSignature
	}
	if arch != "386" {
		return nil
	}
	if len(want) == 1 || t.NumOut() == 0 {
		// A 386 Go-ABI entry writes an 8-byte result slot; a narrower or
		// absent result would let it overwrite the caller's frame.
		if t.NumOut() != 1 || t.Out(0).Size() != 8 {
			return ErrSignature
		}
		results = []abi.Word{{Bits: 64}}
	}
	return check386Frame(t, params, results)
}

// check386Frame checks that Go's ABI0 frame for function type t on 386
// places each word where an entry compiled for params and results reads or
// writes it: each value at its type's alignment after the previous one, its
// words at their field offsets, and the results from the next 4-byte
// boundary after the arguments.
func check386Frame(t reflect.Type, params, results []abi.Word) error {
	var goArgs, goResults []int
	at := uintptr(0)
	for i := range t.NumIn() {
		in := t.In(i)
		at = (at + uintptr(in.Align()) - 1) &^ (uintptr(in.Align()) - 1)
		goArgs = appendWordOffsets(goArgs, in, at)
		at += in.Size()
	}
	at = (at + 3) &^ 3
	for i := range t.NumOut() {
		out := t.Out(i)
		at = (at + uintptr(out.Align()) - 1) &^ (uintptr(out.Align()) - 1)
		goResults = appendWordOffsets(goResults, out, at)
		at += out.Size()
	}
	wantArgs, wantResults := go386Offsets(params, results)
	if !slices.Equal(goArgs, wantArgs) || len(results) > 1 && !slices.Equal(goResults, wantResults) {
		return ErrSignature
	}
	return nil
}

// appendWordOffsets appends the frame offsets of the words of a value of
// type t at offset at, in WordsOf's order.
func appendWordOffsets(offsets []int, t reflect.Type, at uintptr) []int {
	switch t.Kind() {
	case reflect.String, reflect.Interface:
		return append(offsets, int(at), int(at)+4)
	case reflect.Slice:
		return append(offsets, int(at), int(at)+4, int(at)+8)
	case reflect.Complex64, reflect.Complex128:
		return append(offsets, int(at), int(at+t.Size()/2))
	case reflect.Array:
		if t.Len() == 1 {
			return appendWordOffsets(offsets, t.Elem(), at)
		}
		return offsets
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			offsets = appendWordOffsets(offsets, f.Type, at+f.Offset)
		}
		return offsets
	}
	return append(offsets, int(at))
}

// go386Offsets returns the 386 ABI0 offsets compile places an entry's
// parameter and result words at (compile's go386Offsets, which this must
// match): each word at its natural alignment, at most 4, after the
// previous one; the results from the next 4-byte boundary.
func go386Offsets(params, results []abi.Word) ([]int, []int) {
	at := 0
	place := func(words []abi.Word) []int {
		var offsets []int
		for _, w := range words {
			size := max(1, int(w.Bits)/8)
			align := min(size, 4)
			at = (at + align - 1) &^ (align - 1)
			offsets = append(offsets, at)
			at += size
		}
		return offsets
	}
	args := place(params)
	at = (at + 3) &^ 3
	return args, place(results)
}

// hasBool reports whether t is or contains a bool, which no word describes:
// a generated result other than 0 or 1 would break Go's bool invariant.
func hasBool(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Bool:
		return true
	case reflect.Array:
		return t.Len() == 1 && hasBool(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if hasBool(t.Field(i).Type) {
				return true
			}
		}
	}
	return false
}

func floatKind(kind reflect.Kind) bool { return kind == reflect.Float32 || kind == reflect.Float64 }

func integerKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	}
	return false
}
