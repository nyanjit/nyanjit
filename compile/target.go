package compile

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// TargetSpec says what code a Target generates.
type TargetSpec struct {
	// Architecture selects the target: amd64, arm64, 386, riscv64, loong64
	// or ppc64le, with Linux's C calling convention and system calls. arm64
	// code also meets Apple's arm64 C rules, except for variadic calls,
	// which NyanJIT does not make on arm64. Empty selects the host on Linux
	// and, experimentally, on darwin/arm64 (see README). Callable templates
	// require the host architecture; other targets give reports and
	// listings.
	Architecture string
	// CPU selects an ISA level and extensions. Zero selects the detected host
	// CPU when Architecture is empty (on a ppc64le host, its baseline), and
	// the target's baseline whenever Architecture is set, even to the host's
	// own architecture: name the CPU there, for example cpuprofile.Host(),
	// to use the host's extensions.
	CPU abi.CPUProfile
	// Vectors selects how portable SIMD operations are lowered.
	Vectors VectorPolicy
	// Tier selects how much work lowering does. The zero value is
	// TierOptimized.
	Tier Tier
	// LoopAlignment pads the code before each loop header with nops, so the
	// header starts at a multiple of LoopAlignment bytes from the body
	// start. A header is a label that a later branch in layout order targets
	// and that dominates that branch: a natural loop's. Code placed after
	// the body that jumps back into a loop does not make its target a
	// header, so no padding lands inside the loop. Zero, the
	// default, aligns loop headers to 16 bytes; 1 adds no padding. Valid
	// values are 0, 1, 16, 32 and 64. Bind, BindIn and BindAll place bodies at
	// least 64-byte aligned; Harden places entries only 16-byte aligned.
	// Callers that place Bytes or LinkAt output must start each body at a
	// multiple of the alignment in effect.
	LoopAlignment int
	// RegionBits, on "ebpf", confines every memory access to one region of
	// 1<<RegionBits bytes (3 to 31): each function takes the region's base
	// in r1 as a hidden first argument, passes it on to the functions it
	// calls, and accesses base + (address & (1<<RegionBits - 1)). A
	// symbol's value is then an offset into the region. Zero emits
	// addresses as given. Other architectures reject a nonzero value.
	RegionBits uint8
}

// Tier selects how much work lowering does.
type Tier uint8

const (
	// TierOptimized is the zero value. Lower lowers with the baseline
	// engine, as TierBaseline does, and passes programs with vector
	// operations, which it lowers natively, and programs the engine refuses
	// (a backend limit, an operation it does not implement) to the SSA
	// pipeline: SSA IR, selection, Var promotion and whole-function register
	// allocation. A goroutine-stack entry whose engine frame exceeds what
	// Bind accepts takes the SSA pipeline's unit when that frame fits. A
	// Stream at this tier records for the SSA pipeline.
	TierOptimized Tier = 0
	// TierBaseline compiles without building SSA, with the baseline engine
	// alone. It records each function in a compact form, computes liveness
	// once and allocates and encodes in one forward pass; it scalarizes
	// vector operations, and its limits are the engine's. A Stream at this
	// tier lowers each block as it arrives. NewTarget returns an error
	// wrapping ErrUnsupported for an architecture without a baseline tier.
	TierBaseline Tier = 1
)

type vectorMode uint8

const (
	vectorsAuto vectorMode = iota
	vectorsOff
	vectorsRequire
)

// VectorPolicy selects how portable SIMD operations are lowered. Its zero
// value is VectorsAuto.
type VectorPolicy struct {
	mode       vectorMode
	extensions string // comma-separated, in request order
}

// VectorsAuto uses the SIMD extensions the target CPU supports.
func VectorsAuto() VectorPolicy { return VectorPolicy{} }

// VectorsOff lowers every vector operation to scalar lanes.
func VectorsOff() VectorPolicy { return VectorPolicy{mode: vectorsOff} }

