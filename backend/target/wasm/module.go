package wasm

import (
	"cmp"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// stackPointer is the one global a relocation may name: the shadow stack's
// pointer, after the tool conventions.
const stackPointer = "__stack_pointer"

// pageSize is the size of a memory page.
const pageSize = 1 << 16

// Function is one lowered function of a module.
type Function struct {
	Name        string
	Signature   abi.Signature // the unit's signature: its words give the Wasm types
	Code        []byte        // the unit's bytes: locals and body, without the size
	Relocations []machine.Relocation
}

// Module collects functions into a WebAssembly module.
type Module struct {
	// Pages is the memory's initial size, in 64 KiB pages.
	Pages uint32
	// ReservedAt and ReservedBytes are the part of memory where the module
	// may place NyanJIT's data and the shadow stack, which grows down from
	// its end. A function that needs either fails to encode without one.
	ReservedAt, ReservedBytes uint32

	functions []function
	// declared are functions of other objects, with their types, which an
	// object imports when its code calls them.
	declared []declaration
	// index finds a function or declaration by name: a function's index,
	// or a declaration's as -1-index.
	index map[string]int
}

// function is an added Function, with its own copies of the code and the
// relocations, these sorted by offset. An internal function is one of
// NyanJIT's own, which Add brought in: it is not exported, and in an object
// its symbol is weak and hidden, so that several objects may carry it.
type function struct {
	name        string
	typ         funcType
	code        []byte
	relocations []machine.Relocation
	internal    bool
}

type declaration struct {
	name string
	typ  funcType
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("wasm: "+format+": %w", append(args, backend.ErrInvalidFunction)...)
}

// checkName reports whether name may name a function: an export name, not
// the memory's, and none of NyanJIT's own (those beginning "__nyanjit_").
func (m *Module) checkName(name string) error {
	if name == "" || !utf8.ValidString(name) || name == "memory" || reserved(name) {
		return invalid("function name %q", name)
	}
	if _, ok := m.index[name]; ok {
		return invalid("function %q is added twice", name)
	}
	return nil
}

// Add appends f, exported under its name, with the softfloat functions it
// calls, and returns its index.
//
// f.Code must be a function body: the locals, then instructions ending in
// the body's end. Each relocation must be at a padded LEB128 field of an
// instruction that takes it (ByteAssembler.Symbol). Empty code is refused:
// it is what an assembler gives after an error. A name beginning
// "__nyanjit_" is NyanJIT's own and refused.
//
// A call of one of NyanJIT's software floating-point functions
// ("__nyanjit_softfloat_fma32" and "__nyanjit_softfloat_fma64", which
// OpFMA lowers to) adds the function after f, once per module, unexported.
func (m *Module) Add(f Function) (uint32, error) {
	if err := m.checkName(f.Name); err != nil {
		return 0, err
	}
	typ, ok := signatureType(f.Signature)
	if !ok {
		return 0, invalid("%s: signature %v has no Wasm type", f.Name, f.Signature)
	}
	body, ok := bodyStart(f.Code)
	if !ok || len(f.Code) <= body || f.Code[len(f.Code)-1] != byte(End) {
		return 0, invalid("%s: code is not a function body", f.Name)
	}
	relocations := slices.Clone(f.Relocations)
	slices.SortStableFunc(relocations, func(a, b machine.Relocation) int { return cmp.Compare(a.Offset, b.Offset) })
	end := body
	for _, r := range relocations {
		if r.Symbol == "" || r.Offset < end || r.Offset > len(f.Code)-paddedSize-1 ||
			!padded(f.Code[r.Offset:]) || !relocationSite(r.Encoding, f.Code[r.Offset-1]) {
			return 0, invalid("%s: relocation %d of %q at %d", f.Name, r.Encoding, r.Symbol, r.Offset)
		}
		if r.Encoding == machine.RelocWasmTypeIndex {
			if _, ok := parseTypeName(r.Symbol); !ok {
				return 0, invalid("%s: type name %q", f.Name, r.Symbol)
			}
		}
		end = r.Offset + paddedSize
	}
	if m.index == nil {
		m.index = map[string]int{}
	}
	index := len(m.functions)
	m.index[f.Name] = index
	m.functions = append(m.functions, function{name: f.Name, typ: typ, code: slices.Clone(f.Code), relocations: relocations})
	for _, r := range relocations {
		if r.Encoding != machine.RelocWasmFunctionIndex {
			continue
		}
		if _, ok := m.index[r.Symbol]; ok {
			continue
		}
		if s, ok := softfloatFunction(r.Symbol); ok {
			m.index[r.Symbol] = len(m.functions)
			m.functions = append(m.functions, function{name: r.Symbol, typ: s.typ, code: s.code, internal: true})
		}
	}
	return uint32(index), nil
}

// Declare records name as a function of another object, of signature,
// which Object imports from "env" when the module's code calls it or takes
// its table index. Encode refuses a reference to one, as to any name the
// module does not define. The name is one an added function could have, and
// is neither added nor declared yet.
func (m *Module) Declare(name string, signature abi.Signature) error {
	if err := m.checkName(name); err != nil {
		return err
	}
	typ, ok := signatureType(signature)
	if !ok {
		return invalid("%s: signature %v has no Wasm type", name, signature)
	}
	if m.index == nil {
		m.index = map[string]int{}
	}
	m.index[name] = -1 - len(m.declared)
	m.declared = append(m.declared, declaration{name: name, typ: typ})
	return nil
}

// bodyStart returns the offset of a function body's first instruction,
// after its locals.
func bodyStart(code []byte) (int, bool) {
	runs, at, ok := readULEB(code, 0)
	if !ok {
		return 0, false
	}
	var total uint64
	for range runs {
		var n uint32
		if n, at, ok = readULEB(code, at); !ok || at >= len(code) || !ValType(code[at]).valid() {
			return 0, false
		}
		at++
		total += uint64(n)
	}
	return at, total <= 0xffffffff
}

// relocationSite reports whether a relocated field of encoding may follow
// the opcode byte before it.
func relocationSite(encoding machine.RelocationEncoding, before byte) bool {
	switch encoding {
	case machine.RelocWasmFunctionIndex:
		return before == byte(Call) || before == byte(ReturnCall)
	case machine.RelocWasmTableIndex, machine.RelocWasmMemoryAddress:
		return before == byte(I32Const)
	case machine.RelocWasmTypeIndex:
		switch before {
		case byte(CallIndirect), byte(ReturnCallIndirect), byte(Block), byte(Loop), byte(If):
			return true
		}
	case machine.RelocWasmGlobalIndex:
		return before == byte(GlobalGet) || before == byte(GlobalSet)
	}
	return false
}

// indirect reports whether a relocation is of a call_indirect, which needs
// table 0.
func indirect(f *function, r machine.Relocation) bool {
	if r.Encoding != machine.RelocWasmTypeIndex {
		return false
	}
	before := f.code[r.Offset-1]
	return before == byte(CallIndirect) || before == byte(ReturnCallIndirect)
}

// types collects function types into a type section's order.
type types struct {
	list  []funcType
	index map[string]uint32
}

func (t *types) add(f funcType) uint32 {
	name := f.name()
	if i, ok := t.index[name]; ok {
		return i
	}
	if t.index == nil {
		t.index = map[string]uint32{}
	}
	i := uint32(len(t.list))
	t.index[name] = i
	t.list = append(t.list, f)
	return i
}

func (t *types) section() []byte {
	b := appendULEB(nil, uint64(len(t.list)))
	for _, f := range t.list {
		b = append(b, 0x60)
		for _, list := range [2][]ValType{f.params, f.results} {
			b = appendULEB(b, uint64(len(list)))
			for _, v := range list {
				b = append(b, byte(v))
			}
		}
	}
	return b
}

// typeOf returns the index of a relocation's canonical type name, adding
// the type.
func (t *types) typeOf(name string) uint32 {
	f, _ := parseTypeName(name) // Add checked it
	return t.add(f)
}

const (
	sectionCustom   = 0
	sectionType     = 1
	sectionImport   = 2
	sectionFunction = 3
	sectionTable    = 4
	sectionMemory   = 5
	sectionGlobal   = 6
	sectionExport   = 7
	sectionElement  = 9
	sectionCode     = 10
	sectionData     = 11
)

func appendSection(b []byte, id byte, body []byte) []byte {
	b = append(b, id)
	b = appendULEB(b, uint64(len(body)))
	return append(b, body...)
}

func appendName(b []byte, s string) []byte {
	return append(appendULEB(b, uint64(len(s))), s...)
}

func header() []byte { return []byte{0, 'a', 's', 'm', 1, 0, 0, 0} }

// codeSection returns the code section's body, with every relocated field
// patched by patch, and each relocation's offset into the body.
func (m *Module) codeSection(patch func(f *function, r machine.Relocation, field []byte) error) ([]byte, [][]int, error) {
	b := appendULEB(nil, uint64(len(m.functions)))
	offsets := make([][]int, len(m.functions))
	for i := range m.functions {
		f := &m.functions[i]
		b = appendULEB(b, uint64(len(f.code)))
		start := len(b)
		b = append(b, f.code...)
		for _, r := range f.relocations {
			if err := patch(f, r, b[start+r.Offset:]); err != nil {
				return nil, nil, err
			}
			offsets[i] = append(offsets[i], start+r.Offset)
		}
	}
	return b, offsets, nil
}

// Encode returns a module with its own memory, exported as "memory".
//
// Every added function is exported under its name. A function whose table
// index the code takes is in table 0, from index 1; the table exists when
// a function takes a table index or makes an indirect call. NyanJIT's data
// symbols that the code addresses (the math functions' table) are data
// segments at the start of the reserved area, each at its alignment. A
// "__stack_pointer" global, at the end of the reserved area rounded down to
// 16 bytes, exists when a function uses it; the shadow stack grows down
// from there, unchecked, towards the data. A call to a name the module does
// not define, a global other than "__stack_pointer", an unknown data
// symbol, and data or a stack beyond the reserved area are errors.
func (m *Module) Encode() ([]byte, error) {
	if m.Pages > pageSize {
		return nil, invalid("%d memory pages", m.Pages)
	}
	var t types
	of := make([]uint32, len(m.functions))
	for i := range m.functions {
		of[i] = t.add(m.functions[i].typ)
	}
	// The functions whose table indices are taken, by slot.
	var table []uint32
	slot := map[uint32]uint32{}
	needsTable, needsStack := false, false
	var dataNames []string
	functionIndex := func(name string) (uint32, error) {
		i, ok := m.index[name]
		if !ok || i < 0 {
			return 0, fmt.Errorf("wasm: %q is no function of the module: %w (%w)", name, backend.ErrInvalidFunction, machine.ErrUnboundSymbol)
		}
		return uint32(i), nil
	}
	for i := range m.functions {
		f := &m.functions[i]
		for _, r := range f.relocations {
			switch r.Encoding {
			case machine.RelocWasmFunctionIndex:
				if _, err := functionIndex(r.Symbol); err != nil {
					return nil, err
				}
			case machine.RelocWasmTableIndex:
				index, err := functionIndex(r.Symbol)
				if err != nil {
					return nil, err
				}
				if _, ok := slot[index]; !ok {
					slot[index] = uint32(len(table))
					table = append(table, index)
				}
				needsTable = true
			case machine.RelocWasmTypeIndex:
				t.typeOf(r.Symbol)
				needsTable = needsTable || indirect(f, r)
			case machine.RelocWasmGlobalIndex:
				if r.Symbol != stackPointer {
					return nil, invalid("%s: global %q is unknown", f.name, r.Symbol)
				}
				needsStack = true
			case machine.RelocWasmMemoryAddress:
				if _, _, ok := dataSymbol(r.Symbol); !ok {
					return nil, invalid("%s: data symbol %q is unknown", f.name, r.Symbol)
				}
				if !slices.Contains(dataNames, r.Symbol) {
					dataNames = append(dataNames, r.Symbol)
				}
			}
		}
	}
	placed, dataEnd, err := m.layoutData(dataNames)
	if err != nil {
		return nil, err
	}
	address := map[string]uint32{}
	for _, d := range placed {
		address[d.name] = d.address
	}
	end := uint64(m.ReservedAt) + uint64(m.ReservedBytes)
	if (needsStack || len(placed) != 0) && (m.ReservedBytes == 0 || end > uint64(m.Pages)*pageSize || dataEnd > end) {
		return nil, invalid("NyanJIT's data and shadow stack need a reserved area in memory, not %d bytes at %d in %d pages, with %d bytes of data", m.ReservedBytes, m.ReservedAt, m.Pages, dataEnd-uint64(m.ReservedAt))
	}
	var stackTop uint32
	if needsStack {
		top := end &^ 15
		if top <= dataEnd {
			return nil, invalid("no room for the shadow stack in %d reserved bytes at %d after %d bytes of data", m.ReservedBytes, m.ReservedAt, dataEnd-uint64(m.ReservedAt))
		}
		stackTop = uint32(top)
	}

	code, _, err := m.codeSection(func(_ *function, r machine.Relocation, field []byte) error {
		switch r.Encoding {
		case machine.RelocWasmFunctionIndex:
			putPaddedULEB(field, uint32(m.index[r.Symbol]))
		case machine.RelocWasmTableIndex:
			putPaddedSLEB(field, int32(1+slot[uint32(m.index[r.Symbol])]))
		case machine.RelocWasmTypeIndex:
			putPaddedULEB(field, t.typeOf(r.Symbol))
		case machine.RelocWasmGlobalIndex:
			putPaddedULEB(field, 0)
		case machine.RelocWasmMemoryAddress:
			putPaddedSLEB(field, int32(address[r.Symbol]))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	out := appendSection(header(), sectionType, t.section())
	functions := appendULEB(nil, uint64(len(of)))
	for _, i := range of {
		functions = appendULEB(functions, uint64(i))
	}
	out = appendSection(out, sectionFunction, functions)
	if needsTable {
		size := uint64(len(table)) + 1
		// One funcref table, its minimum and maximum the same.
		limits := appendULEB(appendULEB([]byte{1, byte(FuncRef), 1}, size), size)
		out = appendSection(out, sectionTable, limits)
	}
	out = appendSection(out, sectionMemory, appendULEB([]byte{1, 0}, uint64(m.Pages)))
	if needsStack {
		global := []byte{1, byte(I32), 1, byte(I32Const)}
		global = appendSLEB(global, int64(int32(stackTop)))
		out = appendSection(out, sectionGlobal, append(global, byte(End)))
	}
	exported := 0
	for i := range m.functions {
		if !m.functions[i].internal {
			exported++
		}
	}
	exports := appendULEB(nil, uint64(exported+1))
	exports = append(appendName(exports, "memory"), 2, 0)
	for i := range m.functions {
		if m.functions[i].internal {
			continue
		}
		exports = append(appendName(exports, m.functions[i].name), 0)
		exports = appendULEB(exports, uint64(i))
	}
	out = appendSection(out, sectionExport, exports)
	if len(table) != 0 {
		element := []byte{1, 0, byte(I32Const), 1, byte(End)}
		element = appendULEB(element, uint64(len(table)))
		for _, index := range table {
			element = appendULEB(element, uint64(index))
		}
		out = appendSection(out, sectionElement, element)
	}
	out = appendSection(out, sectionCode, code)
	if len(placed) != 0 {
		out = appendSection(out, sectionData, dataSection(placed))
	}
	return out, nil
}
