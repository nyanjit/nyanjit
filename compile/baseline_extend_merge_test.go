package compile_test

import (
	"regexp"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// extendShapes are extendBuild's shapes, each with whether its arm64 code
// has neither a 32-bit sign extension (SXTW) nor a narrowing to 32 bits
// (UBFX #0, #32).
var extendShapes = []struct {
	shape string
	lean  bool
}{
	{"load8", true},     // Load8, SignExtend 32 <- 8, SignExtend 64 <- 32
	{"load16", true},    // the same from Load16
	{"cast8", true},     // from the low byte of a parameter
	{"branch", true},    // load8's result tested against 0 by a branch
	{"shared", true},    // the 32-bit extension is also returned (SXTB W)
	{"cross", false},    // the two extensions in different blocks
	{"cmp", true},       // a signed 64-bit Compare cast to 32 bits
	{"fcmp", true},      // an FCompare of binary64 values cast to 32 bits
	{"cmp8", true},      // a Compare cast to 8 bits
	{"wide", true},      // a 64-bit Sub cast to 32 bits is a 32-bit SUB
	{"extend32", false}, // SignExtend 64 <- 32 of a SignExtend 32 <- 32 of a narrowed parameter
	{"narrower", true},  // SignExtend 64 <- 8 of a SignExtend 32 <- 16 (SXTH W)
}

// extendBuild builds shape (extendShapes) as f(p, x, y) over the bytes at
// p; every shape returns a 64-bit value.
func extendBuild(shape string) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	p, x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	widen := func(b ir.Block, v int) int { return add(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v}) }
	twice := func(b ir.Block, v int, from uint64) int {
		in := add(b, ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: v, Imm: from})
		return add(b, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: in, Imm: 32})
	}
	switch shape {
	case "load8", "branch":
		v := twice(e, add(e, ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: p}), 8)
		if shape == "load8" {
			pb.Return(e, v)
			break
		}
		neg, pos := pb.NewBlock(), pb.NewBlock()
		pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: v}, neg, nil, pos, nil)
		pb.Return(neg, add(neg, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1}))
		pb.Return(pos, add(pos, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 2}))
	case "load16":
		pb.Return(e, twice(e, add(e, ir.Instruction{Op: ir.OpLoad16, Bits: 16, A: p}), 16))
	case "cast8":
		pb.Return(e, twice(e, add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 8, A: x}), 8))
	case "shared":
		in := add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: add(e, ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: p}), Imm: 8})
		out := add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: in, Imm: 32})
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: out, B: add(e, ir.Instruction{Op: ir.OpShiftLeft, Bits: 64, A: widen(e, in), Imm: 32})}))
	case "cross":
		in := add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 16, A: x}), Imm: 16})
		next := pb.NewBlock()
		pb.Jump(e, next)
		pb.Return(next, add(next, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: in, Imm: 32}))
	case "cmp", "cmp8":
		c := add(e, ir.Instruction{Op: ir.OpCompare, Bits: 64, A: x, B: y, Imm: uint64(ir.BranchLess)})
		w := uint8(32)
		if shape == "cmp8" {
			w = 8
		}
		pb.Return(e, widen(e, add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: w, A: c})))
	case "fcmp":
		fx := add(e, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: x})
		fy := add(e, ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: y})
		c := add(e, ir.Instruction{Op: ir.OpFCompare, Bits: 64, A: fx, B: fy, Imm: uint64(ir.FloatLess)})
		pb.Return(e, widen(e, add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: c})))
	case "wide":
		pb.Return(e, widen(e, add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: add(e, ir.Instruction{Op: ir.OpSub, Bits: 64, A: x, B: y})})))
	case "extend32":
		pb.Return(e, twice(e, add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x}), 32))
	case "narrower":
		in := add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 16, A: x}), Imm: 16})
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: in, Imm: 8}))
	}
	return pb.Seal()
}

// extendModel is extendBuild's shape in Go, for the byte b at p.
func extendModel(shape string, b uint16, x, y uint64) uint64 {
	s8 := uint64(int64(int8(b)))
	switch shape {
	case "load8":
		return s8
	case "branch":
		if int8(b) < 0 {
			return 1
		}
		return 2
	case "load16":
		return uint64(int64(int16(b)))
	case "cast8":
		return uint64(int64(int8(x)))
	case "shared":
		return s8 ^ uint64(uint32(s8))<<32
	case "cross":
		return uint64(int64(int16(x)))
	case "cmp", "cmp8":
		if int64(x) < int64(y) {
			return 1
		}
		return 0
	case "fcmp":
		if float64(int64(x)) < float64(int64(y)) {
			return 1
		}
		return 0
	case "wide":
		return uint64(uint32(x - y))
	case "extend32":
		return uint64(int64(int32(x)))
	case "narrower":
		return uint64(int64(int8(x)))
	}
	panic(shape)
}

// TestBaselineExtendListing checks that on arm64 a 64-bit sign extension
// of a narrower 32-bit one is one SBFM from the narrow width, and that a
// comparison cast to a narrower width is not narrowed, while the controls
// keep their code. Every shape lowers on every target.
func TestBaselineExtendListing(t *testing.T) {
	sxtw := regexp.MustCompile(`(?m)\ssbfm X\d+, X\d+, #0, #31$`)
	ubfx := regexp.MustCompile(`(?m)\subfm X\d+, X\d+, #0, #31$`)
	for _, c := range extendShapes {
		p, err := extendBuild(c.shape)
		if err != nil {
			t.Fatal(c.shape, err)
		}
		for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s on %s: %v", c.shape, arch, err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatalf("%s on %s: %v", c.shape, arch, err)
			}
			if arch != "arm64" {
				continue
			}
			lean := !sxtw.MatchString(listing) && !ubfx.MatchString(listing)
			if lean != c.lean {
				t.Errorf("%s: no SXTW and no UBFX #0, #32 is %v, want %v:\n%s", c.shape, lean, c.lean, listing)
			}
		}
	}
}
