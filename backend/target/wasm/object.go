package wasm

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// The tool conventions' relocation types ("Linking").
const (
	relocFunctionIndexLEB = 0
	relocTableIndexSLEB   = 1
	relocMemoryAddrSLEB   = 4
	relocTypeIndexLEB     = 6
	relocGlobalIndexLEB   = 7
)

// The symbol table's kinds and flags.
const (
	symbolFunction = 0
	symbolData     = 1
	symbolGlobal   = 2

	symbolWeak      = 0x1
	symbolHidden    = 0x4
	symbolUndefined = 0x10

	// subsectionSegmentInfo and subsectionSymbolTable are linking
	// subsections.
	subsectionSegmentInfo = 5
	subsectionSymbolTable = 8
)

// Object returns a relocatable object for wasm-ld.
//
// It follows the tool conventions' "Linking": the memory is imported as
// env.__linear_memory, the shadow stack's pointer as env.__stack_pointer
// and the table, when a function takes a table index or makes an indirect
// call, as env.__indirect_function_table. Every added function is a global
// function symbol under its name. A call to a function of another object
// is an undefined function symbol, imported from "env", which needs the
// callee's type; a data address of another object is an undefined data
// symbol.
//
// NyanJIT's own symbols are defined in the object, weak and hidden, so that
// the objects of several modules may each carry them and the linker keeps
// one: the software floating-point functions Add brought in, and the data
// symbols the code addresses (the math functions' table), each in a data
// segment of its own.
func (m *Module) Object() ([]byte, error) {
	var t types
	of := make([]uint32, len(m.functions))
	for i := range m.functions {
		of[i] = t.add(m.functions[i].typ)
	}
	// The functions of other objects the code refers to, in order.
	var imported []int
	importIndex := map[string]uint32{}
	needsTable, needsStack := false, false
	var data []string
	dataIndex := map[string]uint32{}
	for i := range m.functions {
		f := &m.functions[i]
		for _, r := range f.relocations {
			switch r.Encoding {
			case machine.RelocWasmFunctionIndex, machine.RelocWasmTableIndex:
				needsTable = needsTable || r.Encoding == machine.RelocWasmTableIndex
				at, ok := m.index[r.Symbol]
				if ok && at >= 0 {
					continue
				}
				if !ok {
					return nil, fmt.Errorf("wasm: %s: the type of %q, a function of no module, is unknown: %w", f.name, r.Symbol, backend.ErrInvalidFunction)
				}
				if _, ok := importIndex[r.Symbol]; !ok {
					importIndex[r.Symbol] = uint32(len(imported))
					imported = append(imported, -1-at)
				}
			case machine.RelocWasmTypeIndex:
				t.typeOf(r.Symbol)
				needsTable = needsTable || indirect(f, r)
			case machine.RelocWasmGlobalIndex:
				if r.Symbol != stackPointer {
					return nil, invalid("%s: global %q is unknown", f.name, r.Symbol)
				}
				needsStack = true
			case machine.RelocWasmMemoryAddress:
				if _, ok := dataIndex[r.Symbol]; !ok {
					dataIndex[r.Symbol] = uint32(len(data))
					data = append(data, r.Symbol)
				}
			}
		}
	}
	// NyanJIT's data symbols are defined here, each in its segment, at
	// offsets from 0 as an object lays its segments out.
	var defined []placedData
	segment := map[string]int{}
	at := uint32(0)
	for _, name := range data {
		if bytes, align, ok := dataSymbol(name); ok {
			at = (at + 1<<align - 1) &^ (1<<align - 1)
			segment[name] = len(defined)
			defined = append(defined, placedData{name: name, bytes: bytes, align: align, address: at})
			at += uint32(len(bytes))
		}
	}
	importTypes := make([]uint32, len(imported))
	for i, d := range imported {
		importTypes[i] = t.add(m.declared[d].typ)
	}

	// The symbols: the defined functions, the imported ones, the stack
	// pointer, then the data.
	functions := uint32(len(m.functions))
	functionSymbol := func(name string) uint32 {
		if at := m.index[name]; at >= 0 {
			return uint32(at)
		}
		return functions + importIndex[name]
	}
	stackSymbol := functions + uint32(len(imported))
	dataSymbol := stackSymbol
	if needsStack {
		dataSymbol++
	}

	// A relocation entry: its type, its offset into the code section, its
	// symbol or type index, and whether it has an addend.
	type entry struct {
		kind          byte
		offset, index uint32
		addend        bool
	}
	var entries []entry
	code, offsets, err := m.codeSection(func(f *function, r machine.Relocation, field []byte) error {
		e := entry{}
		switch r.Encoding {
		case machine.RelocWasmFunctionIndex:
			e.kind, e.index = relocFunctionIndexLEB, functionSymbol(r.Symbol)
			at := m.index[r.Symbol]
			if at < 0 {
				putPaddedULEB(field, importIndex[r.Symbol])
			} else {
				putPaddedULEB(field, uint32(len(imported)+at))
			}
		case machine.RelocWasmTableIndex:
			e.kind, e.index = relocTableIndexSLEB, functionSymbol(r.Symbol)
		case machine.RelocWasmTypeIndex:
			e.kind, e.index = relocTypeIndexLEB, t.typeOf(r.Symbol)
			putPaddedULEB(field, e.index)
		case machine.RelocWasmGlobalIndex:
			e.kind, e.index = relocGlobalIndexLEB, stackSymbol
		case machine.RelocWasmMemoryAddress:
			e.kind, e.index, e.addend = relocMemoryAddrSLEB, dataSymbol+dataIndex[r.Symbol], true
		}
		entries = append(entries, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	n := 0
	for _, list := range offsets {
		for _, offset := range list {
			entries[n].offset = uint32(offset)
			n++
		}
	}

	out := appendSection(header(), sectionType, t.section())
	imports := 1 + len(imported)
	if needsStack {
		imports++
	}
	if needsTable {
		imports++
	}
	section := appendULEB(nil, uint64(imports))
	for i, d := range imported {
		section = appendName(appendName(section, "env"), m.declared[d].name)
		section = appendULEB(append(section, 0), uint64(importTypes[i]))
	}
	section = appendName(appendName(section, "env"), "__linear_memory")
	section = append(section, 2, 0, 0) // a memory of at least 0 pages
	if needsStack {
		section = appendName(appendName(section, "env"), stackPointer)
		section = append(section, 3, byte(I32), 1) // a mutable i32
	}
	if needsTable {
		section = appendName(appendName(section, "env"), "__indirect_function_table")
		section = append(section, 1, byte(FuncRef), 0, 0) // a funcref table of at least 0
	}
	out = appendSection(out, sectionImport, section)
	section = appendULEB(nil, uint64(len(of)))
	for _, i := range of {
		section = appendULEB(section, uint64(i))
	}
	out = appendSection(out, sectionFunction, section)
	out = appendSection(out, sectionCode, code)
	const codeIndex = 3 // the sections before it: type, import, function
	if len(defined) != 0 {
		out = appendSection(out, sectionData, dataSection(defined))
	}

	// linking, version 2, with one subsection: the symbol table.
	count := len(m.functions) + len(imported) + len(data)
	if needsStack {
		count++
	}
	symbols := appendULEB(nil, uint64(count))
	for i := range m.functions {
		flags := byte(0) // global and defined
		if m.functions[i].internal {
			flags = symbolWeak | symbolHidden
		}
		symbols = append(symbols, symbolFunction, flags)
		symbols = appendULEB(symbols, uint64(len(imported)+i))
		symbols = appendName(symbols, m.functions[i].name)
	}
	for i := range imported {
		// An undefined symbol takes its import's name.
		symbols = appendULEB(append(symbols, symbolFunction, symbolUndefined), uint64(i))
	}
	if needsStack {
		symbols = append(symbols, symbolGlobal, symbolUndefined, 0)
	}
	for _, name := range data {
		k, ok := segment[name]
		if !ok {
			symbols = appendName(append(symbols, symbolData, symbolUndefined), name)
			continue
		}
		symbols = appendName(append(symbols, symbolData, symbolWeak|symbolHidden), name)
		symbols = appendULEB(appendULEB(appendULEB(symbols, uint64(k)), 0), uint64(len(defined[k].bytes)))
	}
	linking := appendName(nil, "linking")
	linking = append(linking, 2)
	linking = appendSection(linking, subsectionSymbolTable, symbols)
	if len(defined) != 0 {
		info := appendULEB(nil, uint64(len(defined)))
		for _, d := range defined {
			info = appendName(info, ".rodata."+d.name)
			info = appendULEB(appendULEB(info, uint64(d.align)), 0)
		}
		linking = appendSection(linking, subsectionSegmentInfo, info)
	}
	out = appendSection(out, sectionCustom, linking)

	if len(entries) != 0 {
		reloc := appendName(nil, "reloc.CODE")
		reloc = appendULEB(reloc, codeIndex)
		reloc = appendULEB(reloc, uint64(len(entries)))
		for _, e := range entries {
			reloc = append(reloc, e.kind)
			reloc = appendULEB(reloc, uint64(e.offset))
			reloc = appendULEB(reloc, uint64(e.index))
			if e.addend {
				reloc = appendSLEB(reloc, 0)
			}
		}
		out = appendSection(out, sectionCustom, reloc)
	}
	return out, nil
}
