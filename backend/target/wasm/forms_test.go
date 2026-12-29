package wasm

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
)

// goName is an instruction's Opcode constant name: its text name in
// CamelCase, and SelectTyped for the typed select.
func goName(info *opcodeInfo) string {
	if info.op == SelectTyped {
		return "SelectTyped"
	}
	var b strings.Builder
	for part := range strings.FieldsFuncSeq(info.name, func(r rune) bool { return r == '.' || r == '_' }) {
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return b.String()
}

func opcodesByName() map[string]Opcode {
	names := map[string]Opcode{}
	for i := range opcodeTable {
		names[goName(&opcodeTable[i])] = opcodeTable[i].op
	}
	return names
}

var relocationNames = map[string]machine.RelocationEncoding{
	"RelocWasmFunctionIndex": machine.RelocWasmFunctionIndex,
	"RelocWasmTableIndex":    machine.RelocWasmTableIndex,
	"RelocWasmTypeIndex":     machine.RelocWasmTypeIndex,
	"RelocWasmGlobalIndex":   machine.RelocWasmGlobalIndex,
	"RelocWasmMemoryAddress": machine.RelocWasmMemoryAddress,
	"RelocEBPFCall":          machine.RelocEBPFCall,
}

// formRow is one documented form: the call and its size, -1 when rejected.
type formRow struct {
	line  int
	call  string
	bytes int
}

func documentedForms(t *testing.T) []formRow {
	t.Helper()
	file, err := os.Open("FORMS.md")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var rows []formRow
	scanner := bufio.NewScanner(file)
	section := ""
	for line := 1; scanner.Scan(); line++ {
		text := scanner.Text()
		if strings.HasPrefix(text, "## ") {
			section = text
		}
		if !strings.HasPrefix(text, "| `") || section == "## Size ranges by kind" || section == "## Canonical type names" {
			continue
		}
		cells := strings.Split(text, "|")
		if len(cells) < 4 {
			t.Fatalf("FORMS.md:%d: malformed row", line)
		}
		call := strings.Trim(strings.TrimSpace(cells[1]), "`")
		size := strings.TrimSpace(cells[2])
		row := formRow{line: line, call: call, bytes: -1}
		if size != "rejected" {
			if row.bytes, err = strconv.Atoi(size); err != nil {
				t.Fatalf("FORMS.md:%d: size %q", line, size)
			}
		}
		rows = append(rows, row)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}

// assembler is the method set ByteAssembler and TextAssembler share.
type assembler interface {
	Locals([]Local)
	Op(Opcode)
	Index(Opcode, uint32)
	Indices(Opcode, uint32, uint32)
	Block(Opcode, BlockType)
	BrTable([]uint32, uint32)
	RefNull(ValType)
	SelectTyped(ValType)
	Memory(Opcode, uint32, uint64)
	MemoryLane(Opcode, uint32, uint64, uint8)
	Lane(Opcode, uint8)
	I32Const(int32)
	I64Const(int64)
	F32Const(uint32)
	F64Const(uint64)
	V128Const([16]byte)
	Shuffle([16]byte)
	Symbol(Opcode, machine.RelocationEncoding, string)
	Bytes() []byte
	Relocations() []machine.Relocation
}

var (
	_ assembler = (*ByteAssembler)(nil)
	_ assembler = (*TextAssembler)(nil)
)

// assembleForm runs a documented call on a and reports false for a call it
// cannot parse.
func assembleForm(a assembler, call string, names map[string]Opcode) bool {
	method, rest, ok := strings.Cut(call, "(")
	if !ok || !strings.HasSuffix(rest, ")") {
		return false
	}
	var args []string
	if rest = strings.TrimSuffix(rest, ")"); rest != "" {
		args = strings.Split(rest, ", ")
	}
	number := func(s string) (uint64, bool) {
		v, err := strconv.ParseUint(s, 0, 64)
		return v, err == nil
	}
	signed := func(s string) (int64, bool) {
		v, err := strconv.ParseInt(s, 0, 64)
		return v, err == nil
	}
	valType := func(s string) (ValType, bool) {
		if v, ok := number(s); ok {
			return ValType(v), true
		}
		return valTypeNamed(s)
	}
	fill := func(s string) ([16]byte, bool) {
		var b [16]byte
		v, ok := number(s)
		for i := range b {
			b[i] = byte(v)
		}
		return b, ok && v < 256
	}
	op, named := Opcode(0), false
	if len(args) != 0 {
		op, named = names[args[0]]
	}
	switch method {
	case "Op":
		if !named || len(args) != 1 {
			return false
		}
		a.Op(op)
	case "Index", "Lane":
		if !named || len(args) != 2 {
			return false
		}
		v, ok := number(args[1])
		if !ok {
			return false
		}
		if method == "Index" {
			a.Index(op, uint32(v))
		} else {
			a.Lane(op, uint8(v))
		}
	case "Indices":
		if !named || len(args) != 3 {
			return false
		}
		first, ok1 := number(args[1])
		second, ok2 := number(args[2])
		if !ok1 || !ok2 {
			return false
		}
		a.Indices(op, uint32(first), uint32(second))
	case "Block":
		if !named || len(args) != 2 {
			return false
		}
		var t BlockType
		switch {
		case args[1] == "empty":
		case strings.HasPrefix(args[1], "type:"):
			t.Type = args[1]
		default:
			v, ok := valType(args[1])
			if !ok {
				return false
			}
			t.Value = v
		}
		a.Block(op, t)
	case "BrTable":
		if len(args) != 2 {
			return false
		}
		var targets []uint32
		if args[0] != "-" {
			for _, s := range strings.Fields(args[0]) {
				v, ok := number(s)
				if !ok {
					return false
				}
				targets = append(targets, uint32(v))
			}
		}
		otherwise, ok := number(args[1])
		if !ok {
			return false
		}
		a.BrTable(targets, uint32(otherwise))
	case "Memory", "MemoryLane":
		if !named || method == "Memory" && len(args) != 3 || method == "MemoryLane" && len(args) != 4 {
			return false
		}
		align, ok1 := number(args[1])
		offset, ok2 := number(args[2])
		if !ok1 || !ok2 {
			return false
		}
		if method == "Memory" {
			a.Memory(op, uint32(align), offset)
			break
		}
		lane, ok := number(args[3])
		if !ok {
			return false
		}
		a.MemoryLane(op, uint32(align), offset, uint8(lane))
	case "I32Const", "I64Const":
		v, ok := signed(args[0])
		if !ok || len(args) != 1 {
			return false
		}
		if method == "I32Const" {
			a.I32Const(int32(v))
		} else {
			a.I64Const(v)
		}
	case "F32Const", "F64Const":
		v, ok := number(args[0])
		if !ok || len(args) != 1 {
			return false
		}
		if method == "F32Const" {
			a.F32Const(uint32(v))
		} else {
			a.F64Const(v)
		}
	case "V128Const", "Shuffle":
		b, ok := fill(args[0])
		if !ok || len(args) != 1 {
			return false
		}
		if method == "V128Const" {
			a.V128Const(b)
		} else {
			a.Shuffle(b)
		}
	case "SelectTyped", "RefNull":
		v, ok := valType(args[0])
		if !ok || len(args) != 1 {
			return false
		}
		if method == "SelectTyped" {
			a.SelectTyped(v)
		} else {
			a.RefNull(v)
		}
	case "Symbol":
		encoding, ok := relocationNames[args[1]]
		if !named || len(args) != 3 || !ok {
			return false
		}
		a.Symbol(op, encoding, args[2])
	case "Locals":
		var locals []Local
		for _, arg := range args {
			fields := strings.Fields(arg)
			if len(fields) != 2 {
				return false
			}
			n, ok1 := number(fields[0])
			v, ok2 := valType(fields[1])
			if !ok1 || !ok2 {
				return false
			}
			locals = append(locals, Local{Count: uint32(n), Type: v})
		}
		a.Locals(locals)
	default:
		return false
	}
	return true
}

// TestDocumentedForms assembles every row of FORMS.md and checks its size,
// or that it is rejected.
func TestDocumentedForms(t *testing.T) {
	names := opcodesByName()
	rows := documentedForms(t)
	if len(rows) < 90 {
		t.Fatalf("FORMS.md has %d rows", len(rows))
	}
	for _, row := range rows {
		a := NewByteAssembler()
		start := 0
		if !strings.HasPrefix(row.call, "Locals(") {
			a.Locals(nil)
			for range 199 {
				a.Block(Block, BlockType{})
			}
			a.Block(If, BlockType{})
			start = len(a.Bytes())
		}
		if !assembleForm(a, row.call, names) {
			t.Errorf("FORMS.md:%d: cannot parse %s", row.line, row.call)
			continue
		}
		code := a.Bytes()
		switch {
		case row.bytes < 0 && code != nil:
			t.Errorf("FORMS.md:%d: %s assembled to % x, want it rejected", row.line, row.call, code[start:])
		case row.bytes < 0:
			if a.err == nil || a.Relocations() != nil {
				t.Errorf("FORMS.md:%d: %s: rejected without an error", row.line, row.call)
			}
		case code == nil:
			t.Errorf("FORMS.md:%d: %s rejected: %v", row.line, row.call, a.err)
		case len(code)-start != row.bytes:
			t.Errorf("FORMS.md:%d: %s is %d bytes (% x), want %d", row.line, row.call, len(code)-start, code[start:], row.bytes)
		}
		// The text assembler agrees on the bytes.
		text := NewTextAssembler()
		if !strings.HasPrefix(row.call, "Locals(") {
			text.Locals(nil)
			for range 199 {
				text.Block(Block, BlockType{})
			}
			text.Block(If, BlockType{})
		}
		assembleForm(text, row.call, names)
		if got := text.Bytes(); string(got) != string(code) {
			t.Errorf("FORMS.md:%d: %s: text assembler gave % x", row.line, row.call, got)
		}
	}
}
