package irinterp_test

import (
	"runtime"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestResultless runs functions without a result (Signature lists empty
// Results), straight-line and with control: their stores happen, and they
// return a 64-bit 0 that any native word matches.
func TestResultless(t *testing.T) {
	for _, control := range []bool{false, true} {
		pb := ir.NewProgramBuilder()
		pb.Results()
		entry := pb.Entry()
		p := pb.Param(entry, abi.Word{Bits: ir.NativeWidth})
		x := pb.Append(entry, ir.Instruction{Op: ir.OpLoad64, A: p})
		seven := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Imm: 7})
		if control {
			done := pb.NewBlock()
			body := pb.NewBlock()
			pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, done, nil, body, nil)
			pb.Append(body, ir.Instruction{Op: ir.OpStore64, A: p, B: seven})
			pb.Return(body)
			entry = done
		}
		sum := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, A: x, B: seven})
		pb.Append(entry, ir.Instruction{Op: ir.OpStore64, A: p, B: sum})
		pb.Return(entry)
		program, err := pb.Seal()
		if err != nil {
			t.Fatalf("control %v: %v", control, err)
		}
		for _, initial := range []uint64{0, 5} {
			cell := new(uint64)
			*cell = initial
			want := initial + 7
			if control && initial != 0 {
				want = 7
			}
			r, err := irinterp.Run(program, []uint64{uint64(uintptr(unsafe.Pointer(cell)))}, nil)
			runtime.KeepAlive(cell)
			if err != nil {
				t.Fatalf("control %v, %d: %v", control, initial, err)
			}
			if *cell != want {
				t.Errorf("control %v, %d: stored %d, want %d", control, initial, *cell, want)
			}
			if r.Lo != 0 || r.Hi != 0 || r.Bits != 64 || !r.Unspecified || r.Values != nil {
				t.Errorf("control %v, %d: result %+v, want a 64-bit unspecified 0", control, initial, r)
			}
		}
	}
}
