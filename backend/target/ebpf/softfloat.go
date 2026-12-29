package ebpf

import (
	_ "embed"
	"encoding/binary"
	"sync"
)

// The software floating-point functions, lowered for eBPF from the
// recipes of builder/softfloat.go by builder's TestEBPFSoftfloatFunctions
// (go test ./builder -run TestEBPFSoftfloatFunctions -update), which also
// checks that this file is current. They are pure leaves: their operands
// and result are 64-bit bit patterns in r1-r3 and r0, they touch no memory
// and make no calls.
//
// The format, little-endian: a uint32 count, then per function a uint16
// name length, the name, a uint16 frame size in bytes, a uint32 code
// length and the code.
//
//go:embed softfloat_functions.bin
var softfloatData []byte

var softfloatTable = sync.OnceValue(func() map[string]LinkFunction {
	table := map[string]LinkFunction{}
	data := softfloatData
	take := func(n int) []byte {
		if n > len(data) {
			panic("ebpf: truncated softfloat_functions.bin")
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
		stack := int(binary.LittleEndian.Uint16(take(2)))
		code := take(int(binary.LittleEndian.Uint32(take(4))))
		table[name] = LinkFunction{Name: name, Code: code, StackBytes: stack}
	}
	if len(data) != 0 {
		panic("ebpf: trailing bytes in softfloat_functions.bin")
	}
	return table
})

// softfloatFunction is the software floating-point function name, if it
// is one.
func softfloatFunction(name string) (LinkFunction, bool) {
	f, ok := softfloatTable()[name]
	return f, ok
}
