package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// indexedLoadProgram keeps the address live past the load for "reuse".
// The FP cases keep all the loaded values live until the reduction.
func indexedLoadProgram(t *testing.T, kind string, count int) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	base, index := b.Param(), b.Param()
	scale := uint64(4)
	if kind == "x" || kind == "d" || kind == "reuse" {
		scale = 8
	}
	var addr n.Value
	values := make([]n.Value, count)
	for i := range values {
		k := index
		if i != 0 {
			k = b.Add(index, b.Const(uint64(i)))
		}
		addr = b.Add(base, b.Mul(k, b.Literal(scale)))
		if scale == 4 {
			values[i] = b.Load32(addr)
		} else {
			values[i] = b.Load64(addr)
		}
	}
	v := values[0]
	switch kind {
	case "reuse":
		v = b.Add(v, b.Sub(addr, base))
	case "w":
		v = b.CastUnsigned(v, 64)
	case "sw":
		v = b.SignExtend(v, 32)
	case "s", "d":
		for _, x := range values[1:] {
			v = b.FAdd(v, x)
		}
		if kind == "s" {
			v = b.CastUnsigned(v, 64)
		}
	}
	b.Return(v)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestARM64IndexedLoadListing(t *testing.T) {
	spec := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
	for _, tc := range []struct {
		kind, op     string
		shift, count int
	}{
		{"w", "ldr W", 2, 1}, {"sw", "ldrsw X", 2, 1}, {"x", "ldr X", 3, 1}, {"s", "ldr S", 2, 40}, {"d", "ldr D", 3, 40},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			l, err := lowerListing(indexedLoadProgram(t, tc.kind, tc.count), spec, compile.Func{})
			if err != nil {
				t.Fatal(err)
			}
			re := regexp.MustCompile(fmt.Sprintf(`%s\d+, \[X\d+, X\d+, lsl #%d\]`, tc.op, tc.shift))
			if !re.MatchString(l) {
				t.Errorf("missing %s in\n%s", re, l)
			}
		})
	}
}

func TestARM64IndexedLoadFallback(t *testing.T) {
	for _, kind := range []string{"baseline", "harden", "endian", "scale", "reuse", "constant"} {
		t.Run(kind, func(t *testing.T) {
			spec := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
			ops := []ir.Instruction{
				{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
				{Op: ir.OpAddScaled, A: 0, B: 1, Bits: 64, Imm: 8},
				{Op: ir.OpLoad64, A: 2, Bits: 64},
			}
			switch kind {
			case "baseline":
				spec.Tier = compile.TierBaseline
			case "endian":
				ops[3].ByteOrder = ir.ByteOrderBigEndian
			case "scale":
				ops[2].Imm = 4
			case "reuse":
				ops = append(ops, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 3, B: 2})
			case "constant":
				ops[1] = ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 3}
			}
			l, err := lowerListing(&ir.Program{Instructions: ops, Result: len(ops) - 1}, spec, compile.Func{Harden: kind == "harden"})
			if err != nil {
				t.Fatal(err)
			}
			if regexp.MustCompile(`ldr .*\[X\d+, X\d+, lsl`).MatchString(l) {
				t.Errorf("unexpected scaled load in\n%s", l)
			}
		})
	}
}
