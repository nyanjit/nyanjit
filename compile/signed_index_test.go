package compile_test

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func signedIndexProgram(scale uint64, width uint8) *ir.Program {
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 32},
		{Op: ir.OpSignExtend, A: 1, Bits: 64, Imm: 32},
		{Op: ir.OpAddScaled, A: 0, B: 2, Imm: scale, Bits: 64},
	}
	if width != 0 {
		o := ir.OpLoad32
		if width == 64 {
			o = ir.OpLoad64
		}
		ops = append(ops, ir.Instruction{Op: o, A: 3, Bits: width, Aligned: width == 32})
	}
	return &ir.Program{Instructions: ops, Result: len(ops) - 1}
}

func TestSignedIndexListing(t *testing.T) {
	check := func(p *ir.Program, want string) {
		t.Helper()
		l, err := lowerListing(p, compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(l, want) || strings.Contains(l, "sxtw") != strings.Contains(want, "sxtw") {
			t.Errorf("want %q in %s", want, l)
		}
	}
	check(signedIndexProgram(4, 0), "add X0, X0, W1, sxtw #2")
	check(signedIndexProgram(4, 32), "ldr W0, [X0, W1, sxtw #2]")
	check(signedIndexProgram(8, 64), "ldr X0, [X0, W1, sxtw #3]")
	check(signedIndexProgram(4, 64), "add X0, X0, W1, sxtw #2")
	check(signedIndexProgram(16, 0), "sxtw #4")
	check(signedIndexProgram(32, 0), "sbfm")
	big := signedIndexProgram(4, 32)
	big.Instructions[4].ByteOrder = ir.ByteOrderBigEndian
	check(big, "sxtw #2")
	unsigned := signedIndexProgram(8, 64)
	unsigned.Instructions[2] = ir.Instruction{Op: ir.OpCastUnsigned, A: 1, Bits: 64}
	check(unsigned, "lsl #3")
	for _, v := range []int{2, 3} {
		p := signedIndexProgram(8, 64)
		p.Instructions = append(p.Instructions, ir.Instruction{Op: ir.OpAdd, A: 4, B: v, Bits: 64})
		p.Result = 5
		if v == 2 {
			check(p, "sbfm")
		} else {
			check(p, "add X0, X0, W1, sxtw #3")
		}
	}
}
