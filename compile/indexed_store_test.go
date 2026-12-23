package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// indexedStoreProgram stores value (the third parameter narrowed to the
// access width, or its float conversion for "s" and "d") at base +
// index*scale and at base + (index+1)*scale, and returns 0.
func indexedStoreProgram(kind string) *ir.Program {
	bits, scale, store := uint8(32), uint64(4), ir.OpStore32
	switch kind {
	case "h":
		bits, scale, store = 16, 2, ir.OpStore16
	case "x", "d":
		bits, scale, store = 64, 8, ir.OpStore64
	}
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpCastUnsigned, Bits: bits, A: 2},
	}
	value := 3
	switch kind {
	case "s":
		ops = append(ops, ir.Instruction{Op: ir.OpFFromUnsigned, Bits: 32, A: 3})
		value = 4
	case "d":
		ops = append(ops, ir.Instruction{Op: ir.OpFFromUnsigned, Bits: 64, A: 3})
		value = 4
	}
	addr := len(ops)
	ops = append(ops,
		ir.Instruction{Op: ir.OpAddScaled, Bits: 64, A: 0, B: 1, Imm: scale},
		ir.Instruction{Op: store, Bits: bits, A: addr, B: value},
		ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1},
	)
	one := len(ops) - 1
	ops = append(ops,
		ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 1, B: one},
		ir.Instruction{Op: ir.OpAddScaled, Bits: 64, A: 0, B: one + 1, Imm: scale},
		ir.Instruction{Op: store, Bits: bits, A: one + 2, B: value},
		ir.Instruction{Op: ir.OpConst, Bits: 64},
	)
	return &ir.Program{Instructions: ops, Result: len(ops) - 1}
}

func TestARM64IndexedStoreListing(t *testing.T) {
	skipForcedSSA(t)
	spec := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
	for _, tc := range []struct {
		kind, op string
		shift    int
	}{
		{"h", "strh W", 1}, {"w", "str W", 2}, {"x", "str X", 3}, {"s", "str S", 2}, {"d", "str D", 3},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			l, err := lowerListing(indexedStoreProgram(tc.kind), spec, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			re := regexp.MustCompile(fmt.Sprintf(`%s\d+, \[X\d+, X\d+, lsl #%d\]`, tc.op, tc.shift))
			if got := len(re.FindAllString(l, -1)); got != 2 {
				t.Errorf("%d of %s, want 2, in\n%s", got, re, l)
			}
			if regexp.MustCompile(`add X\d+, X\d+, X\d+, lsl`).MatchString(l) {
				t.Errorf("unexpected scaled add in\n%s", l)
			}
		})
	}
}

// The scaled index stays an add on the baseline tier, when hardened, with
// big-endian order or another scale, when the address is stored, and for
// a scale of 0 before a byte store, whose size the helper reports as 0.
func TestARM64IndexedStoreFallback(t *testing.T) {
	skipForcedSSA(t)
	for _, kind := range []string{"baseline", "harden", "endian", "scale", "address", "zero"} {
		t.Run(kind, func(t *testing.T) {
			spec := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
			ops := []ir.Instruction{
				{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
				{Op: ir.OpAddScaled, A: 0, B: 1, Bits: 64, Imm: 8},
				{Op: ir.OpStore64, A: 3, B: 2, Bits: 64},
				{Op: ir.OpConst, Bits: 64},
			}
			switch kind {
			case "baseline":
				spec.Tier = compile.TierBaseline
			case "endian":
				ops[4].ByteOrder = ir.ByteOrderBigEndian
			case "scale":
				ops[3].Imm = 4
			case "address":
				ops[4].B = 3
			case "zero":
				ops[3].Imm = 0
				ops[4] = ir.Instruction{Op: ir.OpStore8, A: 3, B: 2, Bits: 8}
			}
			l, err := lowerListing(&ir.Program{Instructions: ops, Result: len(ops) - 1}, spec, compile.Func{Harden: kind == "harden"})
			if err != nil {
				t.Fatal(err)
			}
			if regexp.MustCompile(`str.*\[X\d+, X\d+[,\]]`).MatchString(l) {
				t.Errorf("unexpected scaled store in\n%s", l)
			}
		})
	}
}