// VectorsRequire uses exactly the named extensions and makes them part of the
// CPU contract: amd64/386 "sse2" and "pclmulqdq" (which implies "sse2"), arm64
// "neon" and "pmull" (which implies "neon"), loong64 "lsx" and "lasx"
// (which implies "lsx"; lowering still uses 128-bit LSX), and ppc64le "vsx"
// (lowered natively by the baseline engine only). NewTarget rejects an
// extension the target cannot use or that an explicit CPU profile lacks. With
// no extensions it equals VectorsOff.
func VectorsRequire(extensions ...string) VectorPolicy {
	if len(extensions) == 0 {
		return VectorsOff()
	}
	return VectorPolicy{mode: vectorsRequire, extensions: strings.Join(extensions, ",")}
}

// features is the internal feature list: nil detects, empty forces scalar.
func (p VectorPolicy) features() []string {
	switch p.mode {
	case vectorsOff:
		return []string{}
	case vectorsRequire:
		return strings.Split(p.extensions, ",")
	}
	return nil
}

// String describes the policy, e.g. "auto", "off" or "require(neon)".
func (p VectorPolicy) String() string {
	switch p.mode {
	case vectorsOff:
		return "off"
	case vectorsRequire:
		return "require(" + p.extensions + ")"
	}
	return "auto"
}

// Target is a resolved code generation target. It holds what every lowering
// for the target shares: the resolved CPU profile and vector policy, and a
// pool of reusable compilation buffers.
//
// A Target is safe for concurrent use; share one per target. Its state only
// saves work: the same program and Func give identical output from a fresh
// Target, a warm one, or one under concurrent load. Only this package
// implements Target.
type Target interface {
	// Spec returns the specification the target was created from, with its
	// CPU names lower-cased and its extensions sorted and deduplicated.
	Spec() TargetSpec
	// Architecture returns the resolved architecture name.
	Architecture() string
	// Vectors describes the selected SIMD baseline and estimates how each
	// vector operation is lowered.
	Vectors() VectorInfo
	resolved() *resolvedTarget
}

type resolvedTarget struct {
	// The engine cache must not keep uncached targets alive.
	engines      sync.Pool
	spec         TargetSpec
	architecture string
	features     []string
	cpu          abi.ResolvedCPU
	cpuResolved  bool // cpu is valid; set once NewTarget resolved it
	// native is set when this host can run the target's code; other targets
	// lower with listing layout and their templates report why not.
	native      bool
	scratch     *sync.Pool
	vectorsOnce sync.Once
	vectors     VectorInfo
	// keepFlagWrites skips dead-flag elision. Only tests set it, to compare
	// against the flag-writing forms.
	keepFlagWrites bool
	// ssa lowers TierOptimized programs through the SSA pipeline only, as
	// optimizedSSA does for every target. Only tests set it (KeepFlagWrites).
	ssa bool
}

var (
	targetCache   sync.Map // targetKey(spec) -> *resolvedTarget
	targetEntries atomic.Int32
)

// maxCachedTargets bounds targetCache. Past it NewTarget resolves each new
// spec afresh, so specs spelled in ever more ways cannot grow the cache.
const maxCachedTargets = 256

// NewTarget resolves spec. Equal specs, up to the case, order and repetition
// of CPU names, return the same shared Target, so repeated calls cost a
// lookup; once a few hundred distinct specs are cached, further ones get a
// Target of their own. Errors match ErrUnsupported for an unknown
// architecture, ErrBackendLimit for an unusable vector extension,
// ErrCPUUnsupported for an extension beyond an explicit CPU profile, and
// ErrInvalidFunction with abi.ErrInvalidSpec for an invalid CPU profile or
// an unknown Tier, and ErrUnsupported for TierBaseline on an architecture
// without a baseline tier. Whether the host can run the code is checked when a
// template is encoded.
func NewTarget(spec TargetSpec) (Target, error) {
	for i := range recentTargets {
		if t := recentTargets[i].Load(); t != nil && t.spec.equal(spec) {
			return t, nil
		}
	}
	spec.CPU = normalizeCPUProfile(spec.CPU)
	key := targetKey(spec)
	if cached, ok := targetCache.Load(key); ok {
		t := cached.(*resolvedTarget)
		rememberTarget(t)
		return t, nil
	}
	t, err := resolveTarget(spec)
	if err != nil {
		return nil, err
	}
	if targetEntries.Load() >= maxCachedTargets {
		return t, nil
	}
	actual, loaded := targetCache.LoadOrStore(key, t)
	if !loaded {
		targetEntries.Add(1)
	}
	rememberTarget(actual.(*resolvedTarget))
	return actual.(*resolvedTarget), nil
}

