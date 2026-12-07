package compile_test

import (
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// signedLoadShapes are signedLoadBuild's shapes. Each folds the load into
// its sign extension (a sign-extending load) unless it is a control.
var signedLoadShapes = []struct {
	shape   string
	control bool
}{
	{"b64", false},     // Load8, SignExtend 64 <- 8
	{"h64", false},     // aligned Load16, SignExtend 64 <- 16
	{"w64", false},     // aligned Load32, SignExtend 64 <- 32
	{"b32", false},     // Load8, SignExtend 32 <- 8, widened
	{"h32", false},     // aligned Load16, SignExtend 32 <- 16, widened
	{"b32i", false},    // Load8 at p+y, SignExtend 32 <- 8, widened
	{"h32u", false},    // Load16 at p+1, not marked aligned, SignExtend 32 <- 16, widened
	{"b16", false},     // Load8, SignExtend 16 <- 8, widened
	{"merged", false},  // Load8, SignExtend 32 <- 8, SignExtend 64 <- 32
	{"disp", false},    // aligned Load16 at p+6, SignExtend 64 <- 16
	{"index", false},   // aligned Load32 at p+y, SignExtend 64 <- 32
	{"h64u", false},    // Load16 at p+1, not marked aligned, SignExtend 64 <- 16
	{"twice", true},    // the load is also read by another record
	{"narrower", true}, // Load16, SignExtend 64 <- 8
	{"big", true},      // big-endian Load16, SignExtend 64 <- 16
	{"apart", true},    // a record between the load and the extension
	{"cross", true},    // the extension in the next block
	{"stored", true},   // a store between the load and the extension
}

// signedLoadFolds reports whether arch folds shape's load. 386 extends only
// 8 and 16 bits into a 32-bit register, and riscv64 loads an access not
// marked aligned byte by byte.
func signedLoadFolds(arch, shape string, control bool) bool {
	switch {
	case control:
		return false
	case arch == "386":
		return shape == "b32" || shape == "h32" || shape == "b32i" || shape == "h32u" || shape == "b16"
	case arch == "riscv64":
		return shape != "h64u" && shape != "h32u"
	}
	return true
}

// signedLoadText matches each target's sign-extending load; ppc64le has
// none for bytes, so its byte shapes are not checked.
var signedLoadText = map[string]*regexp.Regexp{
	"arm64":   regexp.MustCompile(`(?m)\sldu?rs[bhw] [XW]\d+, \[`),
	"amd64":   regexp.MustCompile(`(?m)\smovsxd? \w+, \w+ ptr \[`),
	"386":     regexp.MustCompile(`(?m)\smovsx \w+, \w+ ptr \[`),
	"riscv64": regexp.MustCompile(`(?m)\sl[bhw] \w+, -?\d+\(`),
	"loong64": regexp.MustCompile(`(?m)\sldx?\.[bhw] `),
	"ppc64le": regexp.MustCompile(`(?m)\s(?:lha|lhax|lwa|lwax) `),
}

// arm64SignedLoadW matches LDRSB or LDRSH of a W register (SignedLoad32),
// and arm64ZeroExtend32 the zero-extension of a 32-bit value.
var (
	arm64SignedLoadW  = regexp.MustCompile(`(?m)\sldu?rs[bh] W\d+, \[`)
	arm64ZeroExtend32 = regexp.MustCompile(`(?m)\subfm X\d+, X\d+, #0, #31$`)
)

// signedLoadBuild builds shape (signedLoadShapes) as f(p, x, y) over the
// aligned bytes at p; every shape returns a 64-bit value.
func signedLoadBuild(shape string) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	p, x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(b ir.Block, ins ir.Instruction) int { return pb.Append(b, ins) }
	load := func(b ir.Block, o ir.Opcode, bits uint8, at int) int {
		return add(b, ir.Instruction{Op: o, Bits: bits, A: at, Aligned: o != ir.OpLoad8})
	}
	extend := func(b ir.Block, bits uint8, v int, from uint64) int {
		return add(b, ir.Instruction{Op: ir.OpSignExtend, Bits: bits, A: v, Imm: from})
	}
	widen := func(b ir.Block, v int) int { return add(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v}) }
	offset := func(b ir.Block, d uint64) int {
		return add(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: p, B: add(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: d})})
	}
	switch shape {
	case "b64":
		pb.Return(e, extend(e, 64, load(e, ir.OpLoad8, 8, p), 8))
	case "h64":
		pb.Return(e, extend(e, 64, load(e, ir.OpLoad16, 16, p), 16))
	case "w64":
		pb.Return(e, extend(e, 64, load(e, ir.OpLoad32, 32, p), 32))
	case "b32":
		pb.Return(e, widen(e, extend(e, 32, load(e, ir.OpLoad8, 8, p), 8)))
	case "h32":
		pb.Return(e, widen(e, extend(e, 32, load(e, ir.OpLoad16, 16, p), 16)))
	case "b32i":
		at := add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: p, B: y})
		pb.Return(e, widen(e, extend(e, 32, load(e, ir.OpLoad8, 8, at), 8)))
	case "h32u":
		at := offset(e, 1)
		pb.Return(e, widen(e, extend(e, 32, add(e, ir.Instruction{Op: ir.OpLoad16, Bits: 16, A: at}), 16)))
	case "b16":
		pb.Return(e, widen(e, extend(e, 16, load(e, ir.OpLoad8, 8, p), 8)))
	case "merged":
		pb.Return(e, extend(e, 64, extend(e, 32, load(e, ir.OpLoad8, 8, p), 8), 32))
	case "disp":
		pb.Return(e, extend(e, 64, load(e, ir.OpLoad16, 16, offset(e, 6)), 16))
	case "index":
		at := add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: p, B: y})
		pb.Return(e, extend(e, 64, load(e, ir.OpLoad32, 32, at), 32))
	case "h64u":
		at := offset(e, 1)
		pb.Return(e, extend(e, 64, add(e, ir.Instruction{Op: ir.OpLoad16, Bits: 16, A: at}), 16))
	case "twice":
		v := load(e, ir.OpLoad8, 8, p)
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: extend(e, 64, v, 8), B: widen(e, v)}))
	case "narrower":
		pb.Return(e, extend(e, 64, load(e, ir.OpLoad16, 16, p), 8))
	case "big":
		v := add(e, ir.Instruction{Op: ir.OpLoad16, Bits: 16, A: p, ByteOrder: ir.ByteOrderBigEndian})
		pb.Return(e, extend(e, 64, v, 16))
	case "apart":
		v := load(e, ir.OpLoad8, 8, p)
		s := add(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: x, B: y})
		pb.Return(e, add(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: extend(e, 64, v, 8), B: s}))
	case "stored":
		v := load(e, ir.OpLoad8, 8, p)
		add(e, ir.Instruction{Op: ir.OpStore8, A: p, B: x})
		pb.Return(e, extend(e, 64, v, 8))
	case "cross":
		v := load(e, ir.OpLoad8, 8, p)
		next := pb.NewBlock()
		pb.Jump(e, next)
		pb.Return(next, extend(next, 64, v, 8))
	}
	return pb.Seal()
}

