package wasm

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/nyanjit/nyanjit/backend/machine"
)

// TextAssembler renders the same calls as WebAssembly text, for listings:
// one instruction per line, indented by block depth. It encodes them too,
// with ByteAssembler's rules, so Bytes and Relocations are the same; the
// listing ends with the first error, as a comment.
type TextAssembler struct {
	bytes ByteAssembler
	text  strings.Builder
}

// NewTextAssembler returns a text assembler for one function body.
func NewTextAssembler() *TextAssembler { return &TextAssembler{} }

// String returns the listing.
func (a *TextAssembler) String() string { return a.text.String() }

// line renders the call that was just made, at depth, unless it failed.
func (a *TextAssembler) line(ok bool, depth int, format string, args ...any) {
	if !ok {
		return
	}
	for range depth {
		a.text.WriteString("  ")
	}
	fmt.Fprintf(&a.text, format, args...)
	a.text.WriteByte('\n')
}

// call runs one assembler call. It reports whether the call succeeded, and
// the block depth before it; a call that fails ends the listing with the
// error, and later calls do nothing.
func (a *TextAssembler) call(do func()) (ok bool, depth int) {
	if a.bytes.err != nil {
		return false, 0
	}
	depth = len(a.bytes.frames)
	do()
	if a.bytes.err != nil {
		fmt.Fprintf(&a.text, ";; error: %v\n", a.bytes.err)
		return false, 0
	}
	return true, depth
}

// Locals declares the function's locals; it comes before any instruction.
func (a *TextAssembler) Locals(locals []Local) {
	ok, depth := a.call(func() { a.bytes.Locals(locals) })
	for _, l := range locals {
		if l.Count <= 8 {
			a.line(ok, depth, "(local%s)", strings.Repeat(" "+l.Type.String(), int(l.Count)))
		} else {
			a.line(ok, depth, "(local %s ...) ;; %d locals", l.Type.String(), l.Count)
		}
	}
}

// The other methods append and render as ByteAssembler's do.

func (a *TextAssembler) Op(op Opcode) {
	ok, depth := a.call(func() { a.bytes.Op(op) })
	if op == End || op == Else {
		depth = max(depth-1, 0)
	}
	a.line(ok, depth, "%s", op.String())
}

func (a *TextAssembler) Index(op Opcode, index uint32) {
	ok, depth := a.call(func() { a.bytes.Index(op, index) })
	switch {
	case (op == MemorySize || op == MemoryGrow || op == MemoryFill) && index == 0:
		a.line(ok, depth, "%s", op.String())
	default:
		a.line(ok, depth, "%s %d", op.String(), index)
	}
}

func (a *TextAssembler) Indices(op Opcode, first, second uint32) {
	ok, depth := a.call(func() { a.bytes.Indices(op, first, second) })
	switch op {
	case CallIndirect, ReturnCallIndirect:
		a.line(ok, depth, "%s %d (type %d)", op.String(), second, first)
	case TableInit, MemoryInit:
		// The text format names the table or memory first.
		a.line(ok, depth, "%s %d %d", op.String(), second, first)
	case MemoryCopy:
		if first == 0 && second == 0 {
			a.line(ok, depth, "%s", op.String())
			return
		}
		a.line(ok, depth, "%s %d %d", op.String(), first, second)
	default:
		a.line(ok, depth, "%s %d %d", op.String(), first, second)
	}
}

func (a *TextAssembler) Block(op Opcode, t BlockType) {
	ok, depth := a.call(func() { a.bytes.Block(op, t) })
	switch {
	case t.Type != "":
		a.line(ok, depth, "%s (type %s)", op.String(), identifier(t.Type))
	case t.Value != 0:
		a.line(ok, depth, "%s (result %s)", op.String(), t.Value.String())
	default:
		a.line(ok, depth, "%s", op.String())
	}
}

func (a *TextAssembler) BrTable(targets []uint32, otherwise uint32) {
	ok, depth := a.call(func() { a.bytes.BrTable(targets, otherwise) })
	var b strings.Builder
	b.WriteString("br_table")
	for _, t := range targets {
		b.WriteString(" " + strconv.FormatUint(uint64(t), 10))
	}
	b.WriteString(" " + strconv.FormatUint(uint64(otherwise), 10))
	a.line(ok, depth, "%s", b.String())
}

func (a *TextAssembler) RefNull(t ValType) {
	ok, depth := a.call(func() { a.bytes.RefNull(t) })
	a.line(ok, depth, "ref.null %s", strings.TrimSuffix(t.String(), "ref"))
}

func (a *TextAssembler) SelectTyped(t ValType) {
	ok, depth := a.call(func() { a.bytes.SelectTyped(t) })
	a.line(ok, depth, "select (result %s)", t.String())
}

