package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// lowWordShape builds a branch or a value on narrow operands whose upper
// register bits no reader looks at.
func lowWordShape(shape string) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	add := func(ins ir.Instruction) int { return pb.Append(e, ins) }
	branch := func(pred *ir.PredicateExpr) {
		t, f := pb.NewBlock(), pb.NewBlock()
		pb.Branch(e, pred, t, nil, f, nil)
		pb.Return(t, pb.Append(t, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1}))
		pb.Return(f, pb.Append(f, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 2}))
	}
	leaf := func(c ir.BranchCondition, a, b int) *ir.PredicateExpr {
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: a, WithValue: true, Other: b}
	}
	switch shape {
	case "byte": // int c = p[0]; c >= 0x80, as Builder.Compare emits it
		p := pb.Param(e, abi.Word{Bits: 64})
		c := add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: add(ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: p})})
		k := add(ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 0x80})
		branch(leaf(ir.BranchGreaterEqual, add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: c, Imm: 32}), add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: k, Imm: 32})))
	case "sbyte": // *p < x for a signed char *p and an int x
		p, x := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 32})
		c := add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: add(ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: p}), Imm: 8})
		branch(leaf(ir.BranchLess, add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: c, Imm: 32}), add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: x, Imm: 32})))
	case "sreg": // a signed char held in a register against an int
		c0, x := pb.Param(e, abi.Word{Bits: 32}), pb.Param(e, abi.Word{Bits: 32})
		c := add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: c0, Imm: 8})
		branch(leaf(ir.BranchLess, add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: c, Imm: 32}), add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: x, Imm: 32})))
	case "shreg": // a short held in a register against an int
		c0, x := pb.Param(e, abi.Word{Bits: 32}), pb.Param(e, abi.Word{Bits: 32})
		c := add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: c0, Imm: 16})
		branch(leaf(ir.BranchGreater, add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: c, Imm: 32}), add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: x, Imm: 32})))
	case "lowcmp": // a Compare at 32 bits of casts of 64-bit values and of a 64-bit constant
		x := pb.Param(e, abi.Word{Bits: 64})
		k := add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
		c := add(ir.Instruction{Op: ir.OpCompare, Bits: 32, Imm: uint64(ir.BranchLess), A: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x}), B: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: k})})
		pb.Return(e, add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: c}))
	case "lowleaf": // a branch on two narrowing casts
		x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
		branch(leaf(ir.BranchBelow, add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x}), add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: y})))
	case "lowmul": // narrowing casts feeding a 32-bit Mul and Add
		x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
		cx, cy := add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x}), add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: y})
		m := add(ir.Instruction{Op: ir.OpMul, Bits: 32, A: cx, B: cy})
		pb.Return(e, add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: add(ir.Instruction{Op: ir.OpAdd, Bits: 32, A: m, B: cx})}))
	}
	return pb.Seal()
}

// TestBaselineLowWordListing checks that readers of the low 32 bits of a
// value read it as it is: no extension before a compare of sign-extended 32-bit
// values or of casts to 32 bits, none before a 32-bit Mul or Add, and a
// constant extension or cast folded into an immediate.
func TestBaselineLowWordListing(t *testing.T) {
	ext := func(arch string) string {
		return map[string]string{"arm64": `\s(sbfm|ubfm) X`, "amd64": `\s(movsxd|mov E[A-Z]+, E[A-Z]+|mov R\d+D, R\d+D)\b`, "ppc64le": `\s(extsw|rldicl) `}[arch]
	}
	cases := []struct {
		arch, shape string
		none        []string // regexps no line may match
		some        []string // regexps some line must match
	}{
		{"arm64", "byte", []string{ext("arm64"), `movz X\d+, #0x80`}, []string{`cmp X\d+, #128`}},
		{"amd64", "byte", []string{`movsxd`}, []string{`cmp R[A-Z]+, 128`}},
		{"riscv64", "byte", []string{`addiw`}, nil},
		{"loong64", "byte", []string{`slli\.w`}, nil},
		{"ppc64le", "byte", []string{`extsw`, `li r\d+, 128`}, []string{`cmpd? r\d+, r\d+|cmpdi`}},
		{"arm64", "sbyte", []string{ext("arm64")}, []string{`ldrsb W\d+`, `cmp W\d+, W\d+`}},
		{"amd64", "sreg", []string{`movsxd`, `movsx R[A-Z0-9]+, `}, []string{`movsx E[A-Z0-9]+, DIL`, `cmp E[A-Z0-9]+, E[A-Z0-9]+`}},
		{"amd64", "shreg", []string{`movsxd`, `movsx R[A-Z0-9]+, `}, []string{`movsx E[A-Z0-9]+, DI\b`, `cmp E[A-Z0-9]+, E[A-Z0-9]+`}},
		{"arm64", "lowcmp", []string{ext("arm64"), `movz`}, []string{`cmp W\d+, #1`}},
		{"amd64", "lowcmp", []string{`mov E[A-Z]+, E[A-Z]+`}, []string{`cmp E[A-Z]+, 1`}},
		{"ppc64le", "lowcmp", []string{`rldicl`}, []string{`cmpw `}},
		{"arm64", "lowleaf", []string{ext("arm64")}, []string{`cmp W\d+, W\d+`}},
		{"amd64", "lowleaf", []string{`mov E[A-Z]+, E[A-Z]+`}, []string{`cmp E[A-Z]+, E[A-Z]+`}},
		{"ppc64le", "lowleaf", []string{`rldicl`}, []string{`cmplw `}},
		{"arm64", "lowmul", []string{ext("arm64")}, []string{`mul W`, `add W`}},
		{"riscv64", "lowmul", []string{`(?s)srli.*srli.*mul`}, nil},
		{"loong64", "lowmul", []string{`(?s)bstrpick.*bstrpick.*mul`}, nil},
	}
	for _, c := range cases {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		p, err := lowWordShape(c.shape)
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range c.none {
			if regexp.MustCompile(`(?m)` + re).MatchString(l) {
				t.Errorf("%s %s: %q in\n%s", c.arch, c.shape, re, strings.TrimSpace(l))
			}
		}
		for _, re := range c.some {
			if !regexp.MustCompile(`(?m)` + re).MatchString(l) {
				t.Errorf("%s %s: no %q in\n%s", c.arch, c.shape, re, strings.TrimSpace(l))
			}
		}
	}
}
