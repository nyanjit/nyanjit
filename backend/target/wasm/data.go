package wasm

import (
	"encoding/binary"
	"strings"
)

// NyanJIT's own symbols, which a module brings in itself when its code
// refers to them: the math functions' table, a data symbol, and the
// software floating-point functions (softfloat.go).

// mathPi4 is the data symbol of the math functions' table: the binary
// digits of 4/π, as compile's math expansions read them (ir.MathPi4Symbol;
// compile's TestWasmMathTable checks that the copies agree).
const mathPi4 = "__nyanjit_math_pi4"

// reservedPrefix begins the names of NyanJIT's own symbols, which a
// module refuses for its functions.
const reservedPrefix = "__nyanjit_"

// pi4 holds the binary digits of 4/π: 4/π = Σ pi4[i]·2^(-64i), from Go's
// math/trig_reduce.go.
var pi4 = [...]uint64{
	0x0000000000000001,
	0x45f306dc9c882a53,
	0xf84eafa3ea69bb81,
	0xb6c52b3278872083,
	0xfca2c757bd778ac3,
	0x6e48dc74849ba5c0,
	0x0c925dd413a32439,
	0xfc3bd63962534e7d,
	0xd1046bea5d768909,
	0xd338e04d68befc82,
	0x7323ac7306a673e9,
	0x3908bf177bf25076,
	0x3ff12fffbc0b301f,
	0xde5e2316b414da3e,
	0xda6cfd9e4f96136e,
	0x9e8c7ecd3cbfd45a,
	0xea4f758fd7cbe2f6,
	0x7a0e73ef14a525d4,
	0xd7f6bf623f1aba10,
	0xac06608df8f6d757,
}

// dataSymbol returns the bytes and log2 alignment of one of NyanJIT's data
// symbols, if name is one.
func dataSymbol(name string) ([]byte, uint32, bool) {
	if name != mathPi4 {
		return nil, 0, false
	}
	out := make([]byte, 0, 8*len(pi4))
	for _, word := range pi4 {
		out = binary.LittleEndian.AppendUint64(out, word)
	}
	return out, 3, true
}

// reserved reports whether name is one of NyanJIT's own names.
func reserved(name string) bool { return strings.HasPrefix(name, reservedPrefix) }

// placedData is a data symbol placed in memory: its name, its bytes and
// their address, or in an object the offset into its segment.
type placedData struct {
	name    string
	bytes   []byte
	align   uint32
	address uint32
}

// layoutData places the data symbols names at the start of the reserved
// area, each at its alignment, and returns them with the end of the last.
func (m *Module) layoutData(names []string) ([]placedData, uint64, error) {
	at := uint64(m.ReservedAt)
	var placed []placedData
	for _, name := range names {
		bytes, align, ok := dataSymbol(name)
		if !ok {
			return nil, 0, invalid("data symbol %q is unknown", name)
		}
		at = (at + 1<<align - 1) &^ (1<<align - 1)
		placed = append(placed, placedData{name: name, bytes: bytes, align: align, address: uint32(at)})
		at += uint64(len(bytes))
	}
	return placed, at, nil
}

// dataSection returns a data section's body: one active segment of memory
// 0 per symbol, at its address.
func dataSection(placed []placedData) []byte {
	b := appendULEB(nil, uint64(len(placed)))
	for _, d := range placed {
		b = append(b, 0, byte(I32Const))
		b = appendSLEB(b, int64(int32(d.address)))
		b = append(b, byte(End))
		b = appendULEB(b, uint64(len(d.bytes)))
		b = append(b, d.bytes...)
	}
	return b
}
