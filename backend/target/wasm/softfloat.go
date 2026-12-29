package wasm

import (
	_ "embed"
	"encoding/binary"
	"sync"
)

// The software floating-point functions WebAssembly needs: fused
// multiply-add, which 2.0 has no instruction for (design section 3). They
// are lowered for Wasm from the recipes of builder/softfloat.go by
// builder's TestWasmSoftfloatFunctions (go test ./builder -run
// TestWasmSoftfloatFunctions -update), which also checks that this file is
// current. Their operands and result are 64-bit bit patterns, so each is
// of type (i64, ...) -> i64; they touch no memory, make no calls and have
// no relocations.
//
// The format, little-endian: a uint32 count, then per function a uint16
// name length, the name, a byte count of parameters and their value types,
// a byte count of results and theirs, a uint32 code length and the code
// (locals and body, without the size).
//
//go:embed softfloat_functions.bin
var softfloatData []byte

// softfloatFunc is one software floating-point function.
type softfloatFunc struct {
	typ  funcType
	code []byte
}

var softfloatTable = sync.OnceValue(func() map[string]softfloatFunc {
	table := map[string]softfloatFunc{}
	data := softfloatData
	take := func(n int) []byte {
		if n > len(data) {
			panic("wasm: truncated softfloat_functions.bin")
		}
		b := data[:n]
		data = data[n:]
		return b
	}
	if len(data) == 0 {
		return table
	}
	count := binary.LittleEndian.Uint32(take(4))
	for range count {
		name := string(take(int(binary.LittleEndian.Uint16(take(2)))))
		var typ funcType
		for _, list := range []*[]ValType{&typ.params, &typ.results} {
			for _, v := range take(int(take(1)[0])) {
				*list = append(*list, ValType(v))
			}
		}
		code := take(int(binary.LittleEndian.Uint32(take(4))))
		table[name] = softfloatFunc{typ: typ, code: code}
	}
	if len(data) != 0 {
		panic("wasm: trailing bytes in softfloat_functions.bin")
	}
	return table
})

// softfloatFunction returns the software floating-point function name, if
// it is one.
func softfloatFunction(name string) (softfloatFunc, bool) {
	f, ok := softfloatTable()[name]
	return f, ok
}