// normalizeCPUProfile lower-cases p's names and sorts and deduplicates its
// extensions, as CPU profile resolution reads them. An already normalized
// profile is returned as it is.
func normalizeCPUProfile(p abi.CPUProfile) abi.CPUProfile {
	p.Level = strings.ToLower(p.Level)
	if len(p.Extensions) == 0 {
		p.Extensions = nil
		return p
	}
	if cpuNamesNormalized(p.Extensions) {
		return p
	}
	extensions := make([]string, len(p.Extensions))
	for i, name := range p.Extensions {
		extensions[i] = strings.ToLower(name)
	}
	slices.Sort(extensions)
	p.Extensions = slices.Compact(extensions)
	return p
}

// cpuNamesNormalized reports whether names are lower-case and strictly
// ascending.
func cpuNamesNormalized(names []string) bool {
	for i, name := range names {
		if name != strings.ToLower(name) || i > 0 && names[i-1] >= name {
			return false
		}
	}
	return true
}

// resolveTarget resolves spec without consulting or filling the cache.
func resolveTarget(spec TargetSpec) (*resolvedTarget, error) {
	if spec.LoopAlignment != 0 && spec.LoopAlignment != 1 && spec.LoopAlignment != 16 && spec.LoopAlignment != 32 && spec.LoopAlignment != 64 {
		return nil, fmt.Errorf("invalid loop alignment %d: %w: %w", spec.LoopAlignment, abi.ErrInvalidSpec, ErrInvalidFunction)
	}
	if spec.Tier != TierOptimized && spec.Tier != TierBaseline {
		return nil, fmt.Errorf("unknown tier %d: %w: %w", spec.Tier, abi.ErrInvalidSpec, ErrInvalidFunction)
	}
	spec.CPU = spec.CPU.Clone()
	spec.LoopAlignment = effectiveLoopAlignment(spec.LoopAlignment)
	t := &resolvedTarget{spec: spec, features: spec.Vectors.features()}
	options := compileOptions{Architecture: spec.Architecture, CPU: spec.CPU, Features: t.features}
	t.architecture = targetArchitecture(options)
	// WebAssembly's one emitter serves both tiers (wasm_lower.go).
	if spec.Tier == TierBaseline && baselineArchFor(t.architecture) == nil && t.architecture != "wasm" {
		return nil, unsupportedf("no baseline tier for %s", t.architecture)
	}
	if spec.RegionBits != 0 && (t.architecture != "ebpf" || spec.RegionBits < 3 || spec.RegionBits > 31) {
		return nil, fmt.Errorf("RegionBits %d on %s, which takes 3 to 31 on ebpf only: %w: %w", spec.RegionBits, t.architecture, abi.ErrInvalidSpec, ErrInvalidFunction)
	}
	if err := validateVectorFeatures(options); err != nil {
		return nil, err
	}
	cpu, err := emissionCPU(options, emitText)
	if err != nil {
		return nil, err
	}
	t.cpu, t.cpuResolved = cpu, true
	t.native = validateEmissionTarget(options, emitLayoutNative) == nil
	t.scratch = newScratchPool()
	return t, nil
}

// recentTargets answers repeated NewTarget calls for the same few specs
// without building a cache key.
var (
	recentTargets [8]atomic.Pointer[resolvedTarget]
	recentNext    atomic.Uint32
)

func rememberTarget(t *resolvedTarget) {
	recentTargets[recentNext.Add(1)%uint32(len(recentTargets))].Store(t)
}

