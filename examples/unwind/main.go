// Command unwind prints a compiled function's frame table: where its caller's
// frame is at every instruction, as DWARF call frame information (CFI).
//
// Debuggers, profilers, C++ exceptions and backtrace() find a function's
// caller from .eh_frame records: for each code address, the canonical frame
// address (CFA, the stack pointer just before the call) as a register plus
// an offset, the location of the return address, and where the callee-saved
// registers the function changed keep their caller's values.
// compile.Unit.FrameTable returns exactly that for generated code, one
// FrameRow per range of instructions, each a full state, in the psABI's
// DWARF register numbers.
//
// The function here, f(cb, x), returns 7 early when x is 0, and otherwise
// computes four values from x, calls cb(x) and adds the values to the
// result. Values live across the call occupy callee-saved registers, so its
// prologue saves them, and the table lists each save from the instruction
// after it. It is lowered with ContextExternal, which encodes for any
// target without running the code, so -arch shows any of the six.
//
// What to look at: the listing interleaved with the rows, each printed
// before the instruction it starts at (the 386 listing has no offsets, so
// its rows follow it). [CFA=r31+64 r19@CFA-48 r30@CFA-56] reads: the CFA is
// register 31 plus 64, and the caller's r19 and the return address (r30 on
// arm64) are saved at CFA-48 and CFA-56; ra=r30 says that the return
// address is still in its register. Watch the CFA move as the prologue opens
// the frame, the saves appear once stored, and the early return's epilogue
// undo them, after which the next row restates the frame for the code
// that follows. After it comes the CIE and FDE a front end writes to
// .eh_frame, as docs/frame-tables.md describes: one DWARF instruction per
// change, with its bytes.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
)