// memarg renders a memarg as the text format writes it: the offset when
// it is not zero, and the alignment in bytes when it is not the natural one.
func memarg(op Opcode, align uint32, offset uint64) string {
	var b strings.Builder
	if offset != 0 {
		fmt.Fprintf(&b, " offset=%d", offset)
	}
	if info := lookup(op); info != nil && align != uint32(info.natural) && align < 32 {
		fmt.Fprintf(&b, " align=%d", uint64(1)<<align)
	}
	return b.String()
}

func (a *TextAssembler) Memory(op Opcode, align uint32, offset uint64) {
	ok, depth := a.call(func() { a.bytes.Memory(op, align, offset) })
	a.line(ok, depth, "%s%s", op.String(), memarg(op, align, offset))
}

func (a *TextAssembler) MemoryLane(op Opcode, align uint32, offset uint64, lane uint8) {
	ok, depth := a.call(func() { a.bytes.MemoryLane(op, align, offset, lane) })
	a.line(ok, depth, "%s%s %d", op.String(), memarg(op, align, offset), lane)
}

func (a *TextAssembler) Lane(op Opcode, lane uint8) {
	ok, depth := a.call(func() { a.bytes.Lane(op, lane) })
	a.line(ok, depth, "%s %d", op.String(), lane)
}

func (a *TextAssembler) I32Const(v int32) {
	ok, depth := a.call(func() { a.bytes.I32Const(v) })
	a.line(ok, depth, "i32.const %d", v)
}

func (a *TextAssembler) I64Const(v int64) {
	ok, depth := a.call(func() { a.bytes.I64Const(v) })
	a.line(ok, depth, "i64.const %d", v)
}

// floatText renders an IEEE pattern of a format with mantissa bits as a
// text format literal: hexadecimal, so it is exact, and NaNs with their
// payload.
func floatText(bits uint64, mantissa uint, value float64, size int) string {
	sign := ""
	if bits>>(size-1) != 0 {
		sign = "-"
	}
	payload := bits & (1<<mantissa - 1)
	switch {
	case math.IsNaN(value):
		return fmt.Sprintf("%snan:%#x", sign, payload)
	case math.IsInf(value, 0):
		return sign + "inf"
	}
	return strconv.FormatFloat(value, 'x', -1, size)
}

func (a *TextAssembler) F32Const(bits uint32) {
	ok, depth := a.call(func() { a.bytes.F32Const(bits) })
	a.line(ok, depth, "f32.const %s", floatText(uint64(bits), 23, float64(math.Float32frombits(bits)), 32))
}

func (a *TextAssembler) F64Const(bits uint64) {
	ok, depth := a.call(func() { a.bytes.F64Const(bits) })
	a.line(ok, depth, "f64.const %s", floatText(bits, 52, math.Float64frombits(bits), 64))
}

func lanesText(lanes [16]byte) string {
	var b strings.Builder
	for i, l := range lanes {
		if i != 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.Itoa(int(l)))
	}
	return b.String()
}

func (a *TextAssembler) V128Const(bytes [16]byte) {
	ok, depth := a.call(func() { a.bytes.V128Const(bytes) })
	a.line(ok, depth, "v128.const i8x16 %s", lanesText(bytes))
}

func (a *TextAssembler) Shuffle(lanes [16]byte) {
	ok, depth := a.call(func() { a.bytes.Shuffle(lanes) })
	a.line(ok, depth, "i8x16.shuffle %s", lanesText(lanes))
}

// identifier renders a symbol as a text format identifier, quoted when it
// has characters an identifier may not.
func identifier(symbol string) string {
	for _, c := range []byte(symbol) {
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),;[]{}`, c) >= 0 {
			return "$" + strconv.Quote(symbol)
		}
	}
	return "$" + symbol
}

func (a *TextAssembler) Symbol(op Opcode, encoding machine.RelocationEncoding, symbol string) {
	ok, depth := a.call(func() { a.bytes.Symbol(op, encoding, symbol) })
	switch encoding {
	case machine.RelocWasmTypeIndex:
		a.line(ok, depth, "%s (type %s)", op.String(), identifier(symbol))
	case machine.RelocWasmTableIndex:
		a.line(ok, depth, "%s 0 ;; table index of %s", op.String(), identifier(symbol))
	case machine.RelocWasmMemoryAddress:
		a.line(ok, depth, "%s 0 ;; address of %s", op.String(), identifier(symbol))
	default:
		a.line(ok, depth, "%s %s", op.String(), identifier(symbol))
	}
}

func (a *TextAssembler) Bytes() []byte                     { return a.bytes.Bytes() }
func (a *TextAssembler) Err() error                        { return a.bytes.Err() }
func (a *TextAssembler) Relocations() []machine.Relocation { return a.bytes.Relocations() }
