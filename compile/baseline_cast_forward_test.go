package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// castForwardShapes are castForwardBuild's shapes, each with whether its
// arm64 code copies the widened value into another register first (a
// register MOV): the readers that depend only on the register image read
// the cast's operand.
var castForwardShapes = []struct {
	shape string
	moves bool
}{
	{"index", false},   // a 32-bit Var widened as an index, then Set from the load
	{"store", false},   // the widened Var as a store's index
	{"compare", false}, // a 64-bit signed Compare of a widened negative i32
	{"branch", false},  // a branch on the widened Var against a constant
	{"subzero", false}, // a 32-bit Sub widened and tested for zero and sign
	{"chain", false},   // 8 -> 32 -> 64 widenings feeding an add
	{"set", true},      // a 64-bit Var Set from the widened value keeps the cast
	{"const", true},    // a widened constant index keeps its cast (foldsIntoNext)
	{"far", true},      // the same with an index beyond any displacement (listing only)
}

// castForwardBuild builds shape (castForwardShapes) as f(p, x, y) over the
// four 32-bit words at p.
func castForwardBuild(shape string) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	p, x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	narrow := func(b ir.Block, v int, bits uint8) int {
		return add(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: v})
	}
	widen := func(b ir.Block, v int) int { return add(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v}) }
	konst := func(b ir.Block, bits uint8, v uint64) int {
		return add(b, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: v})
	}
	// i is a 32-bit Var holding x's low word masked to a word index.
	i := pb.Var(e, ir.Scalar(32), add(e, ir.Instruction{Op: ir.OpAnd, Bits: 32, A: narrow(e, x, 32), B: konst(e, 32, 12)}))
	get := func(b ir.Block) int {
		return add(b, ir.Instruction{Op: ir.OpGet, Bits: 32, Type: ir.Scalar(32), Variable: i})
	}
	set := func(b ir.Block, v int) {
		add(b, ir.Instruction{Op: ir.OpSet, Bits: 32, Type: ir.Scalar(32), Variable: i, A: v})
	}
	at := func(b ir.Block, index int) int {
		return add(b, ir.Instruction{Op: ir.OpAddScaled, Bits: 64, A: p, B: index, Imm: 1})
	}
	load32 := func(b ir.Block, address int) int {
		return add(b, ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: address, Aligned: true})
	}
	switch shape {
	case "index":
		c := widen(e, get(e))
		v := load32(e, at(e, c))
		set(e, add(e, ir.Instruction{Op: ir.OpAnd, Bits: 32, A: v, B: konst(e, 32, 12)}))
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: widen(e, get(e)), B: add(e, ir.Instruction{Op: ir.OpShiftLeft, Bits: 64, A: c, Imm: 32})}))
	case "store":
		c := widen(e, get(e))
		add(e, ir.Instruction{Op: ir.OpStore32, Bits: 32, A: at(e, c), B: narrow(e, y, 32), Aligned: true})
		pb.Return(e, widen(e, load32(e, p)))
	case "compare":
		c := widen(e, narrow(e, y, 32))
		pb.Return(e, widen(e, add(e, ir.Instruction{Op: ir.OpCompare, Bits: 64, A: c, B: konst(e, 64, 0), Imm: uint64(ir.BranchLess)})))
	case "branch":
		c := widen(e, get(e))
		yes, no := pb.NewBlock(), pb.NewBlock()
		pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: c, Immediate: 4}, yes, nil, no, nil)
		pb.Return(yes, konst(yes, 64, 1))
		pb.Return(no, widen(no, load32(no, at(no, widen(no, get(no))))))
	case "subzero":
		d := widen(e, add(e, ir.Instruction{Op: ir.OpSub, Bits: 32, A: narrow(e, x, 32), B: narrow(e, y, 32)}))
		zero, sign, other := pb.NewBlock(), pb.NewBlock(), pb.NewBlock()
		pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: d}, zero, nil, sign, nil)
		pb.Return(zero, konst(zero, 64, 7))
		pb.Branch(sign, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: widen(sign, add(sign, ir.Instruction{Op: ir.OpSub, Bits: 32, A: narrow(sign, x, 32), B: narrow(sign, y, 32)}))}, other, nil, zero, nil)
		pb.Return(other, konst(other, 64, 9))
	case "chain":
		c := widen(e, narrow(e, narrow(e, x, 8), 32))
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: c, B: y}))
	case "set":
		w := pb.Var(e, ir.Scalar(64), konst(e, 64, 0))
		c := widen(e, get(e))
		add(e, ir.Instruction{Op: ir.OpSet, Bits: 64, Type: ir.Scalar(64), Variable: w, A: c})
		set(e, konst(e, 32, 4))
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: add(e, ir.Instruction{Op: ir.OpGet, Bits: 64, Type: ir.Scalar(64), Variable: w}), B: widen(e, get(e))}))
	case "const", "far":
		index := uint64(8)
		if shape == "far" {
			index = 0xca38
		}
		pb.Return(e, widen(e, load32(e, at(e, widen(e, konst(e, 32, index))))))
	}
	return pb.Seal()
}

// castForwardModel is castForwardBuild's shape in Go, for the words m at p.
func castForwardModel(shape string, m *[4]uint32, x, y uint64) uint64 {
	i := uint64(uint32(x) & 12)
	word := func(off uint64) uint32 { return m[off/4] }
	switch shape {
	case "index":
		v := word(i)
		return uint64(v&12) ^ i<<32
	case "store":
		m[i/4] = uint32(y)
		return uint64(m[0])
	case "compare":
		return 0 // a zero-extended word is never negative at 64 bits
	case "branch":
		if i == 4 {
			return 1
		}
		return uint64(word(i))
	case "subzero":
		d := uint32(x) - uint32(y)
		if d == 0 {
			return 7
		}
		return 7 // a widened word is never below zero
	case "chain":
		return uint64(uint8(x)) + y
	case "set":
		return i + 4
	case "const":
		return uint64(word(8))
	}
	panic(shape)
}

// TestBaselineCastForwardListing checks that on arm64 the readers of a
// widened value that depend only on its register image read the narrow
// value's register, with no register MOV, while a Set of the widened value
// and a widened constant keep the cast. Every shape lowers on every target.
func TestBaselineCastForwardListing(t *testing.T) {
	move := regexp.MustCompile(`(?m)\smov X\d+, X\d+$`)
	indexed := regexp.MustCompile(`(?m)\sldr W\d+, \[X\d+, X\d+\]$`)
	for _, c := range castForwardShapes {
		p, err := castForwardBuild(c.shape)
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
			if arch != "arm64" || c.shape == "const" {
				continue
			}
			if c.shape == "far" {
				// The constant stays in a register that the load takes as
				// its index.
				if !indexed.MatchString(listing) {
					t.Errorf("far: no indexed load:\n%s", listing)
				}
				continue
			}
			// The result's move into X0 is not a copy of the widened value.
			body := strings.ReplaceAll(listing, "mov X0, ", "result ")
			if got := move.MatchString(body); got != c.moves {
				t.Errorf("%s: register MOV %v, want %v:\n%s", c.shape, got, c.moves, listing)
			}
		}
	}
}
