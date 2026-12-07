package compile_test

import (
	"regexp"
	"runtime"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// narrowSignShapes are narrowSignBuild's shapes: sign tests of a 64-bit
// sign extension, which test the narrower value's sign bit on arm64, and
// ANDs of a sign extension with a mask, which read the value itself.
var narrowSignShapes = []string{
	"lt8",        // sext64(x8) < 0
	"ge16",       // sext64(x16) >= 0
	"lt32",       // sext64(x32) < 0 of a truncated parameter
	"lt32add",    // sext64(x32 + y32) < 0: ADDS sets the flags (control)
	"lt8wide",    // sext64 from 8 bits of x32 < 0
	"lt8to32",    // sext32(x8) < 0: a 32-bit image, negative only on 386
	"withvalue8", // sext64(x8) < a constant operand 0
	"lt8twice",   // sext64(x8) < 0, the extension also returned
	"lt8far",     // sext64(x8) < 0 over bodies beyond TBZ's reach (the long form)
	"mask8",      // and32(sext32(x8), 0xff)
	"mask16",     // and32(sext32(x16), 0xffff)
	"mask8_64",   // and64(sext64(x8), 0xff)
	"mask8wide",  // and32(sext32 from 8 bits of x32, 0xff): x32 & 0xff
	"mask7f",     // and32(sext32(x8), 0x7f) (control)
}

// narrowSignBuild builds shape as f(x, y): a sign test returns 1 on its
// true edge and 2 on its false edge (lt8twice adds the extension), a mask
// shape returns the AND widened to 64 bits.
func narrowSignBuild(shape string) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	konst := func(b ir.Block, bits uint8, v uint64) int {
		return add(b, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: v})
	}
	narrow := func(v int, bits uint8) int { return add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: v}) }
	sext := func(bits uint8, v int, from uint64) int {
		return add(e, ir.Instruction{Op: ir.OpSignExtend, Bits: bits, A: v, Imm: from})
	}
	mask := func(bits uint8, v int, m uint64) {
		r := add(e, ir.Instruction{Op: ir.OpAnd, Bits: bits, A: v, B: konst(e, bits, m)})
		if bits < 64 {
			r = add(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: r})
		}
		pb.Return(e, r)
	}
	leaf := &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess}
	switch shape {
	case "lt8", "lt8twice", "lt8far":
		leaf.Value = sext(64, narrow(x, 8), 8)
	case "ge16":
		leaf.Value, leaf.Condition = sext(64, narrow(x, 16), 16), ir.BranchGreaterEqual
	case "lt32":
		leaf.Value = sext(64, narrow(x, 32), 32)
	case "lt32add":
		leaf.Value = sext(64, add(e, ir.Instruction{Op: ir.OpAdd, Bits: 32, A: narrow(x, 32), B: narrow(y, 32)}), 32)
	case "lt8wide":
		leaf.Value = sext(64, narrow(x, 32), 8)
	case "lt8to32":
		leaf.Value = sext(32, narrow(x, 8), 8)
	case "withvalue8":
		leaf.Value, leaf.WithValue, leaf.Other = sext(64, narrow(x, 8), 8), true, konst(e, 64, 0)
	case "mask8":
		mask(32, sext(32, narrow(x, 8), 8), 0xff)
		return pb.Seal()
	case "mask16":
		mask(32, sext(32, narrow(x, 16), 16), 0xffff)
		return pb.Seal()
	case "mask8_64":
		mask(64, sext(64, narrow(x, 8), 8), 0xff)
		return pb.Seal()
	case "mask8wide":
		mask(32, sext(32, narrow(x, 32), 8), 0xff)
		return pb.Seal()
	case "mask7f":
		mask(32, sext(32, narrow(x, 8), 8), 0x7f)
		return pb.Seal()
	}
	yes, no := pb.NewBlock(), pb.NewBlock()
	pb.Branch(e, leaf, yes, nil, no, nil)
	for _, edge := range []struct {
		b ir.Block
		k uint64
	}{{yes, 1}, {no, 2}} {
		r := konst(edge.b, 64, edge.k)
		if shape == "lt8twice" {
			r = add(edge.b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: leaf.Value, B: r})
		}
		if shape == "lt8far" {
			// More than 8,192 instructions on each edge: wherever the
			// branch goes, it jumps over one of them, beyond ±32 KiB.
			v := add(edge.b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: y, B: r})
			for range 9000 {
				v = add(edge.b, ir.Instruction{Op: ir.OpXor, Bits: 64, A: v, B: y})
			}
			r = add(edge.b, ir.Instruction{Op: ir.OpSub, Bits: 64, A: add(edge.b, ir.Instruction{Op: ir.OpSub, Bits: 64, A: v, B: y}), B: y})
		}
		pb.Return(edge.b, r)
	}
	return pb.Seal()
}