// lower builds f(cb, x) and lowers it for arch.
func lower(arch string) (*compile.Unit, error) {
	b := nyanjit.NewBuilder()
	cb, x := b.ParamNative(), b.ParamNative()
	work := b.NewLabel()
	b.Branch(b.IsZero(x).Not(), work)
	b.Return(b.ConstNative(7))
	b.Bind(work)
	values := make([]nyanjit.Value, 4)
	for k := range values {
		values[k] = b.Xor(b.Mul(x, b.ConstNative(uint64(2*k+3))), b.ConstNative(uint64(k)))
	}
	sum := b.CastNative(b.CallC(cb, x))
	for _, v := range values {
		sum = b.Add(b.Add(sum, sum), v)
	}
	b.Return(sum)
	program, err := b.Finish()
	if err != nil {
		return nil, err
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
	if err != nil {
		return nil, err
	}
	return compile.Lower(target, program, compile.Func{ABI: abi.C, Context: compile.ContextExternal,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
}

// offset matches a listing line that starts with its hexadecimal offset.
var offset = regexp.MustCompile(`^\s*([0-9a-f]{4,}):?\s`)

func describe(r compile.FrameRow, returnColumn uint16) string {
	if r.Undefined {
		return "caller unknown"
	}
	text := fmt.Sprintf("CFA=r%d%+d", r.CFARegister, r.CFAOffset)
	if !slices.ContainsFunc(r.Saved, func(s compile.FrameSave) bool { return s.Register == returnColumn }) {
		text += fmt.Sprintf(" ra=r%d", returnColumn)
	}
	for _, s := range r.Saved {
		text += fmt.Sprintf(" r%d@CFA%+d", s.Register, s.Offset)
	}
	return text
}

func run(w io.Writer, arch string) error {
	unit, err := lower(arch)
	if err != nil {
		return err
	}
	table, err := unit.FrameTable()
	if err != nil {
		return err
	}
	listing, err := unit.Listing()
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "f on %s: %d bytes of code, return address column r%d (DWARF numbers)\n", arch, table.CodeBytes, table.ReturnColumn)
	// Most listings start each line with its offset; the 386 one has none,
	// so its rows follow it with their offsets.
	lines := strings.Split(strings.TrimRight(listing, "\n"), "\n")
	pcs := offset.MatchString(lines[0])
	rows := table.Rows
	for _, line := range lines {
		if m := offset.FindStringSubmatch(line); pcs && m != nil {
			pc, _ := strconv.ParseUint(m[1], 16, 32)
			for len(rows) > 0 && rows[0].Offset <= int(pc) {
				fmt.Fprintf(w, "%24s[%s]\n", "", describe(rows[0], table.ReturnColumn))
				rows = rows[1:]
			}
		}
		fmt.Fprintln(w, line)
	}
	for _, r := range rows {
		fmt.Fprintf(w, "%#04x: [%s]\n", r.Offset, describe(r, table.ReturnColumn))
	}
	fmt.Fprintln(w, "\n.eh_frame instructions:")
	cie, fde := encode(table, arch == "386")
	fmt.Fprintf(w, "CIE (\"zR\", code alignment 1, data alignment %d, return column %d):\n%s", cie.align, table.ReturnColumn, cie.text)
	fmt.Fprintf(w, "FDE [0, %#x):\n%s", table.CodeBytes, fde.text)
	return nil
}

// cfa collects DWARF call frame instructions, each with its bytes.
type cfa struct {
	align int // the data alignment factor
	text  string
}

func (c *cfa) emit(text string, op byte, operands ...[]byte) {
	out := slices.Concat(append([][]byte{{op}}, operands...)...)
	c.text += fmt.Sprintf("  % -20x %s\n", out, text)
}

// register emits an instruction whose one operand is register r.
func (c *cfa) register(name string, op byte, r uint16) {
	c.emit(fmt.Sprintf("%s r%d", name, r), op, uleb(int(r)))
}

func uleb(v int) []byte { return binary.AppendUvarint(nil, uint64(v)) }

func sleb(v int) []byte {
	var out []byte
	for ; v < -64 || v > 63; v >>= 7 {
		out = append(out, byte(v&0x7f)|0x80)
	}
	return append(out, byte(v&0x7f))
}

// state emits the instructions that take prev's rules to cur's; with a nil
// prev it states cur completely. initial are the CIE's saves.
func (c *cfa) state(prev *compile.FrameRow, cur compile.FrameRow, initial []compile.FrameSave) {
	if prev == nil || prev.CFARegister != cur.CFARegister {
		c.emit(fmt.Sprintf("DW_CFA_def_cfa r%d, %d", cur.CFARegister, cur.CFAOffset), 0x0c, uleb(int(cur.CFARegister)), uleb(cur.CFAOffset))
	} else if prev.CFAOffset != cur.CFAOffset {
		c.emit(fmt.Sprintf("DW_CFA_def_cfa_offset %d", cur.CFAOffset), 0x0e, uleb(cur.CFAOffset))
	}
	var was []compile.FrameSave
	if prev != nil {
		was = prev.Saved
	}
	for _, s := range cur.Saved {
		if !slices.Contains(was, s) {
			c.emit(fmt.Sprintf("DW_CFA_offset_extended_sf r%d, CFA%+d", s.Register, s.Offset), 0x11, uleb(int(s.Register)), sleb(s.Offset/c.align))
		}
	}
	for _, s := range was {
		if slices.ContainsFunc(cur.Saved, func(t compile.FrameSave) bool { return t.Register == s.Register }) {
			continue
		}
		if slices.ContainsFunc(initial, func(t compile.FrameSave) bool { return t.Register == s.Register }) {
			c.register("DW_CFA_same_value", 0x08, s.Register) // restoring would return to the CIE's save
		} else {
			c.register("DW_CFA_restore_extended", 0x06, s.Register)
		}
	}
}

// encode writes the CIE's initial instructions (the first row) and the
// FDE's (each later row's changes); see docs/frame-tables.md.
func encode(table compile.FrameTable, is386 bool) (cie, fde cfa) {
	align := -8
	if is386 {
		align = -4
	}
	for _, r := range table.Rows {
		for _, s := range r.Saved {
			if s.Offset%align != 0 {
				align = -1
			}
		}
	}
	cie.align, fde.align = align, align
	first := table.Rows[0]
	cie.state(nil, first, nil)
	ra := func(s compile.FrameSave) bool { return s.Register == table.ReturnColumn }
	prev, last, undefined := first, 0, false
	for _, r := range table.Rows[1:] {
		switch d := r.Offset - last; {
		case d < 0x40:
			fde.emit(fmt.Sprintf("DW_CFA_advance_loc %d (to %#x)", d, r.Offset), 0x40|byte(d))
		case d < 0x100:
			fde.emit(fmt.Sprintf("DW_CFA_advance_loc1 %d (to %#x)", d, r.Offset), 0x02, []byte{byte(d)})
		default:
			fde.emit(fmt.Sprintf("DW_CFA_advance_loc2 %d (to %#x)", d, r.Offset), 0x03, binary.LittleEndian.AppendUint16(nil, uint16(d)))
		}
		last = r.Offset
		if r.Undefined { // a Resume: the caller cannot be found
			fde.register("DW_CFA_undefined", 0x07, table.ReturnColumn)
			// Only the return column's rule changes: state it again next.
			prev.Saved, undefined = slices.DeleteFunc(slices.Clone(prev.Saved), ra), true
			continue
		}
		fde.state(&prev, r, first.Saved)
		if undefined && !slices.ContainsFunc(r.Saved, ra) {
			fde.register("DW_CFA_restore_extended", 0x06, table.ReturnColumn)
		}
		prev, undefined = r, false
	}
	return cie, fde
}

func main() {
	arch := flag.String("arch", runtime.GOARCH, "target: amd64, 386, arm64, riscv64, loong64 or ppc64le")
	flag.Parse()
	if err := run(os.Stdout, *arch); err != nil {
		log.Fatal(err)
	}
}
