package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// compareConstantCase compares a parameter of bits with the constant k:
// the program returns 1 when cond holds and 2 otherwise.
type compareConstantCase struct {
	bits uint8
	k    uint64
	cond ir.BranchCondition
}

func (c compareConstantCase) String() string {
	return fmt.Sprintf("%d/%#x/%d", c.bits, c.k, c.cond)
}

func (c compareConstantCase) program() *ir.SealedProgram {
	r := newRawIR()
	pb := r.pb
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: c.bits})
	k := r.constant(entry, c.bits, c.k)
	yes, no := pb.NewBlock(), pb.NewBlock()
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c.cond, Value: x, WithValue: true, Other: k}, yes, nil, no, nil)
	pb.Return(yes, r.constant(yes, 64, 1))
	pb.Return(no, r.constant(no, 64, 2))
	return r.seal()
}

// compareConstantCases are constants on both sides of what an immediate
// compare takes: -4095 to -1 at 64 bits, which arm64 compares with CMN, and
// their 32-bit bit patterns, which are large positive values.
func compareConstantCases() []compareConstantCase {
	var cases []compareConstantCase
	for _, cond := range []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual, ir.BranchLess, ir.BranchGreaterEqual, ir.BranchBelow, ir.BranchAbove} {
		for _, k := range []int64{-1, -1314, -4095, -4096, -4097, 4095} {
			cases = append(cases, compareConstantCase{64, uint64(k), cond}, compareConstantCase{32, uint64(k) & 0xffffffff, cond})
		}
	}
	return cases
}

// TestBaselineCompareNegativeConstant checks that a 64-bit compare with a
// constant of -4095 to -1 takes an immediate on arm64 (CMN) and amd64, at
// both tiers, and that the baseline engine lowers the 32-bit constants with
// the same low bits, which take no immediate (TierOptimized would hide a
// refusal by falling back to the SSA pipeline).
func TestBaselineCompareNegativeConstant(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			testCompareNegativeConstant(t, arch, tier)
		}
	}
}

func testCompareNegativeConstant(t *testing.T, arch string, tier compile.Tier) {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	{
		for _, c := range compareConstantCases() {
			u, err := compile.Lower(target, c.program(), compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s %v %v: %v", arch, tier, c, err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if c.bits != 64 || int64(c.k) >= 0 || int64(c.k) < -4095 {
				continue
			}
			want := fmt.Sprintf(`cmn X\d+, #%d\b`, -int64(c.k))
			if arch == "amd64" {
				want = fmt.Sprintf(`cmp R\w+, %d\b`, int64(c.k))
			}
			if !regexp.MustCompile(want).MatchString(l) {
				t.Errorf("%s %v %v: no %q:\n%s", arch, tier, c, want, l)
			}
		}
	}
}
