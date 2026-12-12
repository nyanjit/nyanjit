package compile_test

import (
	"errors"
	"golang.org/x/arch/x86/x86asm"
	"reflect"
	"slices"
	"sort"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// frameTableArchs are the targets FrameTable describes.
var frameTableArchs = []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"}

// frameTableProgram calls through its third parameter with live words
// loaded from its second, so the frame saves callee-saved registers, and
// returns early when its first is zero.
func frameTableProgram(live int) func(*n.Builder) {
	return func(b *n.Builder) {
		x, p, callee := b.Param(), b.ParamNative(), b.ParamNative()
		early := b.NewLabel()
		b.Branch(b.IsZero(x), early)
		vs := make([]n.Value, live)
		for k := range vs {
			vs[k] = b.LoadBits(b.Add(p, b.ConstNative(uint64(8*k))), 64)
		}
		s := b.CallC(callee, x)
		for k, v := range vs {
			s = b.Add(b.ShiftLeft(s, uint8(k%5+1)), v)
		}
		b.Return(s)
		b.Bind(early)
		b.Return(b.Add(x, b.Const(1)))
	}
}

// TestFrameTableContract checks the table's shape on every target and
// tier (rows in order from 0, distinct, saves sorted, the return column),
// that each call returns a new copy, that Go-managed units and a nil Unit
// are refused, and that a Stream's unit gets the table of the same code
// from Lower.
func TestFrameTableContract(t *testing.T) {
	var nilUnit *compile.Unit
	if _, err := nilUnit.FrameTable(); !errors.Is(err, compile.ErrInvalidFunction) {
		t.Errorf("nil Unit: %v", err)
	}
	columns := map[string]uint16{"amd64": 16, "386": 8, "arm64": 30, "riscv64": 1, "loong64": 1, "ppc64le": 65}
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}
	external := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: stack}
	for _, arch := range frameTableArchs {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, live := range []int{0, 6, 600} {
				b := n.NewBuilder()
				frameTableProgram(live)(b)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, p, external)
				if err != nil {
					t.Fatalf("%s %d: %v", arch, live, err)
				}
				ft, err := u.FrameTable()
				if err != nil {
					t.Fatalf("%s tier %d live %d: %v", arch, tier, live, err)
				}
				checkFrameTableShape(t, arch, ft, columns[arch], u.Report().CodeBytes())
				if arch == "amd64" && live >= 6 {
					checkAMD64SaveRows(t, u, ft)
				}
				// A new copy each call.
				again, _ := u.FrameTable()
				if !reflect.DeepEqual(ft, again) {
					t.Errorf("%s: two calls differ", arch)
				}
				if len(again.Rows) > 1 && len(again.Rows[1].Saved) > 0 {
					again.Rows[1].Saved[0].Offset++
					again.Rows[0].Offset = 99
					if third, _ := u.FrameTable(); !reflect.DeepEqual(ft, third) {
						t.Errorf("%s: a caller's change to a returned table shows in the next", arch)
					}
				}
				// A Stream's unit of the same program and Func.
				s, err := compile.NewStream(target, external)
				if err != nil {
					t.Fatal(err)
				}
				if err := compile.ProgramSegments(sealedView(p), s.Segment); err != nil {
					t.Fatalf("%s: %v", arch, err)
				}
				su, err := s.Unit()
				if err != nil {
					t.Fatalf("%s Stream: %v", arch, err)
				}
				sft, err := su.FrameTable()
				if err != nil {
					t.Fatalf("%s Stream: %v", arch, err)
				}
				checkFrameTableShape(t, arch+" Stream", sft, columns[arch], su.Report().CodeBytes())
				l1, _ := u.Listing()
				l2, _ := su.Listing()
				if l1 == l2 && !reflect.DeepEqual(ft, sft) {
					t.Errorf("%s tier %d: a Stream unit's table differs from Lower's for the same code", arch, tier)
				}
			}
		}
	}
	// Go-managed units are the Go runtime's to unwind.
	host, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	x := b.Param()
	b.Return(b.Add(x, b.Const(1)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(host, p, compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.FrameTable(); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("Go-managed unit: %v", err)
	}
}

func checkFrameTableShape(t *testing.T, name string, ft compile.FrameTable, column uint16, reported int) {
	t.Helper()
	if ft.ReturnColumn != column {
		t.Errorf("%s: return column %d, want %d", name, ft.ReturnColumn, column)
	}
	if ft.CodeBytes <= 0 || ft.CodeBytes > reported {
		t.Errorf("%s: CodeBytes %d, the report's code %d", name, ft.CodeBytes, reported)
	}
	if len(ft.Rows) == 0 || ft.Rows[0].Offset != 0 {
		t.Fatalf("%s: rows %v", name, ft.Rows)
	}
	for k, r := range ft.Rows {
		if r.Offset >= ft.CodeBytes {
			t.Errorf("%s: row %d at %d, past the code", name, k, r.Offset)
		}
		if k > 0 && (r.Offset <= ft.Rows[k-1].Offset || reflect.DeepEqual(r, frameRowAt(ft.Rows[k-1], r.Offset))) {
			t.Errorf("%s: row %d out of order or equal to the previous", name, k)
		}
		if !slices.IsSortedFunc(r.Saved, func(a, b compile.FrameSave) int { return int(a.Register) - int(b.Register) }) {
			t.Errorf("%s: row %d saves unsorted", name, k)
		}
		if r.Undefined && (r.CFAOffset != 0 || r.CFARegister != 0 || r.Saved != nil) {
			t.Errorf("%s: Undefined row %d has other fields", name, k)
		}
	}
}

func frameRowAt(r compile.FrameRow, offset int) compile.FrameRow {
	r.Offset = offset
	return r
}

// checkAMD64SaveRows decodes the actual stores independently of the walk.
// A partial Windows prologue may have executed any prefix of the stores.
func checkAMD64SaveRows(t *testing.T, u *compile.Unit, ft compile.FrameTable) {
	t.Helper()
	tmpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tmpl.LinkAt(nil, 0x10000000)
	if err != nil {
		t.Fatal(err)
	}
	dwarf := map[x86asm.Reg]uint16{x86asm.RBX: 3, x86asm.RBP: 6, x86asm.R12: 12, x86asm.R13: 13, x86asm.R14: 14, x86asm.R15: 15}
	saved := 0
	for pc := 0; pc < ft.CodeBytes; {
		ins, err := x86asm.Decode(code[pc:], 64)
		if err != nil {
			t.Fatal(err)
		}
		pc += ins.Len
		mem, ok := ins.Args[0].(x86asm.Mem)
		src, _ := ins.Args[1].(x86asm.Reg)
		reg, callee := dwarf[src]
		if ins.Op != x86asm.MOV || !ok || mem.Base != x86asm.RSP || !callee {
			if saved != 0 {
				break
			}
			continue
		}
		i := sort.Search(len(ft.Rows), func(i int) bool { return ft.Rows[i].Offset >= pc })
		if i == 0 || i == len(ft.Rows) || ft.Rows[i].Offset != pc {
			t.Fatalf("missing row after %s at %#x: %+v", ins, pc, ft.Rows)
		}
		before, after := ft.Rows[i-1], ft.Rows[i]
		want := compile.FrameSave{Register: reg, Offset: int(mem.Disp) - before.CFAOffset}
		if before.CFAOffset != after.CFAOffset || len(after.Saved) != len(before.Saved)+1 || !slices.Contains(after.Saved, want) || slices.Contains(before.Saved, want) {
			t.Fatalf("store ending at %#x: want new save %+v, got %+v -> %+v", pc, want, before, after)
		}
		for _, s := range before.Saved {
			if !slices.Contains(after.Saved, s) {
				t.Fatalf("lost save %+v at %#x", s, pc)
			}
		}
		saved++
	}
	if saved < 2 {
		t.Fatalf("only %d callee saves in fixture", saved)
	}
}
