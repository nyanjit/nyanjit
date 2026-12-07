package execution

import (
	"math"
	"reflect"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// CallResults invokes the entry with raw native ABI argument words, as Call
// does, and stores its result words in results: one native word per result
// word (two for a 64-bit word on 386), narrow integers extended by kind.
// ErrResultWidth when len(results) differs from the entry's result words.
//
// An entry of one result word, or a C entry's 128-bit result, takes Call's
// and CallPair's path. A Go entry of several result words is called as a Go
// function of its Signature's types, as Func would expose it, so it must
// not need a workspace (ErrInvalidCodeOptions otherwise). Like Call, it
// does not check pointer validity: WordPointer words travel as raw words,
// and a pointer result is a uintptr the collector does not see; pass
// arguments through Words to keep their roots alive.
//
//go:uintptrescapes
func (c *Code) CallResults(results []uintptr, args ...uintptr) error {
	if c == nil || c.entry == 0 {
		return ErrClosed
	}
	sig := c.options.Signature
	words := 0
	for _, w := range sig.Results {
		words += nativeWords(w)
	}
	if len(sig.Results) == 0 {
		words = nativeWords(abi.Word{Bits: 64})
	}
	if len(results) != words {
		return ErrResultWidth
	}
	if len(sig.Results) <= 1 || len(sig.Results) == 2 && c.options.ABI == abi.C {
		lo, hi, err := c.call(true, args)
		if err != nil {
			return err
		}
		results[0] = lo
		if len(results) > 1 {
			results[1] = hi
		}
		return nil
	}
	if c.options.ABI != abi.Go || c.options.Foreign || c.options.WorkspaceBytes != 0 {
		return ErrInvalidCodeOptions
	}
	if len(args) != c.argumentWords() {
		return ErrArity
	}
	if !c.beginCall() {
		return ErrClosed
	}
	defer c.endCall()
	typ, in, err := callResultsFunc(sig, args)
	if err != nil {
		return err
	}
	holder := reflect.New(typ)
	*(*unsafe.Pointer)(holder.UnsafePointer()) = unsafe.Pointer(&funcval{fn: c.entry, owner: c})
	out := holder.Elem().Call(in)
	k := 0
	for i, w := range sig.Results {
		v := out[i]
		var x uint64
		switch {
		case w.Kind == abi.WordFloat && w.Bits == 32:
			// Not v.Float: a float32 to float64 conversion quiets a
			// signaling NaN, and riscv64 makes any NaN canonical.
			x = uint64(math.Float32bits(v.Interface().(float32)))
		case w.Kind == abi.WordFloat:
			x = math.Float64bits(v.Float())
		case v.CanInt():
			x = uint64(v.Int())
		default:
			x = v.Uint()
		}
		results[k] = uintptr(x)
		k++
		if nativeWords(w) == 2 {
			results[k] = uintptr(x >> 32)
			k++
		}
	}
	return nil
}

// callResultsFunc returns the Go function type of sig, a raw word type per
// word (WordPointer as uintptr), and args as its argument values.
func callResultsFunc(sig abi.Signature, args []uintptr) (reflect.Type, []reflect.Value, error) {
	types := func(words []abi.Word) []reflect.Type {
		out := make([]reflect.Type, len(words))
		for i, w := range words {
			out[i] = wordType(w)
		}
		return out
	}
	typ := reflect.FuncOf(types(sig.Params), types(sig.Results), false)
	in := make([]reflect.Value, len(sig.Params))
	k := 0
	for i, w := range sig.Params {
		x := uint64(args[k])
		k++
		if nativeWords(w) == 2 {
			x |= uint64(args[k]) << 32
			k++
		}
		v := reflect.New(typ.In(i)).Elem()
		switch {
		case w.Kind == abi.WordFloat && w.Bits == 32:
			v.Set(reflect.ValueOf(math.Float32frombits(uint32(x))))
		case w.Kind == abi.WordFloat:
			v.SetFloat(math.Float64frombits(x))
		case v.CanInt():
			v.SetInt(int64(x << (64 - w.Bits) >> (64 - w.Bits)))
		default:
			v.SetUint(x)
		}
		in[i] = v
	}
	return typ, in, nil
}

// wordType is the Go type of a raw word w: an unsigned or signed integer of
// its width, a float, or uintptr for a WordPointer.
func wordType(w abi.Word) reflect.Type {
	switch w.Kind {
	case abi.WordFloat:
		if w.Bits == 32 {
			return reflect.TypeFor[float32]()
		}
		return reflect.TypeFor[float64]()
	case abi.WordPointer:
		return reflect.TypeFor[uintptr]()
	case abi.WordSigned:
		return [...]reflect.Type{reflect.TypeFor[int8](), reflect.TypeFor[int16](), reflect.TypeFor[int32](), reflect.TypeFor[int64]()}[widthIndex(w.Bits)]
	}
	return [...]reflect.Type{reflect.TypeFor[uint8](), reflect.TypeFor[uint16](), reflect.TypeFor[uint32](), reflect.TypeFor[uint64]()}[widthIndex(w.Bits)]
}

func widthIndex(bits uint8) int {
	switch bits {
	case 8:
		return 0
	case 16:
		return 1
	case 32:
		return 2
	}
	return 3
}
