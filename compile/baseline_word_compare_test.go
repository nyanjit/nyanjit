package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// wordCompareConditions are the ten integer conditions.
var wordCompareConditions = []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual, ir.BranchLess, ir.BranchGreaterEqual,
	ir.BranchLessEqual, ir.BranchGreater, ir.BranchBelow, ir.BranchAboveEqual, ir.BranchBelowEqual, ir.BranchAbove}

// wordCompareConstants are the constants the imm and const shapes compare
// with: 64-bit sign extensions of 32-bit values, and two that are not
// (wordCompareWide), which keep the 64-bit compare.
var wordCompareConstants = []int64{0, 1, 42, -1, -5, 4095, 4096, 100000, -1 << 31, 1<<31 - 1, 1 << 31, -1<<31 - 1}

// wordCompareWide reports whether constant c is outside the signed 32-bit
// range.
func wordCompareWide(c int64) bool { return int64(int32(c)) != c }

// wordCompareShape is one branch on 64-bit sign extensions of the 32-bit
// parameters x and y.
type wordCompareShape struct {
	kind string // pair, imm, const, used, cross, wide
	cond ir.BranchCondition
	c    int64
}

// wordCompareBuild builds f(x, y): sx and sy are x and y sign-extended to 64
// bits. The pair shape branches on sx cond sy, imm on sx cond c as an
// immediate and const on sx cond c as a 64-bit constant operand; the taken
// path returns 1 and the other 2. used returns sx on the taken path and sy
// on the other, so the extensions stay. cross compares in a second block.
// wide sign-extends the low 32 bits of the 64-bit x+y instead of x.
func wordCompareBuild(s wordCompareShape) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 32}), pb.Param(e, abi.Word{Bits: 32})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	k := func(b ir.Block, v uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	sx := add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: x, Imm: 32})
	sy := add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: y, Imm: 32})
	if s.kind == "wide" {
		wx := add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: x}), B: k(e, 1<<32)})
		sx = add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: wx, Imm: 32})
	}
	at := e
	if s.kind == "cross" {
		at = pb.NewBlock()
		pb.Jump(e, at)
	}
	t, f := pb.NewBlock(), pb.NewBlock()
	pred := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: s.cond, Value: sx, WithValue: true, Other: sy}
	switch s.kind {
	case "imm":
		pred.WithValue, pred.Other, pred.Immediate = false, 0, s.c
	case "const":
		pred.Other = k(at, uint64(s.c))
	}
	pb.Branch(at, pred, t, nil, f, nil)
	if s.kind == "used" {
		pb.Return(t, sx)
		pb.Return(f, sy)
	} else {
		pb.Return(t, k(t, 1))
		pb.Return(f, k(f, 2))
	}
	return pb.Seal()
}

// wordCompareModel is wordCompareBuild in Go.
func wordCompareModel(s wordCompareShape, x, y uint32) uint64 {
	a, b := int64(int32(x)), int64(int32(y))
	if s.kind == "imm" || s.kind == "const" {
		b = s.c
	}
	var ok bool
	switch s.cond {
	case ir.BranchEqual:
		ok = a == b
	case ir.BranchNotEqual:
		ok = a != b
	case ir.BranchLess:
		ok = a < b
	case ir.BranchGreaterEqual:
		ok = a >= b
	case ir.BranchLessEqual:
		ok = a <= b
	case ir.BranchGreater:
		ok = a > b
	case ir.BranchBelow:
		ok = uint64(a) < uint64(b)
	case ir.BranchAboveEqual:
		ok = uint64(a) >= uint64(b)
	case ir.BranchBelowEqual:
		ok = uint64(a) <= uint64(b)
	case ir.BranchAbove:
		ok = uint64(a) > uint64(b)
	}
	if s.kind == "used" {
		if ok {
			return uint64(a)
		}
		return uint64(int64(int32(y)))
	}
	if ok {
		return 1
	}
	return 2
}

// wordCompareShapes lists every shape the tests run.
func wordCompareShapes() []wordCompareShape {
	var shapes []wordCompareShape
	for _, cond := range wordCompareConditions {
		for _, kind := range []string{"pair", "used", "cross", "wide"} {
			shapes = append(shapes, wordCompareShape{kind: kind, cond: cond})
		}
		for _, c := range wordCompareConstants {
			shapes = append(shapes, wordCompareShape{kind: "imm", cond: cond, c: c}, wordCompareShape{kind: "const", cond: cond, c: c})
		}
	}
	return shapes
}

// TestBaselineWordCompareListing checks that a branch on two 32-bit values'
// sign extensions, or on one and a constant, compares the 32-bit values: on
// arm64 with CMP W and no SXTW (CBZ W for an equality test against zero,
// and signTests' TBNZ on bit 31 for a sign test), on
// amd64 with a 32-bit CMP and no MOVSXD, on ppc64le with cmpw or cmplw and
// no extsw. An extension something else reads stays for it (used); one in
// another block (cross) or of a wider value (wide) keeps the 64-bit compare.
func TestBaselineWordCompareListing(t *testing.T) {
	type check struct{ word, ext *regexp.Regexp }
	checks := map[string]check{
		"arm64":   {regexp.MustCompile(`(?m)\s(cmp|cmn) W\d+, (W\d+|#)|\scbn?z W\d+|\stbn?z [XW]\d+, #31,`), regexp.MustCompile(`(?m)\ssbfm X\d+, X\d+, #0, #31$`)},
		"amd64":   {regexp.MustCompile(`(?m)\scmp E[A-Z]+|\scmp R\d+D`), regexp.MustCompile(`(?m)\smovsxd `)},
		"ppc64le": {regexp.MustCompile(`(?m)\scmpl?wi? `), regexp.MustCompile(`(?m)\sextsw `)},
	}
	for arch, c := range checks {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range wordCompareShapes() {
			p, err := wordCompareBuild(s)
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
			// used still compares the 32-bit values, and keeps the extension
			// it returns.
			wide := s.kind == "cross" || s.kind == "wide" || (s.kind == "imm" || s.kind == "const") && wordCompareWide(s.c)
			keep := s.kind == "used" || wide
			if word, ext := c.word.MatchString(l), c.ext.MatchString(l); word == wide || ext != keep {
				t.Errorf("%s %+v: word compare %v, extension %v:\n%s", arch, s, word, ext, l)
			}
		}
	}
	// riscv64 and loong64 drop the extensions of equality and unsigned
	// leaves and keep those of signed ones.
	for arch, ext := range map[string]*regexp.Regexp{"riscv64": regexp.MustCompile(`(?m)\saddiw x\d+, x\d+, 0$`), "loong64": regexp.MustCompile(`(?m)\sslli\.w r\d+, r\d+, 0$`)} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range wordCompareShapes() {
			if s.kind != "pair" && s.kind != "imm" {
				continue
			}
			p, _ := wordCompareBuild(s)
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			l, _ := u.Listing()
			signed := s.cond == ir.BranchLess || s.cond == ir.BranchLessEqual || s.cond == ir.BranchGreater || s.cond == ir.BranchGreaterEqual
			if got := ext.MatchString(l); got != (signed || s.kind == "imm" && wordCompareWide(s.c)) {
				t.Errorf("%s %+v: extension %v, want %v:\n%s", arch, s, got, signed, strings.TrimSpace(l))
			}
		}
	}
}