// narrowSignModel is narrowSignBuild's shape in Go.
func narrowSignModel(shape string, x, y uint64) uint64 {
	branch := func(taken bool) uint64 {
		if taken {
			return 1
		}
		return 2
	}
	s8 := int64(int8(uint8(x)))
	switch shape {
	case "lt8", "lt8wide", "withvalue8":
		return branch(s8 < 0)
	case "lt8far":
		return branch(s8 < 0) - y
	case "lt8twice":
		return uint64(s8) + branch(s8 < 0)
	case "lt8to32":
		// Comparisons read the register image (docs/ir.md): a 32-bit value
		// fills the register only on 386.
		return branch(runtime.GOARCH == "386" && s8 < 0)
	case "ge16":
		return branch(int64(int16(uint16(x))) >= 0)
	case "lt32":
		return branch(int32(uint32(x)) < 0)
	case "lt32add":
		return branch(int32(uint32(x)+uint32(y)) < 0)
	case "mask8", "mask8_64":
		return uint64(uint8(x))
	case "mask16":
		return uint64(uint16(x))
	case "mask8wide":
		return uint64(uint32(x) & 0xff)
	case "mask7f":
		return uint64(uint32(int32(int8(uint8(x)))) & 0x7f)
	}
	panic(shape)
}

// TestBaselineNarrowSignListing checks on arm64 that a sign test of a sign
// extension branches on the narrower value's sign bit (TBZ/TBNZ #7, #15 or
// #31) with no extension, that a 32-bit sum keeps ADDS, that an AND of a
// sign extension with its width's mask emits neither, and that hardened
// code keeps the extension.
func TestBaselineNarrowSignListing(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	bit := regexp.MustCompile(`(?m)\stbn?z W\d+, #(7|15|31),`)
	extend := regexp.MustCompile(`(?m)\ssbfm `)
	and := regexp.MustCompile(`(?m)\sand `)
	adds := regexp.MustCompile(`(?m)\sadds `)
	for _, shape := range narrowSignShapes {
		for _, harden := range []bool{false, true} {
			p, err := narrowSignBuild(shape)
			if err != nil {
				t.Fatal(shape, err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Harden: harden})
			if err != nil {
				t.Fatalf("%s harden %v: %v", shape, harden, err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			check := func(what string, re *regexp.Regexp, want bool) {
				if got := re.MatchString(l); got != want {
					t.Errorf("%s harden %v: %s %v, want %v:\n%s", shape, harden, what, got, want, l)
				}
			}
			switch {
			case harden && (shape == "lt8" || shape == "ge16"):
				check("narrow sign branch", bit, false)
				check("sign extension", extend, true)
			case harden:
			case shape == "lt8to32":
				check("narrow sign branch", bit, false)
			case shape == "lt32add":
				check("narrow sign branch", bit, false)
				check("ADDS", adds, true)
			case shape == "lt8twice":
				check("narrow sign branch", bit, true)
			case shape == "mask7f":
				check("sign extension", extend, true)
			case shape == "mask8wide":
				check("sign extension", extend, false)
				check("AND", and, true)
			case shape == "mask8" || shape == "mask16" || shape == "mask8_64":
				check("sign extension", extend, false)
				check("AND", and, false)
			default:
				check("narrow sign branch", bit, true)
				check("sign extension", extend, false)
			}
		}
	}
}
