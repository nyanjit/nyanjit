package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// Leave the first C argument in its incoming register and reserve every
// other volatile candidate for Vars. On amd64 and arm64 the large compare
// must then borrow a preserved register. Call lowerPass directly because
// lower retries with any missing saves and hides a lost reservation.
func TestPredicateFirstPassPreservation(t *testing.T) {
	for _, tc := range []struct {
		arch string
		arg  physReg
	}{{"amd64", 7}, {"arm64", 0}} {
		t.Run(tc.arch, func(t *testing.T) {
			o := mustTarget(t, TargetSpec{Architecture: tc.arch}).options(Func{ABI: abi.C,
				Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			target := newMachineTarget(o)
			for _, imm := range []int64{1, 0x123456789abcdef} {
				e := NewEmitter()
				e.homePlan = &machine.HomePlan{
					AdditionalRegisters: preservedAllocatable(target)[:1],
					Reserved:            make(map[physReg]bool),
				}
				for _, r := range target.Registers().AppendTo(nil) {
					if r != tc.arg {
						e.homePlan.Reserved[r] = true
					}
				}
				// Return 0 or 1 on two parameterless edges. Only the
				// predicate temporary can require a frame.
				e.labels = []bool{true, true}
				e.entries = make([]blockEntry, 2)
				e.blockOf = []int{0, 1}
				e.labelBits = make([][]uint8, 2)
				e.steps = []emissionStep{
					{kind: stepBuilder, segment: &builderSegment{
						ops: []instruction{{Op: opParam, Bits: 64}}, arity: 1, exports: []int{0}}},
					{kind: stepBranch, label: 0, other: 1,
						predicate: &ir.PredicateExpr{Condition: ir.BranchEqual, Immediate: imm}},
				}
				for i := range 2 {
					result := &builderSegment{ops: []instruction{{Op: opConst, Bits: 64, Imm: uint64(i)}}}
					e.steps = append(e.steps, emissionStep{kind: stepLabel, label: ir.Label(i)},
						emissionStep{kind: stepBuilder, segment: result}, emissionStep{kind: stepExit})
				}
				artifact, report, err := e.lowerPass(o, emitText)
				if err != nil {
					t.Fatalf("compare %#x on first pass: %v", imm, err)
				}
				if (report.StackBytes != 0) != (imm != 1) {
					t.Fatalf("compare %#x used %d frame bytes:\n%s", imm, report.StackBytes, artifact.assembly)
				}
			}
		})
	}
}
