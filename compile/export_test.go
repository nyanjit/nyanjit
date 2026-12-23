package compile

import (
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// Test-only exports for package compile_test. Tests that use fixtures built
// with the root package (or packages that import it, such as
// instrument/workload) cannot live in package compile: the root package
// imports compile. These names compile only into this package's tests.

var (
	HostBackend       = hostBackend
	PinCompileScratch = pinCompileScratch
	AssertUnitOffsets = assertUnitOffsets
	MathTableAddress  = mathTableAddress

	CheckGiantTinyScratchAlternation              = checkGiantTinyScratchAlternation
	CheckSealedLoweringBorrowsFactsWithoutCloning = checkSealedLoweringBorrowsFactsWithoutCloning
	CheckSealedConcurrentLoweringsKeepFacts       = checkSealedConcurrentLoweringsKeepFacts
	CheckUnitReportListingAreLazyAndDetached      = checkUnitReportListingAreLazyAndDetached
	CheckUnitConcurrentOutputs                    = checkUnitConcurrentOutputs
)

const MaxSpillSlots = maxSpillSlots

type CompileScratch = compileScratch

// Retained returns the bytes the scratch kept after its last release.
func (s *CompileScratch) Retained() int { return s.retained }

// KeepFlagWrites resolves spec into a target that lowers without dead-flag
// elision, so instructions keep their flag-writing forms; dead-flag elision
// is the SSA pipeline's, so TierOptimized lowers through it. It is not
// cached.
func KeepFlagWrites(spec TargetSpec) (Target, error) {
	t, err := resolveTarget(spec)
	if err != nil {
		return nil, err
	}
	t.keepFlagWrites, t.ssa = true, true
	return t, nil
}

// WithSSAPipeline lowers TierOptimized programs through the SSA pipeline for
// the rest of t, for tests of that pipeline's mechanisms and of its
// peepholes the baseline engine does not have yet. Tests that use it must
// not run in parallel.
func WithSSAPipeline(t interface{ Cleanup(func()) }) {
	old := optimizedSSA
	optimizedSSA = true
	t.Cleanup(func() { optimizedSSA = old })
}

// EncodedBytes returns u's unlinked machine code.
func EncodedBytes(u *Unit) ([]byte, error) {
	e, err := u.encoded()
	return e.Bytes, err
}

// SelectProgram selects ops for target without a workspace, for tests that
// inspect selection decisions.
func SelectProgram(ops []ir.Instruction, leaves []ir.ScopeExit, arity, result int, exports []int, maxArgs int, target selectionTarget) (machine.SelectedProgram, error) {
	return selectProgramBuffers(ops, leaves, arity, result, exports, maxArgs, target, nil)
}

// WithModuloShifts lowers every shift by a count modulo its width for the
// rest of t, a semantics IR does not have, to test the targets' modulo
// shifts at any count. Tests that use it must not run in parallel.
func WithModuloShifts(t interface{ Cleanup(func()) }) {
	moduloShifts = true
	t.Cleanup(func() { moduloShifts = false })
}

// WithoutVarPromotion lowers Vars through their homes for the rest of t, for
// tests of home storage and its limits. Tests that use it must not run in
// parallel.
func WithoutVarPromotion(t interface{ Cleanup(func()) }) {
	old := variablePromotion
	variablePromotion = false
	t.Cleanup(func() { variablePromotion = old })
}

// WithoutLoopConstantHomes lowers without constant homes for the rest of t,
// the reference that tests of constant homes compare against. Tests that use
// it must not run in parallel.
func WithoutLoopConstantHomes(t interface{ Cleanup(func()) }) {
	old := loopHomesOn
	loopHomesOn = false
	t.Cleanup(func() { loopHomesOn = old })
}

// WithoutDirectFPReports reports FP clobbers through FloatWrites alone for
// the rest of t, the reference for the arm64 shortcut. Tests that use it
// must not run in parallel.
func WithoutDirectFPReports(t interface{ Cleanup(func()) }) {
	old := directFPReports
	directFPReports = false
	t.Cleanup(func() { directFPReports = old })
}

// SplitPrologues reports whether Go-managed functions get split prologues
// in this build (split_gate_on.go).
const SplitPrologues = splitPrologues
