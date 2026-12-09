package compile

import (
	"runtime"

	"github.com/nyanjit/nyanjit/backend/goregister"
)

// AsyncSafeRanges returns the async-safe PC ranges that u's Template would
// register, for any target architecture, and the unit's code: nil ranges for
// a unit without async-safe blocks. On the host it runs goUnwind's checks;
// elsewhere, whose frames GoFrame cannot describe, the layout check only.
// For a unit of the SSA pipeline it runs both checks on every target, with
// that target's GoFrame, and the code is nil when it cannot be encoded on
// this host (Go-managed C calls).
func AsyncSafeRanges(u *Unit) ([]goregister.PCRange, []byte, error) {
	b := u.baseline
	if b == nil {
		return ssaAsyncSafeRanges(u)
	}
	if b.boundary != boundaryManaged || !b.facts.asyncSafe {
		return nil, b.code, nil
	}
	if b.architecture == runtime.GOARCH {
		info, err := b.goUnwind()
		return info.AsyncSafe, b.code, err
	}
	ranges := b.asyncSafeRanges()
	return ranges, b.code, b.checkAsyncSafeLayout(len(b.code), ranges)
}

// AsyncPreemptionRelease is asyncPreemptionRelease, the Go-version gate.
var AsyncPreemptionRelease = asyncPreemptionRelease

// AsyncPreemption reports this process's gate.
func AsyncPreemption() bool { return asyncPreemption }

// ssaAsyncSafeRanges is AsyncSafeRanges for a unit of the SSA pipeline.
func ssaAsyncSafeRanges(u *Unit) ([]goregister.PCRange, []byte, error) {
	u.finishLiterals()
	assembler := newMachineAssembler(u.options, emitNative)
	if assembler == nil {
		return nil, nil, ErrUnsupported
	}
	artifact, err := assembleProgram(u.physical, assembler)
	if err != nil {
		if u.async != nil && !u.hostGateways {
			return nil, nil, err
		}
		return nil, nil, nil
	}
	if u.async == nil || !u.options.ManagedCalls {
		return nil, artifact.code, nil
	}
	info, err := goUnwindFor(targetArchitecture(u.options), u.physical, resolveSplit(&u.physical))
	if err != nil {
		return nil, artifact.code, err
	}
	info, err = u.async.apply(info, &u.physical, artifact.code)
	return info.AsyncSafe, artifact.code, err
}

// UnitPipeline reports which pipeline lowered u: "baseline" (the engine)
// or "ssa".
func UnitPipeline(u *Unit) string {
	if u.baseline != nil {
		return "baseline"
	}
	return "ssa"
}

// ForceSSA lowers every TierOptimized program through the SSA pipeline, as
// NYANJIT_INTERNAL_OPTIMIZED=ssa does, until the returned function runs.
func ForceSSA() func() {
	old := optimizedSSA
	optimizedSSA = true
	return func() { optimizedSSA = old }
}

// TemplateAsyncSafe returns the async-safe ranges u's Template hands to
// goregister: the frame Bind registers (FuncFlagAsm stays set without
// ranges). Host units only.
func TemplateAsyncSafe(u *Unit) ([]goregister.PCRange, error) {
	if _, err := u.Template(); err != nil {
		return nil, err
	}
	if u.baseline != nil {
		info, err := u.baseline.goUnwind()
		return info.AsyncSafe, err
	}
	return u.emission.goUnwind.AsyncSafe, nil
}

// MarkAllBlocksAsyncSafe marks every block of an SSA unit with async-safe
// blocks async-safe, as if each lay inside a marked scope.
func MarkAllBlocksAsyncSafe(u *Unit) {
	if u.optimizedUnit == nil || u.async == nil {
		panic("not an SSA unit with async-safe blocks")
	}
	for i := range u.async.marks {
		u.async.marks[i].safe = true
	}
}

// PPC64AsyncWord is ppc64AsyncWord: the VMX registers (bits 0-31) and CTR
// (bit 32) a ppc64le instruction reads and writes.
var PPC64AsyncWord = ppc64AsyncWord