// signedLoadModel is signedLoadBuild's shape in Go, for memory m at p.
func signedLoadModel(shape string, m []byte, x, y uint64) uint64 {
	h := func(i int) uint16 { return uint16(m[i]) | uint16(m[i+1])<<8 }
	w := func(i int) uint32 { return uint32(h(i)) | uint32(h(i+2))<<16 }
	b8 := uint64(int64(int8(m[0])))
	switch shape {
	case "b64", "merged", "b32":
		if shape == "b32" {
			return uint64(uint32(b8))
		}
		return b8
	case "h64":
		return uint64(int64(int16(h(0))))
	case "w64":
		return uint64(int64(int32(w(0))))
	case "h32":
		return uint64(uint32(int32(int16(h(0)))))
	case "b32i":
		return uint64(uint32(int32(int8(m[y]))))
	case "h32u":
		return uint64(uint32(int32(int16(h(1)))))
	case "b16":
		return uint64(uint16(int16(int8(m[0]))))
	case "disp":
		return uint64(int64(int16(h(6))))
	case "index":
		return uint64(int64(int32(w(int(y)))))
	case "h64u":
		return uint64(int64(int16(h(1))))
	case "twice":
		return b8 ^ uint64(m[0])
	case "narrower":
		return uint64(int64(int8(m[0])))
	case "big":
		return uint64(int64(int16(uint16(m[0])<<8 | uint16(m[1]))))
	case "apart":
		return b8 ^ (x + y)
	case "cross", "stored":
		return b8
	}
	panic(shape)
}

// TestBaselineSignedLoadListing checks each target's listing for a
// sign-extending load exactly where the load folds into its extension.
func TestBaselineSignedLoadListing(t *testing.T) {
	for _, c := range signedLoadShapes {
		p, err := signedLoadBuild(c.shape)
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
			if arch == "ppc64le" && (c.shape == "b64" || c.shape == "b32" || c.shape == "b32i" || c.shape == "b16" || c.shape == "merged") {
				continue // lbz and extsb either way
			}
			if got, want := signedLoadText[arch].MatchString(listing), signedLoadFolds(arch, c.shape, c.control); got != want {
				t.Errorf("%s on %s: sign-extending load %v, want %v:\n%s", c.shape, arch, got, want, listing)
			}
			if arch == "arm64" && !c.control {
				// An extension to 32 bits loads the W register, whose upper
				// half is zero: no UBFX #0, #32 follows.
				w32 := c.shape == "b32" || c.shape == "h32" || c.shape == "b32i" || c.shape == "h32u"
				if got := arm64SignedLoadW.MatchString(listing); got != w32 {
					t.Errorf("%s on arm64: W-form sign-extending load %v, want %v:\n%s", c.shape, got, w32, listing)
				}
				if w32 && arm64ZeroExtend32.MatchString(listing) {
					t.Errorf("%s on arm64: UBFX #0, #32 after the load:\n%s", c.shape, listing)
				}
			}
		}
	}
}
