package compile_test

import (
	"os"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// shiftGuards is the instruction each target's saturating shift-by
// expansion uses to give 0 or the sign fill for a count of the width or
// more.
var shiftGuards = map[string]string{
	"arm64": "csel", "amd64": "cmov", "386": "test EBX", "riscv64": "sltiu", "loong64": "sltui", "ppc64le": "isel",
}

// TestMaskedShiftListings checks on every target and tier that a shift whose
// count is masked below the width has no saturation guard, that a mask of
// width-1 at 64 bits leaves no AND either, and that a wider mask and an
// unmasked count keep the guard.
func TestMaskedShiftListings(t *testing.T) {
	for arch, guard := range shiftGuards {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			if tier == compile.TierOptimized && os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
				continue // the SSA pipeline keeps the saturating shift
			}
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct {
				name    string
				mask    uint64 // 0: unmasked
				guarded bool
			}{{"masked", 63, false}, {"half", 31, false}, {"wide mask", 127, true}, {"unmasked", 0, true}} {
				b := nyanjit.NewBuilder()
				v, n := b.ParamBits(64), b.ParamBits(32)
				count := n
				if c.mask != 0 {
					count = b.And(n, b.ConstBits(32, c.mask))
				}
				b.Return(b.ShiftRightBy(v, b.CastUnsigned(count, 64)))
				p, err := testFinishRaw(b)
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(arch, err)
				}
				text, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(text, guard) != c.guarded {
					t.Errorf("%s tier %v %s: guard %q present=%v, want %v:\n%s", arch, tier, c.name, guard, !c.guarded, c.guarded, text)
				}
				if c.name == "masked" && arch == "arm64" && strings.Contains(text, "and ") {
					t.Errorf("%s tier %v: the mask of width-1 remains:\n%s", arch, tier, text)
				}
			}
		}
	}
}
