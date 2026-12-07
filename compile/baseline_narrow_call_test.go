package compile_test

import (
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestBaselineNarrowCallResultUses checks on arm64 and amd64, at both tiers,
// that the baseline engine zero-extends a 32-bit C call result only when a
// use reads more than its low 32 bits: not before a 32-bit register-form
// operation or a 32-bit store, but before a widening cast or an operation
// with a constant operand. TestNarrowCallResult runs the shapes against
// callees that leave the upper bits set.
func TestBaselineNarrowCallResultUses(t *testing.T) {
	extension := [2]*regexp.Regexp{
		regexp.MustCompile(`blr X\d+\n\s*\w+\s+ubfm X0, X0, #0, #31`),
		regexp.MustCompile(`call R\w+\n\s*\w+\s+mov EAX, EAX`),
	}
	for _, c := range []struct {
		name   string
		extend bool
		use    func(r rawIR, b ir.Block, call, x, address int) int
	}{
		{"add", false, func(r rawIR, b ir.Block, call, x, _ int) int { return r.op(b, ir.OpAdd, 32, call, x) }},
		{"and", false, func(r rawIR, b ir.Block, call, x, _ int) int { return r.op(b, ir.OpAnd, 32, x, call) }},
		{"or", false, func(r rawIR, b ir.Block, call, x, _ int) int { return r.op(b, ir.OpOr, 32, call, call) }},
		{"store", false, func(r rawIR, b ir.Block, call, x, address int) int {
			r.pb.Append(b, ir.Instruction{Op: ir.OpStore32, Bits: 32, A: address, B: call})
			return x
		}},
		{"wide", true, func(r rawIR, b ir.Block, call, _, _ int) int {
			return r.pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call})
		}},
		{"constant", true, func(r rawIR, b ir.Block, call, _, _ int) int {
			return r.op(b, ir.OpAdd, 32, call, r.constant(b, 32, 7))
		}},
	} {
		r := newRawIR()
		pb := r.pb
		entry := pb.Entry()
		fn := pb.Param(entry, abi.Word{Bits: 64})
		x := pb.Param(entry, abi.Word{Bits: 32})
		address := pb.Param(entry, abi.Word{Bits: 64})
		call := pb.Append(entry, ir.Instruction{Op: ir.OpCallC, Bits: 32, Args: []int{fn, x}})
		v := c.use(r, entry, call, x, address)
		if c.name != "wide" {
			v = pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v})
		}
		pb.Return(entry, v)
		p := r.seal()
		for k, arch := range []string{"arm64", "amd64"} {
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
				if err != nil {
					t.Fatalf("%s %s %v: %v", c.name, arch, tier, err)
				}
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if got := extension[k].MatchString(l); got != c.extend {
					t.Errorf("%s %s %v: extension %v, want %v:\n%s", c.name, arch, tier, got, c.extend, l)
				}
			}
		}
	}
}
