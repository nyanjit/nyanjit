package compile_test

import (
	"regexp"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func halfwordIndexProgram(kind string) *ir.Program {
	if kind == "signedIndex" {
		return signedIndexProgram(2, 16)
	}
	ops := []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpAddScaled, A: 0, B: 1, Bits: 64, Imm: 2},
		{Op: ir.OpLoad16, A: 2, Bits: 16},
	}
	switch kind {
	case "signed32", "signed64":
		bits := uint8(64)
		if kind == "signed32" {
			bits = 32
		}
		ops = append(ops, ir.Instruction{Op: ir.OpSignExtend, A: 3, Imm: 16, Bits: bits})
	case "scale4":
		ops[2].Imm = 4
	case "bigEndian":
		ops[3].ByteOrder = ir.ByteOrderBigEndian
	case "secondReader":
		ops = append(ops, ir.Instruction{Op: ir.OpCastUnsigned, A: 3, Bits: 64}, ir.Instruction{Op: ir.OpAdd, A: 4, B: 2, Bits: 64})
	case "store":
		ops[3] = ir.Instruction{Op: ir.OpStore16, A: 2, B: 1, Bits: 16}
		return &ir.Program{Instructions: ops, Result: 1}
	}
	return &ir.Program{Instructions: ops, Result: len(ops) - 1}
}

func TestARM64HalfwordIndexListing(t *testing.T) {
	for _, tc := range []struct{ kind, op, shift string }{
		{"unsigned", "ldrh W", ""},
		{"signed32", "ldrsh W", ""},
		{"signed64", "ldrsh X", ""},
		{"secondReader", "ldrh W", "lsl #1"},
		{"store", "strh W", "lsl #1"},
		{"bigEndian", "ldr[bh] W", "lsl #1"},
		{"signedIndex", "ldrh W", "sxtw #1"},
		{"scale4", "ldrh W", "lsl #2"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			l, err := lowerListing(halfwordIndexProgram(tc.kind), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			mem := tc.op + `[0-9]+, \[X[0-9]+`
			add := `add X[0-9]+, X[0-9]+, [WX][0-9]+, `
			if tc.shift == "" {
				if !regexp.MustCompile(mem+`, X[0-9]+, lsl #1\]`).MatchString(l) || regexp.MustCompile(add).MatchString(l) {
					t.Fatalf("want indexed %s without separate ADD:\n%s", tc.op, l)
				}
			} else if !regexp.MustCompile(add+tc.shift).MatchString(l) || !regexp.MustCompile(mem+`\]`).MatchString(l) {
				t.Fatalf("want separate ADD (%s) and %s:\n%s", tc.shift, tc.op, l)
			}
		})
	}
}
