package irinterp_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

func TestPackedEstimatesInIR(t *testing.T) {
	typ := ir.Vec(8, 32)
	for id, want := range map[intrinsic.ID]uint64{intrinsic.RCPPS: 0x3e800000, intrinsic.RSQRTPS: 0x3efffe00} {
		p := &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpConst, Bits: 32, Imm: 0x40800000},
			{Op: ir.OpVSplat, Type: typ, Bits: 32, A: 0},
			{Op: ir.OpIntrinsic, Imm: uint64(id), Type: typ, Bits: 32, Args: []int{1}},
			{Op: ir.OpVZeroUpper}, {Op: ir.OpVZeroAll},
			{Op: ir.OpVExtract, Bits: 32, A: 2, Imm: 7},
		}, Result: 5}
		if got := run(t, p, nil, nil).Lo; got != want {
			t.Fatalf("%s: got %08x want %08x", id, got, want)
		}
	}
}
