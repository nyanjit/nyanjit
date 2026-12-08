package compile_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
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
			vs[k] = b.LoadBits(b.Add(p, b.ConstNative(uintptr(8*k))), 64)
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
