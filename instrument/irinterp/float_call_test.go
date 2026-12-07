package irinterp_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestCallCarriesSignature passes a call's Signature to Options.Call, and
// derives one for a call without it.
func TestCallCarriesSignature(t *testing.T) {
	sig := abi.Signature{Params: []abi.Word{{Bits: 64}, {Kind: abi.WordFloat, Bits: 32}}, Results: []abi.Word{{Kind: abi.WordFloat, Bits: 32}}}
	p := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpConst, Imm: 0x1000},
		{Op: ir.OpCallC, Bits: 32, Signature: &sig, Args: []int{2, 0, 1}}}, Result: 3}
	var seen irinterp.Call
	r := run(t, p, []uint64{7, 0x3fc00000}, &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) {
		seen = c
		return 0x1_4000_0000, nil
	}})
	if !seen.Signature.Equal(sig) || seen.Target != 0x1000 || len(seen.Args) != 2 || seen.Args[1] != 0x3fc00000 {
		t.Fatalf("call %+v", seen)
	}
	if r.Lo != 0x4000_0000 || r.Bits != 32 {
		t.Fatalf("result %+v, want the binary32 bits truncated to the call's width", r)
	}
}

func TestCallDerivesSignature(t *testing.T) {
	p := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam, Bits: 16}, {Op: ir.OpConst, Imm: 0x1000},
		{Op: ir.OpCallC, Bits: 32, Args: []int{2, 0, 1}}}, Result: 3}
	var seen irinterp.Call
	run(t, p, []uint64{7, 9}, &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) {
		seen = c
		return 0, nil
	}})
	want := abi.Signature{Params: []abi.Word{{Bits: 64}, {Bits: 16}}, Results: []abi.Word{{Bits: 32}}}
	if !seen.Signature.Equal(want) {
		t.Fatalf("derived signature %+v, want %+v", seen.Signature, want)
	}
}
