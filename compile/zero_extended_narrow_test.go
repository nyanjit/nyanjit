package compile_test

import (
	"regexp"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// zeroExtendedCallee builds f(a, b) for 32-bit a and b: the widened sum
// when wide, else a*b + 7 at 32 bits.
func zeroExtendedCallee(wide bool) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	a, b := pb.Param(e, abi.Word{Bits: 32}), pb.Param(e, abi.Word{Bits: 32})
	add := func(ins ir.Instruction) int { return pb.Append(e, ins) }
	if wide {
		widen := func(v int) int { return add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v}) }
		pb.Return(e, add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: widen(a), B: widen(b)}))
	} else {
		m := add(ir.Instruction{Op: ir.OpMul, Bits: 32, A: a, B: b})
		pb.Return(e, add(ir.Instruction{Op: ir.OpAdd, Bits: 32, A: m, B: add(ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 7})}))
	}
	return pb.Seal()
}

// zeroExtendedCaller builds f(x, y) that calls the functions at the two
// addresses with the low words of x and y, through an effect for arch that
// sets ZeroExtendedNarrow when promised, and returns the 64-bit result plus
// the widened 32-bit one.
func zeroExtendedCaller(arch string, wide, narrow uint64, promised bool) (*ir.SealedProgram, error) {
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: wordsSignature(2, 32)})
	if err != nil {
		return nil, err
	}
	// The calls differ in result width: the effect lists no Signature.
	effect.Signature = abi.Signature{}
	effect.ZeroExtendedNarrow = promised
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x, y := pb.Param(e, abi.Word{Bits: 64}), pb.Param(e, abi.Word{Bits: 64})
	add := func(ins ir.Instruction) int { return pb.Append(e, ins) }
	a := add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x})
	b := add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: y})
	call := func(target uint64, bits uint8) int {
		t := add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: target})
		ef := effect
		return add(ir.Instruction{Op: ir.OpCallC, Bits: bits, Args: []int{t, a, b}, Effect: &ef})
	}
	sum := call(wide, 64)
	product := add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call(narrow, 32)})
	pb.Return(e, add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: product}))
	return pb.Seal()
}

// TestZeroExtendedNarrowListing checks where the promise removes code: a
// callee compiled with Func.ZeroExtendedNarrow does not extend its 32-bit
// parameters on entry, except on riscv64 and loong64, whose tail calls
// pass them sign-extended (386 never extends 32-bit ones), and on riscv64
// and loong64 returns its 32-bit result without the psABI's sign extension;
// a caller whose
// CallEffect promises reads the 32-bit result without extending it, and on
// riscv64 and loong64 passes 32-bit arguments without sign-extending them.
func TestZeroExtendedNarrowListing(t *testing.T) {
	// A 32-bit sign extension: riscv64's ADDIW and loong64's SLLI.W by 0.
	signExtends := regexp.MustCompile(`(?m)\s(?:addiw|slli\.w) \w+, \w+, 0$`)
	var listing string
	lines := func(arch string, tier compile.Tier, p *ir.SealedProgram, f compile.Func) int {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatalf("%s tier %v: %v", arch, tier, err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		listing = l
		n := 0
		for _, c := range l {
			if c == '\n' {
				n++
			}
		}
		return n
	}
	callee, err := zeroExtendedCallee(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		plain := lines(arch, compile.TierBaseline, callee, compile.Func{ABI: abi.C})
		promised := lines(arch, compile.TierBaseline, callee, compile.Func{ABI: abi.C, ZeroExtendedNarrow: true})
		// 386 never extends a 32-bit parameter: it fills the register.
		// riscv64 and loong64 keep extending the parameters, and only the
		// plain callee sign-extends its 32-bit result (their psABIs').
		keeps := arch == "riscv64" || arch == "loong64"
		// On arm64 and amd64 a parameter whose only readers are 32-bit
		// Mul and Add reads its low word (lowBitsOnly): there is nothing
		// to extend, promised or not.
		lowOnly := arch == "arm64" || arch == "amd64"
		if arch == "386" && promised != plain || keeps && promised != plain-1 || lowOnly && promised != plain || !keeps && !lowOnly && arch != "386" && promised >= plain {
			t.Errorf("%s callee: %d lines promised, %d plain", arch, promised, plain)
		}
		if arch == "386" {
			continue // a 64-bit result is a pair: the effect differs
		}
		f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			var n, extends [2]int
			for k, promised := range []bool{false, true} {
				p, err := zeroExtendedCaller(arch, 0x1000, 0x2000, promised)
				if err != nil {
					t.Fatal(err)
				}
				n[k] = lines(arch, tier, p, f)
				extends[k] = len(signExtends.FindAllString(listing, -1))
			}
			if keeps && extends[1] >= extends[0] {
				t.Errorf("%s tier %v caller: %d 32-bit sign extensions promised, %d plain:\n%s", arch, tier, extends[1], extends[0], listing)
			}
			// Every target reads the promised result as it is, and riscv64
			// and loong64 pass the arguments as they are, at both tiers
			// (the optimized tier lowers these with the baseline engine
			// too).
			if n[1] >= n[0] {
				t.Errorf("%s tier %v caller: %d lines promised, %d plain", arch, tier, n[1], n[0])
			}
		}
	}
}
