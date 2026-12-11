//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineSignedValueCompareListing checks that a 64-bit value Compare
// of two sign extensions of 32-bit values (nyancc's `*p < x` on an int
// parameter and a signed char load) compares the 32-bit words on arm64 and
// amd64, extends no parameter on entry and sign-extends no 32-bit result,
// with the parameter routed through a Var as a C front end does. Where a
// target keeps an extension (riscv64 and loong64 signed compares, a result
// that C callers rely on) the listing keeps it.
func TestBaselineSignedValueCompareListing(t *testing.T) {
	for _, c := range []struct {
		arch    string
		absent  []string
		present string
	}{
		{"arm64", []string{"sbfm X", "ubfm", "cmp X"}, "cmp W0, W1"},
		{"amd64", []string{"movsxd", "cmp RDI", "cmp RAX"}, "cmp EAX, ESI"},
	} {
		for _, vars := range []bool{false, true} {
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				pb := ir.NewProgramBuilder()
				e := pb.Entry()
				p0 := pb.Param(e, abi.Word{Bits: 64})
				x := pb.Param(e, signedWord(32))
				pb.Results(signedWord(32))
				if vars {
					v := pb.Var(e, ir.Scalar(32), x)
					x = pb.Append(e, ir.Instruction{Op: ir.OpGet, Bits: 32, Type: ir.Scalar(32), Variable: v})
				}
				l := pb.Append(e, ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: p0})
				sl := pb.Append(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: l, Imm: 8})
				a := pb.Append(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: sl, Imm: 32})
				b := pb.Append(e, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: x, Imm: 32})
				cmp := pb.Append(e, ir.Instruction{Op: ir.OpCompare, Bits: 64, A: a, B: b, Imm: uint64(ir.BranchLess)})
				pb.Return(e, pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: cmp}))
				p, err := pb.Seal()
				if err != nil {
					t.Fatal(err)
				}
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, p, signedResultFunc(tier))
				if err != nil {
					t.Fatal(err)
				}
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				for _, bad := range c.absent {
					if regexp.MustCompile(regexp.QuoteMeta(bad)).MatchString(listing) {
						t.Errorf("%s vars=%v tier %v: listing has %q:\n%s", c.arch, vars, tier, bad, listing)
					}
				}
				if !strings.Contains(listing, c.present) {
					t.Errorf("%s vars=%v tier %v: listing lacks %q:\n%s", c.arch, vars, tier, c.present, listing)
				}
			}
		}
	}
}
