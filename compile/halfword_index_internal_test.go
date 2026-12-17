package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

// Check the shared engine directly: an optimized-tier SSA retry can hide
// a rejected register offset when inspecting the final listing alone.
func TestARM64HalfwordIndexScale4(t *testing.T) {
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
	p := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpAddScaled, A: 0, B: 1, Bits: 64, Imm: 4},
		{Op: ir.OpLoad16, A: 2, Bits: 16},
	}, Result: 3}
	u, _, err := lowerBaseline(target, p, Func{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Listing(); err != nil {
		t.Fatal(err)
	}
}
