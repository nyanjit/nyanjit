package wasm

import (
	"strings"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// Opcode is a WebAssembly instruction: the opcode byte, or for prefixed
// instructions (0xFC, 0xFD) the prefix in the high byte and the subopcode's
// value (encoded as a LEB128 u32) in the low 24 bits.
type Opcode uint32

// ValType is a value type: I32, I64, F32, F64, V128, FuncRef, ExternRef.
type ValType byte

// The value types, with their binary encodings.
const (
	I32       ValType = 0x7f
	I64       ValType = 0x7e
	F32       ValType = 0x7d
	F64       ValType = 0x7c
	V128      ValType = 0x7b
	FuncRef   ValType = 0x70
	ExternRef ValType = 0x6f
)

// BlockType is a block's type: empty, one value type, or a type index.
type BlockType struct {
	Value ValType // when Type is not set
	Type  string  // a canonical signature name, relocated to a type index
}

// Local is a run of locals of one type, as a function body declares them.
type Local struct {
	Count uint32
	Type  ValType
}

// blockEmpty is the empty block type's encoding.
const blockEmpty = 0x40

// immKind is the kind of an instruction's immediates, which says the
// assembler method that appends it.
type immKind uint8

const (
	immNone       immKind = iota // Op
	immIndex                     // Index, or Symbol for some
	immIndices                   // Indices, or Symbol for call_indirect
	immBlock                     // Block
	immBrTable                   // BrTable
	immRefNull                   // RefNull
	immSelect                    // SelectTyped
	immMemory                    // Memory
	immMemoryLane                // MemoryLane
	immLane                      // Lane
	immConst                     // I32Const ... V128Const
	immShuffle                   // Shuffle
)

// opcodeInfo describes one instruction of opcodeTable.
type opcodeInfo struct {
	op   Opcode
	name string // the text format's name
	kind immKind
	// natural is log2 of a memory access's natural alignment, the largest
	// alignment its memarg may declare.
	natural uint8
	// lanes is the lane count of a lane access, extract or replace.
	lanes uint8
}

// The lookup tables of opcodeTable, by prefix and subopcode.
var (
	oneByteOps [256]*opcodeInfo
	prefixFCOps,
	prefixFDOps []*opcodeInfo
)

func init() {
	for i := range opcodeTable {
		info := &opcodeTable[i]
		sub := int(info.op & 0xffffff)
		switch info.op >> 24 {
		case 0:
			oneByteOps[sub] = info
		case 0xfc:
			for len(prefixFCOps) <= sub {
				prefixFCOps = append(prefixFCOps, nil)
			}
			prefixFCOps[sub] = info
		case 0xfd:
			for len(prefixFDOps) <= sub {
				prefixFDOps = append(prefixFDOps, nil)
			}
			prefixFDOps[sub] = info
		}
	}
}

// lookup returns op's description, or nil when op is no instruction.
func lookup(op Opcode) *opcodeInfo {
	sub := int(op & 0xffffff)
	switch op >> 24 {
	case 0:
		if sub < len(oneByteOps) {
			return oneByteOps[sub]
		}
	case 0xfc:
		if sub < len(prefixFCOps) {
			return prefixFCOps[sub]
		}
	case 0xfd:
		if sub < len(prefixFDOps) {
			return prefixFDOps[sub]
		}
	}
	return nil
}

// appendOpcode appends op's encoding: its byte, or its prefix and the
// subopcode as a LEB128 u32.
func appendOpcode(b []byte, op Opcode) []byte {
	if op>>24 == 0 {
		return append(b, byte(op))
	}
	return appendULEB(append(b, byte(op>>24)), uint64(op&0xffffff))
}

// String returns the text format's name of op, or a hexadecimal form for a
// value that is no instruction.
func (op Opcode) String() string {
	if info := lookup(op); info != nil {
		return info.name
	}
	return "opcode(" + hexText(uint64(op)) + ")"
}

func hexText(v uint64) string {
	const digits = "0123456789abcdef"
	if v == 0 {
		return "0x0"
	}
	var b [16]byte
	i := len(b)
	for v != 0 {
		i--
		b[i] = digits[v&15]
		v >>= 4
	}
	return "0x" + string(b[i:])
}

// valid reports whether t is a value type.
func (t ValType) valid() bool {
	switch t {
	case I32, I64, F32, F64, V128, FuncRef, ExternRef:
		return true
	}
	return false
}

// String returns the text format's name of t, or a hexadecimal form for a
// value that is no value type.
func (t ValType) String() string {
	switch t {
	case I32:
		return "i32"
	case I64:
		return "i64"
	case F32:
		return "f32"
	case F64:
		return "f64"
	case V128:
		return "v128"
	case FuncRef:
		return "funcref"
	case ExternRef:
		return "externref"
	}
	return "valtype(" + hexText(uint64(t)) + ")"
}

// valTypeNamed returns the value type of a text name.
func valTypeNamed(name string) (ValType, bool) {
	for _, t := range [...]ValType{I32, I64, F32, F64, V128, FuncRef, ExternRef} {
		if t.String() == name {
			return t, true
		}
	}
	return 0, false
}

// funcType is a function type: its parameter and result types.
type funcType struct {
	params, results []ValType
}

// name returns the canonical type name of t.
func (t funcType) name() string {
	var b strings.Builder
	b.WriteString("type:")
	for i, v := range t.params {
		if i != 0 {
			b.WriteByte(',')
		}
		b.WriteString(v.String())
	}
	b.WriteString("->")
	for i, v := range t.results {
		if i != 0 {
			b.WriteByte(',')
		}
		b.WriteString(v.String())
	}
	return b.String()
}

// parseTypeName returns the type a canonical type name names.
func parseTypeName(name string) (funcType, bool) {
	rest, ok := strings.CutPrefix(name, "type:")
	if !ok {
		return funcType{}, false
	}
	params, results, ok := strings.Cut(rest, "->")
	if !ok {
		return funcType{}, false
	}
	list := func(s string) ([]ValType, bool) {
		if s == "" {
			return nil, true
		}
		var types []ValType
		for name := range strings.SplitSeq(s, ",") {
			t, ok := valTypeNamed(name)
			if !ok {
				return nil, false
			}
			types = append(types, t)
		}
		return types, true
	}
	var t funcType
	if t.params, ok = list(params); !ok {
		return funcType{}, false
	}
	if t.results, ok = list(results); !ok {
		return funcType{}, false
	}
	return t, true
}

// wordType returns the Wasm type of a signature word (doc.go).
func wordType(w abi.Word) (ValType, bool) {
	switch w.Kind {
	case abi.WordUnsigned, abi.WordSigned:
		switch w.Bits {
		case 8, 16, 32, abi.NativeWidth:
			return I32, true
		case 64:
			return I64, true
		}
	case abi.WordFloat:
		switch w.Bits {
		case 32:
			return F32, true
		case 64:
			return F64, true
		}
	case abi.WordPointer:
		switch w.Bits {
		case 32, abi.NativeWidth:
			return I32, true
		case 64:
			return I64, true
		}
	}
	return 0, false
}

// signatureType returns the Wasm type of a signature.
func signatureType(s abi.Signature) (funcType, bool) {
	var t funcType
	for _, w := range s.Params {
		v, ok := wordType(w)
		if !ok {
			return funcType{}, false
		}
		t.params = append(t.params, v)
	}
	for _, w := range s.Results {
		v, ok := wordType(w)
		if !ok {
			return funcType{}, false
		}
		t.results = append(t.results, v)
	}
	return t, true
}