// effectiveLoopAlignment maps the default 0 to 16, so that a Target's
// identity, key and Spec carry the alignment in effect: 0 and 16 name the
// same Target.
func effectiveLoopAlignment(n int) int {
	if n == 0 {
		return 16
	}
	return n
}

// loopPadding is the lowering option for an effective alignment: 0 for none.
func loopPadding(n int) uint8 {
	if n == 1 {
		return 0
	}
	return uint8(n)
}

func (s TargetSpec) equal(o TargetSpec) bool {
	return s.Architecture == o.Architecture && s.Vectors == o.Vectors && s.Tier == o.Tier && effectiveLoopAlignment(s.LoopAlignment) == effectiveLoopAlignment(o.LoopAlignment) && s.RegionBits == o.RegionBits &&
		s.CPU.Level == o.CPU.Level && slices.Equal(s.CPU.Extensions, o.CPU.Extensions)
}

func targetKey(spec TargetSpec) string {
	extensions := slices.Clone(spec.CPU.Extensions)
	return fmt.Sprintf("%s|%s|%q|%d|%s|%d|%d|%d", spec.Architecture, spec.CPU.Level, extensions, spec.Vectors.mode, spec.Vectors.extensions, spec.Tier, effectiveLoopAlignment(spec.LoopAlignment), spec.RegionBits)
}

func (t *resolvedTarget) Spec() TargetSpec {
	spec := t.spec
	spec.CPU = spec.CPU.Clone()
	return spec
}

func (t *resolvedTarget) Architecture() string      { return t.architecture }
func (t *resolvedTarget) resolved() *resolvedTarget { return t }

func (t *resolvedTarget) Vectors() VectorInfo {
	t.vectorsOnce.Do(func() { t.vectors = vectorInfo(t.options(Func{})) })
	info := t.vectors
	info.Features = slices.Clone(info.Features)
	return info
}

// vectorLSX reports whether the target's vector lowering uses LSX, which
// gates loong64's LSX population count.
func (t *resolvedTarget) vectorLSX() bool {
	t.vectorsOnce.Do(func() { t.vectors = vectorInfo(t.options(Func{})) })
	return t.vectors.PreferredBits != 0 && slices.Contains(t.vectors.Features, "lsx")
}

// resolvedFor reports whether options still carry this target's own
// architecture, CPU profile and vector features, so t.cpu is their
// resolution. Lowering replaces CPU with a report's copy, which resolves anew.
func (t *resolvedTarget) resolvedFor(options compileOptions) bool {
	return t.cpuResolved && options.Architecture == t.spec.Architecture && options.CPU.Level == t.spec.CPU.Level &&
		sameSlice(options.CPU.Extensions, t.spec.CPU.Extensions) && sameSlice(options.Features, t.features)
}

// sameSlice reports whether a and b are the same slice, including nil-ness.
func sameSlice(a, b []string) bool {
	if len(a) != len(b) || (a == nil) != (b == nil) {
		return false
	}
	return len(a) == 0 || &a[0] == &b[0]
}

// keepFlagWrites reports whether lowering skips dead-flag elision.
func (o compileOptions) keepFlagWrites() bool { return o.target != nil && o.target.keepFlagWrites }

// options combines the target with one function's settings for the lowering
// pipeline.
func (t *resolvedTarget) options(f Func) compileOptions {
	return compileOptions{
		Architecture: t.spec.Architecture, CPU: t.spec.CPU, Features: t.features, target: t,
		ABI: f.ABI, ManagedCalls: f.Context == ContextGoManaged,
		Stack: f.Stack.Practice, StackPointer: f.Stack.Pointer, StackBytesAvailable: f.Stack.BytesAvailable,
		AssumePointerFree: f.AssumePointerFree, PreferCompactLoops: f.PreferCompactLoops, Harden: f.Harden, LoopAlignment: loopPadding(t.spec.LoopAlignment),
		external: f.Context == ContextExternal, ZeroExtendedNarrow: f.ZeroExtendedNarrow,
		minJumpTableRanges:      int16(min(f.MinJumpTableRanges, ir.MaxPredicateNodes+1)),
		SkipDeadVarInitializers: f.SkipDeadVarInitializers, LateBlockSearchDepth: uint8(min(f.LateBlockSearchDepth, 255)),
		SkipStackAreaZeroing: f.SkipStackAreaZeroing,
		MathNaN:              f.MathNaN,
		pcRelativeSymbols:    f.PCRelativeSymbols,
		regionBits:           t.spec.RegionBits,
	}
}

