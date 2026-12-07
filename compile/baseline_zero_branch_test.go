package compile_test

import (
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// zeroBranchShapes are zeroBranchBuild's shapes with the arm64 branch each
// should take: a register zero test (CBZ/CBNZ), a sign-bit test (TBZ/TBNZ
// on bit 63), or the flags of an earlier SUBS.
var zeroBranchShapes = []struct {
	shape, arm64 string
}{
	{"eq", "zero"},        // x == 0
	{"ne", "zero"},        // x != 0
	{"lt", "sign"},        // x < 0, signed
	{"ge", "sign"},        // x >= 0, signed
	{"lt32", "sign"},      // a 32-bit value < 0: its image is never negative
	{"withvalue", "sign"}, // x < a constant operand 0
	{"flags", "flags"},    // x - y == 0 reads the SUBS flags
	{"far", "sign"},       // x < 0 over a body beyond TBZ's reach (the long form)
	{"cmp5", "compare"},   // x < 5 compares
}

// zeroBranchBuild builds shape (zeroBranchShapes) as f(x, y), returning 1
// on the predicate's true edge and 2 on its false edge; the far shape runs a
// long body on both edges and returns 1 - y or 2 - y.
func zeroBranchBuild(shape string) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	konst := func(b ir.Block, v uint64) int { return add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare, Value: x}
	switch shape {
	case "eq", "far":
		leaf.Condition = ir.BranchEqual
		if shape == "far" {
			leaf.Condition = ir.BranchLess
		}
	case "ne":
		leaf.Condition = ir.BranchNotEqual
	case "lt":
		leaf.Condition = ir.BranchLess
	case "ge":
		leaf.Condition = ir.BranchGreaterEqual
	case "lt32":
		leaf.Condition = ir.BranchLess
		leaf.Value = add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x})
	case "withvalue":
		leaf.Condition, leaf.WithValue, leaf.Other = ir.BranchLess, true, konst(e, 0)
	case "flags":
		leaf.Condition = ir.BranchEqual
		leaf.Value = add(e, ir.Instruction{Op: ir.OpSub, Bits: 64, A: x, B: y})
	case "cmp5":
		leaf.Condition, leaf.Immediate = ir.BranchLess, 5
	}
	yes, no := pb.NewBlock(), pb.NewBlock()
	pb.Branch(e, leaf, yes, nil, no, nil)
	result := func(b ir.Block, k uint64) int {
		r := konst(b, k)
		if shape == "far" {
			// More than 8,192 instructions on each edge: wherever the
			// branch goes, it jumps over one of them, beyond TBZ's ±32 KiB.
			v := add(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: y, B: r})
			for range 9000 {
				v = add(b, ir.Instruction{Op: ir.OpXor, Bits: 64, A: v, B: y})
			}
			r = add(b, ir.Instruction{Op: ir.OpSub, Bits: 64, A: add(b, ir.Instruction{Op: ir.OpSub, Bits: 64, A: v, B: y}), B: y})
		}
		return r
	}
	pb.Return(yes, result(yes, 1))
	pb.Return(no, result(no, 2))
	return pb.Seal()
}

// zeroBranchModel is zeroBranchBuild's shape in Go.
func zeroBranchModel(shape string, x, y uint64) uint64 {
	var taken bool
	switch shape {
	case "eq":
		taken = x == 0
	case "ne":
		taken = x != 0
	case "lt", "withvalue":
		taken = int64(x) < 0
	case "ge":
		taken = int64(x) >= 0
	case "lt32":
		// The register image, compared at the register's width: a
		// zero-extended 32-bit value is never negative at 64 bits, but
		// fills a 386 register (docs/ir.md, comparison width).
		taken = runtime.GOARCH == "386" && int32(x) < 0
	case "flags":
		taken = x-y == 0
	case "cmp5":
		taken = int64(x) < 5
	case "far":
		// k + y, then 9,000 XORs with y (an even count), minus y twice.
		if int64(x) < 0 {
			return 1 - y
		}
		return 2 - y
	}
	if taken {
		return 1
	}
	return 2
}

// TestBaselineZeroBranchListing checks that on arm64 a zero test branches
// with CBZ or CBNZ and a sign test with TBZ or TBNZ on bit 63 when no
// flags decide them, that a SUBS's flags still decide a test of its result,
// and that hardened code compares instead; loong64 branches on zero tests
// with BEQZ or BNEZ. On arm64 the report says flags are clobbered whenever
// the listing writes them, and exactly so when a shape's only other code is
// constants.
// Every shape lowers on every target.
func TestBaselineZeroBranchListing(t *testing.T) {
	zero := regexp.MustCompile(`(?m)\scbn?z [XW]\d+, 0x`)
	sign := regexp.MustCompile(`(?m)\stbn?z X\d+, #63, 0x`)
	subs := regexp.MustCompile(`(?m)\ssubs `)
	compare := regexp.MustCompile(`(?m)\scmp `)
	for _, c := range zeroBranchShapes {
		p, err := zeroBranchBuild(c.shape)
		if err != nil {
			t.Fatal(c.shape, err)
		}
		for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
			if err != nil {
				t.Fatal(err)
			}
			for _, harden := range []bool{false, true} {
				u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Harden: harden})
				if harden && (arch == "riscv64" || arch == "loong64") {
					continue // no speculation barrier: hardened labels are unsupported
				}
				if err != nil {
					t.Fatalf("%s on %s harden=%v: %v", c.shape, arch, harden, err)
				}
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case arch == "arm64" && harden:
					if zero.MatchString(l) || sign.MatchString(l) || !compare.MatchString(l) && !subs.MatchString(l) {
						t.Errorf("%s hardened: want a compare and no register branch:\n%s", c.shape, l)
					}
				case arch == "arm64":
					got := map[bool]string{true: "zero"}[zero.MatchString(l)]
					if sign.MatchString(l) {
						got = "sign"
					}
					if got == "" && subs.MatchString(l) && !compare.MatchString(l) {
						got = "flags"
					}
					if got == "" && compare.MatchString(l) {
						got = "compare"
					}
					// A listing that writes flags must report them; a shape
					// with no operation besides the branch reports exactly.
					pure := c.shape != "lt32" && c.shape != "far" && c.shape != "flags"
					if writes, reported := flagWriter.MatchString(l), u.Report().FlagsClobbered(); writes && !reported || pure && writes != reported {
						t.Errorf("%s: FlagsClobbered %v, flag writer in the listing %v:\n%s", c.shape, reported, writes, l)
					}
					if got != c.arm64 {
						t.Errorf("%s: branch %q, want %q:\n%s", c.shape, got, c.arm64, l)
					}
				case arch == "loong64" && c.arm64 == "zero":
					if !strings.Contains(l, "beqz ") && !strings.Contains(l, "bnez ") {
						t.Errorf("%s loong64: want BEQZ or BNEZ:\n%s", c.shape, l)
					}
				}
			}
		}
	}
}
