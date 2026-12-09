package execution

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

func TestWordsOfScalars(t *testing.T) {
	native := abi.NativeWidth // WordsOf gives native words
	pointer := abi.Word{Kind: abi.WordPointer, Bits: native}
	type pair struct {
		A int16
		B float32
	}
	for _, test := range []struct {
		typ  reflect.Type
		want []abi.Word
	}{
		{reflect.TypeFor[int8](), []abi.Word{{Kind: abi.WordSigned, Bits: 8}}},
		{reflect.TypeFor[int16](), []abi.Word{{Kind: abi.WordSigned, Bits: 16}}},
		{reflect.TypeFor[int32](), []abi.Word{{Kind: abi.WordSigned, Bits: 32}}},
		{reflect.TypeFor[int64](), []abi.Word{{Kind: abi.WordSigned, Bits: 64}}},
		{reflect.TypeFor[int](), []abi.Word{{Kind: abi.WordSigned, Bits: native}}},
		{reflect.TypeFor[uint8](), []abi.Word{{Bits: 8}}},
		{reflect.TypeFor[uint16](), []abi.Word{{Bits: 16}}},
		{reflect.TypeFor[uint32](), []abi.Word{{Bits: 32}}},
		{reflect.TypeFor[uint64](), []abi.Word{{Bits: 64}}},
		{reflect.TypeFor[uint](), []abi.Word{{Bits: native}}},
		{reflect.TypeFor[uintptr](), []abi.Word{{Bits: native}}},
		{reflect.TypeFor[bool](), []abi.Word{{Bits: 8}}},
		{reflect.TypeFor[float32](), []abi.Word{{Kind: abi.WordFloat, Bits: 32}}},
		{reflect.TypeFor[float64](), []abi.Word{{Kind: abi.WordFloat, Bits: 64}}},
		{reflect.TypeFor[complex64](), []abi.Word{{Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordFloat, Bits: 32}}},
		{reflect.TypeFor[unsafe.Pointer](), []abi.Word{pointer}},
		{reflect.TypeFor[*int](), []abi.Word{pointer}},
		{reflect.TypeFor[map[int]int](), []abi.Word{pointer}},
		{reflect.TypeFor[func()](), []abi.Word{pointer}},
		{reflect.TypeFor[string](), []abi.Word{pointer, {Bits: native}}},
		{reflect.TypeFor[error](), []abi.Word{pointer, pointer}},
		{reflect.TypeFor[[]byte](), []abi.Word{pointer, {Bits: native}, {Bits: native}}},
		{reflect.TypeFor[pair](), []abi.Word{{Kind: abi.WordSigned, Bits: 16}, {Kind: abi.WordFloat, Bits: 32}}},
		{reflect.TypeFor[[1]uint32](), []abi.Word{{Bits: 32}}},
		{reflect.TypeFor[struct {
			A [0]int
			B uint8
		}](), []abi.Word{{Bits: 8}}},
	} {
		got, err := WordsOf(test.typ)
		if err != nil || !abi.Signature.Equal(abi.Signature{Params: got}, abi.Signature{Params: test.want}) {
			t.Errorf("WordsOf(%s) = %v, %v; want %v", test.typ, got, err, test.want)
		}
	}
	for _, typ := range []reflect.Type{nil, reflect.TypeFor[[2]uint64](), reflect.TypeFor[struct{}](), reflect.TypeFor[[0]int](), reflect.TypeFor[struct{ A [3]byte }]()} {
		if got, err := WordsOf(typ); !errors.Is(err, ErrSignature) {
			t.Errorf("WordsOf(%v) = %v, %v; want ErrSignature", typ, got, err)
		}
	}
}

func TestSignatureOf(t *testing.T) {
	sig, err := SignatureOf(reflect.TypeFor[func(int8, *uint64, float32) (uint16, error)]())
	native := abi.NativeWidth
	want := abi.Signature{
		Params:  []abi.Word{{Kind: abi.WordSigned, Bits: 8}, {Kind: abi.WordPointer, Bits: native}, {Kind: abi.WordFloat, Bits: 32}},
		Results: []abi.Word{{Bits: 16}, {Kind: abi.WordPointer, Bits: native}, {Kind: abi.WordPointer, Bits: native}},
	}
	if err != nil || !sig.Equal(want) {
		t.Fatalf("SignatureOf = %+v, %v", sig, err)
	}
	for _, typ := range []reflect.Type{nil, reflect.TypeFor[int](), reflect.TypeFor[func(...int)](), reflect.TypeFor[func([2]int)](), reflect.TypeFor[func() [4]byte]()} {
		if _, err := SignatureOf(typ); !errors.Is(err, ErrSignature) {
			t.Errorf("SignatureOf(%v): %v", typ, err)
		}
	}
}

// Func compares signedness strictly: an int8 parameter needs a WordSigned
// word and a uint8 one a WordUnsigned word, at every width.
func TestFuncSignednessIsStrict(t *testing.T) {
	native := uint8(strconv.IntSize)
	signed := CodeOptions{Signature: abi.Signature{Params: []abi.Word{{Kind: abi.WordSigned, Bits: 8}, {Kind: abi.WordSigned, Bits: native}}, Results: []abi.Word{{Kind: abi.WordSigned, Bits: 32}}}}
	unsigned := CodeOptions{Signature: abi.Signature{Params: []abi.Word{{Bits: 8}, {Bits: native}}, Results: []abi.Word{{Bits: 32}}}}
	for _, test := range []struct {
		typ     reflect.Type
		options CodeOptions
		ok      bool
	}{
		{reflect.TypeFor[func(int8, int) int32](), signed, true},
		{reflect.TypeFor[func(int8, int) int64](), signed, true},
		{reflect.TypeFor[func(int8, int)](), signed, true},
		{reflect.TypeFor[func(uint8, uint) uint32](), unsigned, true},
		{reflect.TypeFor[func(uint8, int) int32](), signed, false},
		{reflect.TypeFor[func(int8, uint) int32](), signed, false},
		{reflect.TypeFor[func(int8, int) uint32](), signed, false},
		{reflect.TypeFor[func(int8, uint) uint32](), unsigned, false},
		{reflect.TypeFor[func(uint8, int) uint32](), unsigned, false},
		{reflect.TypeFor[func(uint8, uint) int32](), unsigned, false},
		{reflect.TypeFor[func(int16, int) int32](), signed, false},
	} {
		err := checkFuncTypeFor("amd64", test.typ, test.options)
		if test.ok && err != nil || !test.ok && !errors.Is(err, ErrSignature) {
			t.Errorf("%s with %+v: %v", test.typ, test.options.Signature, err)
		}
	}
}