// compileOptions is the lowering pipeline's view of one Target and Func.
type compileOptions struct {
	Architecture        string
	CPU                 abi.CPUProfile
	Features            []string // nil detects, empty forces scalar lanes
	ABI                 abi.Flavor
	ManagedCalls        bool
	Stack               abi.StackPractice
	StackPointer        abi.StackPointerRole
	StackBytesAvailable int
	AssumePointerFree   bool
	PreferCompactLoops  bool
	Harden              bool
	LoopAlignment       uint8
	// LateBlockSearchDepth is Func.LateBlockSearchDepth, at most 255 (the
	// search ends at the first block no predecessor path reaches).
	LateBlockSearchDepth uint8
	// ZeroExtendedNarrow is Func.ZeroExtendedNarrow.
	ZeroExtendedNarrow bool
	// SkipDeadVarInitializers is Func.SkipDeadVarInitializers.
	SkipDeadVarInitializers bool
	// SkipStackAreaZeroing is Func.SkipStackAreaZeroing.
	SkipStackAreaZeroing bool
	// MathNaN is Func.MathNaN.
	MathNaN MathNaN
	// Floats is the float passing of the entry Signature (setEntry).
	Floats floatPassing
	// signature is the entry's Signature with nil lists derived, which the
	// report carries (setEntry).
	signature abi.Signature
	// external lowers a ContextExternal function, which runs outside this
	// process: built-in tables (ir.MathPi4Symbol) are embedded in its literal
	// pool instead of linked to this process's copies.
	external bool
	// pcRelativeSymbols is Func.PCRelativeSymbols: on arm64, amd64 and 386 a
	// C call to a constant symbol is a direct call (directCallSymbol).
	pcRelativeSymbols bool
	// regionBits is TargetSpec.RegionBits (ebpf_region.go).
	regionBits uint8
	// floatIntrinsics is the selection target's answer to which scalar
	// float intrinsics it selects whole, which the legalizer then keeps
	// (floatIntrinsicTarget); nil, on the targets without any, expands
	// them all.
	floatIntrinsics floatIntrinsicTarget
	// withholdPreserved allocates only the target's volatile registers. A
	// lowering whose preserved-register saves outgrow a small frame budget
	// retries with it.
	withholdPreserved bool
	// plainHomes keeps Var and label-parameter homes off the preserved
	// registers that only save time (preserved Var homes around calls in
	// loops, preserved label homes for overflow and for values live across
	// calls), so their save slots stay out of the frame. A lowering that
	// outgrows a small frame budget retries with it before withholdPreserved;
	// withholdPreserved implies it.
	plainHomes bool
	// asyncSafe marks a ContextGoManaged function of the SSA pipeline with a
	// block inside an async-safe scope: arm64 X27 and loong64 R30 are not
	// allocated (async_safe_ssa.go).
	asyncSafe bool
	// cpuBound keeps the target's validated CPU contract after lowering
	// detaches its feature list and stores the report's CPU copy.
	cpuBound bool
	// Saturate above the maximum case count. Larger thresholds disable tables.
	minJumpTableRanges int16
	// target is the Target these options came from, when there is one. Its
	// resolved CPU profile and scratch pool are shared by every lowering.
	target *resolvedTarget
}

func (f Func) checkSwitchOptions() error {
	if f.MinJumpTableRanges < -1 || f.MinValueTableCases < -1 {
		return fmt.Errorf("switch table thresholds must be at least -1: %w", ErrInvalidFunction)
	}
	if f.MathNaN > MathNaNQuiet {
		return fmt.Errorf("unknown math NaN rules %d: %w", f.MathNaN, ErrInvalidFunction)
	}
	return nil
}

