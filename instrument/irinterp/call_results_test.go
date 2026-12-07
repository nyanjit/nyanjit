package irinterp_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestCallResults runs a Go call of three result words and a return of
// three values: CallResults gives the words, OpCallResult reads them at
// their widths, and Result.Values holds the return.
func TestCallResults(t *testing.T) {
	sig := &abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}, {Bits: 8}, {Kind: abi.WordFloat, Bits: 32}}}
	p := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpConst, Imm: 0x1000},
		{Op: ir.OpCallGo, Args: []int{1, 0}, Signature: sig},
		{Op: ir.OpCallResult, A: 2, Imm: 1, Bits: 8},
		{Op: ir.OpCallResult, A: 2, Imm: 2, Bits: 32},
		{Op: ir.OpAdd, A: 2, B: 0},
	}, Result: 5, ResultParts: []int{5, 3, 4}}
	var seen irinterp.Call
	opts := &irinterp.Options{CallResults: func(c irinterp.Call) ([]uint64, error) {
		seen = c
		return []uint64{c.Args[0] * 2, 0x1ff, 0x3fc00000}, nil
	}}
	r, err := irinterp.Run(p, []uint64{21}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Values, []uint64{63, 0xff, 0x3fc00000}) || r.Bits != 0 || seen.Target != 0x1000 || !seen.Signature.Equal(*sig) {
		t.Fatalf("result %+v, call %+v", r, seen)
	}
	if _, err := irinterp.Run(p, []uint64{21}, &irinterp.Options{Call: func(irinterp.Call) (uint64, error) { return 0, nil }}); !errors.Is(err, irinterp.ErrUnsupported) {
		t.Fatalf("without CallResults: %v", err)
	}
	// Two 64-bit values are the 128-bit pair.
	pair := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam}}, Result: 0, ResultParts: []int{0, 1}}
	if r, err := irinterp.Run(pair, []uint64{1, 2}, nil); err != nil || r.Bits != 128 || r.Lo != 1 || r.Hi != 2 || r.Values != nil {
		t.Fatalf("pair %+v, %v", r, err)
	}
}