// MathNaN selects the NaN rules of the portable math functions.
type MathNaN uint8

const (
	// MathNaNGo gives the results of Go's math package. A function may
	// return a signaling NaN input unchanged; Pow(x, ±0) and Pow(1, y)
	// are 1 and Hypot(±Inf, y) is +Inf for every NaN.
	MathNaNGo MathNaN = iota
	// MathNaNQuiet follows IEEE 754 and C's FE_SNANS_ALWAYS_SIGNAL: every
	// NaN result is quiet, and a signaling NaN operand gives a quiet NaN
	// in the Pow and Hypot cases above.
	MathNaNQuiet
)

// Func describes how one function is entered and what it may do.
type Func struct {
	// ABI is the entry calling convention, abi.C or abi.Go.
	ABI abi.Flavor
	// Context says how the function is entered and what it may call.
	Context Context

	// PCRelativeSymbols requests direct calls to bare C symbols on arm64,
	// amd64 and 386, including direct tail branches on arm64. It requires
	// ContextExternal. The default keeps absolute symbol loads. Bytes leaves
	// direct displacements zero for a linker. LinkAt checks reach (+/-128 MiB
	// on arm64, +/-2 GiB on x86) and returns backend.ErrInvalidFunction on
	// failure. Bind rejects direct relocations with execution.ErrInvalidCodeOptions.
	PCRelativeSymbols bool
	// Stack says where spills and outbound calls may use the stack.
	Stack StackPolicy
	// AssumePointerFree explicitly permits Go frame registration with empty
	// pointer maps. Any address used by generated code must be static, outside
	// Go-managed memory, or independently pinned for its entire live range.
	AssumePointerFree bool
	// PreferCompactLoops permits amd64 LOOP and PPC64 CTR countdown loops
	// when register/flag liveness permits them. PPC64 uses a dedicated CTR;
	// calls, other CTR consumers and, in a ContextGoManaged function,
	// async-safe scopes prevent loop fusion (the Go runtime's preemption
	// returns through CTR).
	PreferCompactLoops bool
	// PreferSelectReturns permits optimized arm64 to use conditional
	// selection for a single comparison with two register returns.
	// Harden disables this rewrite. Explicit Select is independent.
	PreferSelectReturns bool
	// MinJumpTableRanges sets the minimum number of runs of adjacent
	// cases with the same destination for a switch jump table. Zero
	// uses eight and -1 disables jump tables. Density, selector width,
	// register availability and Harden still constrain the choice.
	MinJumpTableRanges int
	// MinValueTableCases permits a switch returning scalar constants
	// to load its result from an embedded table. The minimum counts
	// reachable indices, excluding the default. Zero and -1 leave it
	// off. Eligible value tables take priority over jump tables.
	// Harden disables this optimization.
	MinValueTableCases int
	// SkipDeadVarInitializers lets the baseline engine skip a Var's initial
	// value where nothing reads it before the Var is set: no move into its
	// pinned register and no store to its home. Off by default, so every
	// Var's initial value is written, to its pinned register or, at the
	// declaration, to its home, and a frame holds no stale data from
	// earlier code in a Var's register or home; a Var that lives in
	// registers alone gets no home. Ignored when Harden is set.
	SkipDeadVarInitializers bool
	// SkipStackAreaZeroing leaves the stack areas' bytes unspecified at entry
	// instead of zeroed: an area holds whatever its frame or workspace bytes
	// held until the program stores to it. Off by default, so every area
	// starts zeroed. Ignored when Harden is set.
	SkipStackAreaZeroing bool
	// LateBlockSearchDepth bounds how far the baseline engine searches back
	// through predecessors when the next block in layout order has not yet
	// been reached by any edge (for example a loop block entered only from a
	// block later in the layout). The engine then allocates a predecessor
	// first, so that its edge sets the block's entry registers instead of
	// every value starting in memory. Zero, the default, considers only the
	// block's immediate predecessors that an edge has already reached; each
	// further level also tries predecessors of unreached predecessors.
	// Negative values are invalid (ErrInvalidFunction). Generated code is
	// unchanged when every block is reached before it is allocated.
	LateBlockSearchDepth int
	// Harden enables constant blinding, random executable-entry placement, and
	// checked-index speculation protection. See
	// docs/optional-hardening-design.md for target support and limitations.
	Harden bool
	// Constants substitutes compile-time values for symbols before lowering,
	// so the generated code can specialise on them. When it is non-empty it
	// must bind every symbol the program uses (other than built-in math
	// constants), and every entry must name a used symbol. Leave it empty to
	// bind symbols when a template is bound or linked instead.
	Constants map[string]uint64
	// CheckSegments makes a TierBaseline Stream check the segments it
	// receives against every rule ir.Seal applies to the function, so it
	// rejects what Seal would. Without it, the Stream checks only what the
	// baseline engine relies on. A TierOptimized Stream always checks every
	// rule; Lower ignores the field, since its program is sealed.
	CheckSegments bool
	// ZeroExtendedNarrow is a calling convention between functions compiled
	// with it: narrow (8-, 16- and 32-bit) integer parameters arrive
	// zero-extended to the register (64 bits; 32 on 386), so the function
	// does not extend them again, and narrow integer results leave
	// zero-extended. Callers must pass such arguments, as a call whose
	// CallEffect sets ZeroExtendedNarrow does; other upper bits make the
	// function's behavior undefined.
	ZeroExtendedNarrow bool
	// MathNaN selects the NaN rules of the portable math functions
	// (docs/intrinsics.md). The zero value, MathNaNGo, gives Go's results.
	MathNaN MathNaN
}

// StackPolicy says where a function may keep spills and call frames.
type StackPolicy struct {
	// Practice chooses stack use. abi.StackNoUse leaves the stack pointer
	// unchanged and spills to the workspace Code.Call supplies;
	// abi.StackPlatform permits a bounded frame. Outbound calls and system
	// calls require abi.StackPlatform.
	Practice abi.StackPractice
	// Pointer is the stack pointer's role; only abi.StackPointerReserved is
	// supported.
	Pointer abi.StackPointerRole
	// BytesAvailable bounds the frame under abi.StackPlatform.
	BytesAvailable int
}

// Context says how a generated function is entered and what it may call.
type Context uint8

const (
	// ContextNative functions are entered from anywhere through Code.Call
	// and make no outbound calls or system calls.
	ContextNative Context = iota
	// ContextForeign functions are C ABI entries running in a foreign
	// (non-Go-managed) thread context. They may call C functions.
	ContextForeign
	// ContextGoManaged functions run in a Go-managed call chain: a Go call,
	// or a C entry reached through a Go runtime callback. They call Go
	// functions directly and C functions through the runtime gateway. Their
	// frame is registered with the Go runtime when bound, and generated
	// values must be pointer-free (AssumePointerFree).
	ContextGoManaged
	// ContextExternal code runs outside this process, for example written to
	// an executable file. It may make system calls and C calls to symbols
	// resolved when linking. Its template links with Bytes or LinkAt; Bind
	// returns ErrExternalCallOnly. It encodes for any architecture and CPU
	// profile, not only this host's, and embeds the table inline math reads
	// (ir.MathPi4Symbol) in its own code.
	ContextExternal
)

func (c Context) boundary() callableBoundary {
	switch c {
	case ContextForeign:
		return boundaryForeign
	case ContextGoManaged:
		return boundaryManaged
	case ContextExternal:
		return boundaryExternal
	}
	return boundaryLeaf
}

// setEntry records the entry Signature sig (nil lists derived) in o.
func (o *compileOptions) setEntry(sig abi.Signature) {
	if targetArchitecture(*o) == "ebpf" {
		sig = ebpfIntegerWords(sig)
	}
	o.signature, o.Floats = sig, signatureFloats(sig)
}
