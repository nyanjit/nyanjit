package execution

import (
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// ErrClosed is returned when a closed code object is invoked.
var ErrClosed = errors.New("nyanjit: code is closed")

// ErrArity is returned when Call receives the wrong number of arguments.
var ErrArity = errors.New("nyanjit: argument count does not match function")

// ErrInvalidCodeOptions indicates an inconsistent execution boundary.
var ErrInvalidCodeOptions = errors.New("execution: invalid code options")

// ErrResultWidth means the chosen call method cannot represent the function result.
var ErrResultWidth = errors.New("execution: result width does not match call method")

// CodeOptions describes a mapped function's execution boundary.
type CodeOptions struct {
	// Harden randomizes the aligned entry offset within the owned mapping.
	// Compiler-generated templates propagate compile.Func.Harden here. Raw
	// byte callers remain responsible for constant and index hardening.
	Harden bool
	// Signature describes the entry's parameter and result words. Call and
	// CallPair take one native word per parameter word (two for a 64-bit
	// word on 32-bit hosts) and route WordFloat words through floating
	// point registers, and return a narrow integer result word extended by
	// its kind: a WordUnsigned one zero-extended, a WordSigned one
	// sign-extended, whatever the code left above its width (a C entry's
	// psABI may leave it extended otherwise). Func compares it with the Go
	// function type. An empty
	// Results is one 64-bit WordUnsigned result word. Results holds at most
	// one word, the two 64-bit WordUnsigned words of a 128-bit C result on
	// 64-bit hosts, or a Go entry's several results (which Call and
	// CallPair refuse with ErrResultWidth; CallResults and Func return them).
	Signature      abi.Signature
	WorkspaceBytes int
	ABI            abi.Flavor
	Foreign        bool
	GoManaged      bool
	// ParameterTypes contains exact aggregate entry types; nil entries are raw
	// scalar words. Func checks these types; raw Call/CallPair require callers
	// to supply the matching aggregate types and memory layouts.
	ParameterTypes []reflect.Type
	// StackBytes bounds body and outgoing-call stack usage. Raw-byte callers
	// must supply an accurate bound.
	StackBytes int
	// GoCallTargets describes fixed outbound Go calls. Callable templates reject
	// dynamic targets and generated ones other than the entries of bound
	// Go-managed Go-ABI Codes, which check the goroutine stack themselves, so
	// every frame either checks the stack or fits Go's nosplit allowance.
	GoCallTargets []GoCallTarget
	// External marks code that runs outside this process. NewCode and
	// Template.Bind reject it with ErrExternalCallOnly; link it with
	// Template.Bytes or Template.LinkAt instead.
	External bool
	// Finalizers release host resources the code reaches through addresses
	// compiled into it. Codes that NewCode, Bind, BindIn and BindAll create
	// with the same list (the same backing array, which every lowering of
	// one ir.SealedProgram passes) share one count: the list runs once, when
	// the last of them is closed and its calls have returned. Binding with the
	// list then returns ErrClosed. A Code whose entry Func exposed keeps its
	// share for the process lifetime. Template.Bytes and LinkAt take no share:
	// their caller keeps the resources alive.
	Finalizers backend.Finalizers
	// goCallSignatures are, for each GoCallTarget, the signatures of the
	// calls that may reach it, which Bind takes from compile's symbol
	// resolver (callSignature); pointerLive marks an entry whose WordPointer
	// parameter is live across a call (goCallPointerLive).
	goCallSignatures [][][]uint64
	pointerLive      bool
}

// ErrExternalCallOnly means the code may only run outside this process, for
// example because it makes system calls or calls unchecked external symbols.
var ErrExternalCallOnly = errors.New("nyanjit: outbound calls require an external execution boundary")

// Code owns a generated function and its executable mapping. Close stops new
// calls through Code; reclamation waits for calls already in progress without
// blocking Close. Func values retain process-lifetime mappings.
// Registered Go-call mappings remain allocated because
// the Go runtime cannot remove their function metadata.
type Code struct {
	mu      sync.Mutex
	mem     []byte
	arena   *Arena     // owns mem when non-nil
	shared  *sharedRun // pages mem shares with other Codes from one BindAll
	entry   uintptr    // immutable after publication; state controls entry admission
	options CodeOptions
	floats  *floatPlan // routes WordFloat words; nil when integer-only
	result  resultExtension
	fixed   fixedPlan  // the fixed-arity calls' view of options
	multi   *multiPlan // the result words of a Go entry of several; else nil
	// args386 are the ABI0 frame offsets of a 386 Go entry's parameter words
	// (packGo386At); nil elsewhere.
	args386     []int
	state       atomic.Uint64
	funcExposed bool
	// owner counts options.Finalizers' Codes; nil once c's share ended.
	owner *finalizerOwner
	// retained are the references c holds to its generated CallGo targets,
	// released with owner.
	retained []*splitShare
	// split is the share of a published split Code (go_target.go), which
	// then holds owner and retained in their place.
	split *splitShare
}

// codeClosed shares a word with the in-flight count. Closing and acquiring a
// call therefore have one atomic order: a call either owns a reference before
// Close, or observes the closed bit and cannot enter the mapping.
const codeClosed uint64 = 1 << 63

// The assembly trampoline retains the argument-array address across CALL, so
// a local array would escape on every invocation.
var callArgumentSlots = sync.Pool{New: func() any { return new(ArgumentWords) }}

// FrameRegistrar registers runtime metadata before the entry point is exposed.
// linked reports whether the runtime already retains the mapping if registration
// fails, in which case the mapping cannot be released.
type FrameRegistrar func(mem []byte) (linked bool, err error)

// NewCode maps machine bytes and optionally registers their runtime frame.
// It returns ErrEmptyCode for no bytes; ErrExternalCallOnly for External
// options; ErrInvalidCodeOptions for inconsistent options or a register
// function that does not match GoManaged; backend.ErrBackendLimit (as
// compile.ErrBackendLimit) when StackBytes exceeds the call boundary's stack
// limit (640 bytes on 64-bit hosts, 240 on 386, 1 MiB for foreign entries
// and 256 KiB for them on darwin: code with a foreign frame above 4096
// bytes must probe the thread stack's guard page itself, as compiled frames
// do);
// backend.ErrInvalidFunction for a GoCallTarget that is not an ordinary Go
// function; ErrUnsupported where native or foreign execution is
// unsupported, which on darwin/arm64 includes entries with float words,
// Go entries of several results and Go-managed code;
// ErrClosed when options.Finalizers have already run; and otherwise the error
// from mapping memory or from register.
func NewCode(code []byte, options CodeOptions, register FrameRegistrar) (*Code, error) {
	return newCode(code, options, register, nil, nil, false)
}

// newCode is NewCode for code whose relocations the mapping address
// resolves, placed in arena when it is not nil. split reports that register
// registers a Splittable frame.
func newCode(code []byte, options CodeOptions, register FrameRegistrar, relocations []machine.Relocation, arena *Arena, split bool) (*Code, error) {
	m, err := prepareCode(code, options, register, relocations, split, nil)
	if err != nil {
		return nil, err
	}
	var mem []byte
	if arena != nil {
		mem, err = arena.place(m.image, m.relocate)
	} else {
		mem, err = mapCode(m.image, m.relocate)
	}
	if err != nil {
		m.cancel()
		return nil, err
	}
	if m.register != nil {
		linked, err := m.register(m.body(mem))
		if !linked {
			_ = freeMapping(mem, arena)
		}
		if err == nil && !linked {
			err = ErrInvalidCodeOptions
		}
		if err != nil {
			m.cancel()
			return nil, err
		}
	}
	c := m.code(mem, arena, nil)
	m.publish(c, nil)
	return c, nil
}

// mapping is a validated mapping image waiting to be placed.
type mapping struct {
	image    []byte // the whole image, trap padding included
	offset   int    // body offset within image
	size     int    // body length
	relocate func([]byte) error
	register FrameRegistrar
	options  CodeOptions
	floats   *floatPlan
	owner    *finalizerOwner // acquired for the Code; cancel it if none results
	retained []*splitShare   // acquired with owner
	split    bool            // a Splittable Go-managed frame
}

// cancel undoes the Finalizers shares prepareCode acquired, for a mapping
// that became no Code.
func (m *mapping) cancel() {
	m.owner.cancel()
	releaseRetained(m.retained)
}

// publish records c, the Code of m, when it is a Splittable entry
// (go_target.go): of either ABI for the raw call helpers, and as a CallGo
// target when it is Go-ABI; with share, or with a share of its
// own when share is nil. c's Finalizers share and its references to its
// callees move into the share, which keeps them while c or any caller of c
// can run.
func (m *mapping) publish(c *Code, share *splitShare) {
	if !m.split || !m.options.GoManaged || !splitPrologues {
		return
	}
	if share == nil {
		share = newSplitShare(1)
	}
	share.mu.Lock()
	share.owners = append(share.owners, listShare{owner: c.owner, list: m.options.Finalizers})
	share.retained = append(share.retained, c.retained...)
	share.mu.Unlock()
	c.owner, c.retained, c.split = nil, nil, share
	addSplitEntry(c.entry, splitEntry{share: share, signature: entrySignature(m.options), goABI: m.options.ABI == abi.Go})
}

// prepareCode validates options and builds the mapping image without
// allocating executable memory. split reports a Splittable frame, and
// members the entries of a BindGroup's other members, which its Go calls
// may reach.
func prepareCode(code []byte, options CodeOptions, register FrameRegistrar, relocations []machine.Relocation, split bool, members map[uintptr]splitEntry) (mapping, error) {
	if options.External {
		return mapping{}, ErrExternalCallOnly
	}
	var retained []*splitShare
	for k, target := range options.GoCallTargets {
		if target.Symbol != "" {
			return mapping{}, ErrInvalidCodeOptions
		}
		var signatures [][]uint64
		if k < len(options.goCallSignatures) {
			signatures = options.goCallSignatures[k]
		}
		entry, generated, err := validateGoCallTarget(target.Address, members, signatures)
		if err != nil {
			return mapping{}, err
		}
		// A BindGroup's members share one share: calls among them take
		// no reference, which would never end.
		if _, member := members[uintptr(target.Address)]; generated && !member {
			retained = append(retained, entry.share)
		}
	}
	limit := 640
	if strconv.IntSize == 32 {
		limit = 240
	}
	if split {
		// The split prologue grows the goroutine stack to hold the frame;
		// goregister bounds it.
		limit = 1 << 20
	}
	if options.Foreign {
		// Compiled frames above 4096 bytes probe the thread stack's guard
		// page as they open (FrameEnter); raw code must probe its own.
		limit = foreignStackLimit
	}
	if options.StackBytes < 0 || options.StackBytes > limit {
		return mapping{}, fmt.Errorf("call frame %d exceeds %d-byte stack limit: %w", options.StackBytes, limit, backend.ErrBackendLimit)
	}
	options.Signature = hostSignature(options.Signature)
	if !validSignature(options) || options.WorkspaceBytes < 0 ||
		(options.ParameterTypes != nil && len(options.ParameterTypes) != options.arity()) ||
		(options.ABI != abi.C && options.ABI != abi.Go) ||
		(options.Foreign && options.ABI != abi.C) ||
		(options.Foreign && options.GoManaged) ||
		(options.GoManaged != (register != nil)) {
		return mapping{}, ErrInvalidCodeOptions
	}
	floats, err := newFloatPlan(options)
	if err != nil {
		return mapping{}, err
	}
	if options.Foreign && !foreignSupported() {
		return mapping{}, foreignUnavailable()
	}
	if err := hostEntryError(&options); err != nil {
		return mapping{}, err
	}
	image, offset, err := mappingBody(code, options.Harden, register != nil, rand.Reader)
	if err != nil {
		return mapping{}, err
	}
	var relocate func([]byte) error
	if len(relocations) != 0 {
		relocate = func(mem []byte) error {
			body := mem[offset : offset+len(code)]
			linked, err := machine.LinkRelocationsAt(body, relocations, nil, uint64(Entry(body)))
			if err != nil {
				return err
			}
			copy(body, linked)
			return nil
		}
	}
	options.Signature = options.Signature.Clone()
	options.ParameterTypes = append([]reflect.Type(nil), options.ParameterTypes...)
	options.GoCallTargets = append([]GoCallTarget(nil), options.GoCallTargets...)
	owner := ownerFor(options.Finalizers)
	if !owner.acquire() {
		return mapping{}, ErrClosed
	}
	for i, share := range retained {
		if !share.acquire() {
			owner.cancel()
			releaseRetained(retained[:i])
			return mapping{}, ErrClosed
		}
	}
	return mapping{image: image, offset: offset, size: len(code), relocate: relocate, register: register, options: options, floats: floats, owner: owner, retained: retained, split: split}, nil
}

// body returns the function body within mem, a placed copy of the image.
func (m *mapping) body(mem []byte) []byte { return mem[m.offset : m.offset+m.size] }

// code returns the Code owning mem, a placed copy of the image.
func (m *mapping) code(mem []byte, arena *Arena, shared *sharedRun) *Code {
	return &Code{mem: mem, arena: arena, shared: shared, entry: Entry(mem[m.offset:]), options: m.options, floats: m.floats, result: resultExtensionOf(m.options), fixed: fixedPlanOf(m.options, m.floats), multi: multiPlanOf(m.options), args386: go386ArgOffsets(m.options), owner: m.owner, retained: m.retained}
}

func freeMapping(mem []byte, arena *Arena) error {
	if arena != nil {
		return arena.release(mem)
	}
	return Unmap(mem)
}

// EntryAddress returns the executable entry point for trusted raw calls. A
// CallGo target accepts it only when this is a bound Go-ABI Go-managed Code
// with a split prologue that checks the goroutine stack, and the call's
// signature matches; a caller bound with it keeps this Code's Finalizers
// for as long as the caller can run. Otherwise its owner must keep this
// Code open for the generated caller's entire lifetime. The package-level
// Call helpers refuse the entry of a Go-managed Code with a split prologue:
// call it through Call, CallPair or Func, whose trampolines hold its spill
// area. An entry whose report lists WorkspaceBytes expects its workspace in
// the report's WorkspaceRegister and is not a C function a C caller can
// enter. It returns ErrClosed after Close.
func (c *Code) EntryAddress() (uintptr, error) {
	if c == nil {
		return 0, ErrClosed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entry == 0 || c.state.Load()&codeClosed != 0 {
		return 0, ErrClosed
	}
	return c.entry, nil
}

// argumentWords is the native word count Call expects.
func (c *Code) argumentWords() int { return c.options.argumentWords() }

// Call invokes any entry kind with raw native ABI argument words and returns
// its first result word; a narrow integer result is extended by its kind
// (CodeOptions.Signature). Use c.Call(Words(values...)...) to marshal logical
// arguments and keep pointer/aggregate roots alive through callbacks and stack
// growth. Pass the original Words slice: copying its words drops ownership.
// On 32-bit hosts a 64-bit result needs CallPair.
//
// Call returns ErrClosed after Close, ErrArity when len(args) is not the
// entry's argument word count, ErrResultWidth for a two-word result, and the
// error from Scratch when the entry's workspace cannot be allocated.
//
// Call does not check parameter Go types or pointer validity. Matching the
// compiled signature, aggregate layouts and memory lifetimes is the caller's
// responsibility. Hand-built uintptr addresses must refer to live memory;
// stack addresses must not reach generated code that can call back into Go.
// The uintptrescapes directive applies to direct calls, not interface method
// signatures. Use Words for pointer arguments through either kind of call.
//
// Call admits the call (two atomic read-modify-writes) and allocates its
// variadic slice; Code.Callee serves repeated or concurrent calls without
// either, and CallResults several result words.
//
//go:uintptrescapes
func (c *Code) Call(args ...uintptr) (uintptr, error) {
	lo, _, err := c.call(false, args)
	return lo, err
}

// CallPair invokes the generated function and returns both result words, low
// first. It serves C ABI functions returning two words and, on 32-bit hosts,
// any result, whose 64-bit values arrive in EAX:EDX or the Go result slot.
// On 64-bit hosts a one-word result is returned with hi zero; Wide joins the
// words portably, and on 32-bit hosts hi extends a narrow integer result as
// lo is extended. Like Call, this is a raw boundary for every entry kind.
// Use c.CallPair(Words(values...)...) and supply the compiled parameter types.
// Its errors are Call's, except that a two-word result is accepted for C ABI
// entries.
//
//go:uintptrescapes
func (c *Code) CallPair(args ...uintptr) (uintptr, uintptr, error) {
	return c.call(true, args)
}

// resultExtension is how Call and CallPair extend a narrow integer result
// word, whatever the generated code left above its width: a C entry's
// psABI may leave it sign-extended (riscv64 and loong64 extend unsigned int
// too) or unspecified.
type resultExtension struct {
	bits   uint8 // the result's width when narrower than 64 bits, else 0
	signed bool  // WordSigned: sign-extend; otherwise zero-extend
}

// resultExtensionOf returns the extension of options' result: one WordSigned
// or WordUnsigned word of 8, 16 or 32 bits.
func resultExtensionOf(options CodeOptions) resultExtension {
	if len(options.Signature.Results) != 1 {
		return resultExtension{}
	}
	w := options.Signature.Results[0]
	if w.Kind != abi.WordSigned && w.Kind != abi.WordUnsigned || w.Bits >= 64 || w.Bits == 0 {
		return resultExtension{}
	}
	return resultExtension{bits: w.Bits, signed: w.Kind == abi.WordSigned}
}

// apply extends the result words lo and hi: lo from the result's width to
// the native word, and on 32-bit hosts hi as lo's 64-bit extension, so
// Wide(lo, hi) is the 64-bit value.
func (r resultExtension) apply(lo, hi uintptr) (uintptr, uintptr) {
	if r.bits == 0 {
		return lo, hi
	}
	if shift := uint(strconv.IntSize) - uint(r.bits); shift != 0 {
		if r.signed {
			lo = uintptr(int(lo<<shift) >> shift)
		} else {
			lo = lo << shift >> shift
		}
	}
	if strconv.IntSize == 32 {
		hi = 0
		if r.signed {
			hi = uintptr(int(lo) >> 31)
		}
	}
	return lo, hi
}

func (c *Code) call(pair bool, args []uintptr) (uintptr, uintptr, error) {
	if !pair && c != nil && c.entry != 0 && c.fixed.words >= 0 && len(args) <= MaxArgumentWords {
		var words ArgumentWords
		copy(words[:], args)
		lo, err := c.enterFixed(&words, len(args), int(c.fixed.words), false)
		// A Words result owns the Go memory its words address.
		runtime.KeepAlive(args)
		lo, _ = c.result.apply(lo, 0)
		return lo, 0, err
	}
	lo, hi, err := c.callWords(pair, args)
	if err != nil {
		return lo, hi, err
	}
	lo, hi = c.result.apply(lo, hi)
	return lo, hi, nil
}

func (c *Code) callWords(pair bool, args []uintptr) (uintptr, uintptr, error) {
	if c == nil || c.entry == 0 {
		return 0, 0, ErrClosed
	}
	if !c.beginCall() {
		return 0, 0, ErrClosed
	}
	defer c.endCall()
	return c.callAdmitted(pair, args)
}

// callAdmitted is callWords for a caller that already holds an admission of
// c: a call's own or a Callee's.
func (c *Code) callAdmitted(pair bool, args []uintptr) (uintptr, uintptr, error) {
	entry := c.entry
	if len(args) != c.argumentWords() {
		return 0, 0, ErrArity
	}
	// Call and CallPair copy one or two result words: a Go entry of
	// several results is reached through Func or LeafFunc.
	two := c.options.resultWords() == 2
	if c.options.resultWords() > 2 || two && (!pair || c.options.ABI != abi.C) {
		return 0, 0, ErrResultWidth
	}
	if c.options.Foreign && c.floats != nil {
		lo, hi := callForeignFloats(entry, c.floats, args)
		runtime.KeepAlive(args)
		if !pair || strconv.IntSize == 64 {
			hi = 0
		}
		return lo, hi, nil
	}
	if c.options.Foreign {
		lo, hi := CallForeignPair(entry, args)
		runtime.KeepAlive(args)
		if !pair || strconv.IntSize == 64 {
			hi = 0
		}
		return lo, hi, nil
	}
	var workspace []byte
	if c.options.WorkspaceBytes != 0 {
		var err error
		workspace, err = Scratch(c.options.WorkspaceBytes)
		if err != nil {
			return 0, 0, err
		}
		defer FreeScratch(workspace)
	}
	var workspaceAddress uintptr
	if len(workspace) != 0 {
		workspaceAddress = uintptr(unsafe.Pointer(&workspace[0]))
	}
	if c.floats != nil {
		lo, hi := c.callFloats(entry, args, workspaceAddress)
		runtime.KeepAlive(args)
		return lo, hi, nil
	}
	slots := callArgumentSlots.Get().(*ArgumentWords)
	copy(slots[:], args)
	words := len(args)
	if strconv.IntSize == 32 && c.options.ABI == abi.Go {
		// Go's ABI0 frame packs narrow words (go386Offsets).
		words = packGo386At(c.options.Signature.Params, c.args386, slots)
	}
	var lo, hi uintptr
	switch {
	case c.options.GoManaged:
		lo, hi = callManagedEntry(two, c.options.ABI, entry, slots, workspaceAddress, words)
	case two:
		lo, hi = callPair(entry, slots, workspaceAddress)
	default:
		lo, hi = callWithABIArity(c.options.ABI, entry, slots, workspaceAddress, words)
	}
	clear(slots[:])
	callArgumentSlots.Put(slots)
	// A Words result owns the Go memory its words address.
	runtime.KeepAlive(args)
	return lo, hi, nil
}

// Close releases unregistered executable mappings. Registered Go-call code
// and code exposed through Func remain mapped for the process lifetime. A call
// already in progress, and every Callee not yet released, keeps its mapping
// until it returns or is released. Close never waits for callbacks or Callees
// and is safe to call more than once. The Code's share of its
// Finalizers ends with its last call, and the last share runs them (see
// CodeOptions.Finalizers).
func (c *Code) Close() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	c.state.Or(codeClosed)
	err := c.releaseMapping()
	owner, retained, split := c.takeOwner()
	c.mu.Unlock()
	owner.release(c.options.Finalizers)
	releaseRetained(retained)
	if split != nil {
		split.release()
	}
	return err
}

// takeOwner returns c's Finalizers share, and those it retains of its
// generated CallGo targets, once c is closed and no call is in progress,
// except for Code whose entry Func exposed: its function values stay
// callable. The caller holds c.mu and releases the shares after unlocking,
// since Finalizers may call back into this package.
func (c *Code) takeOwner() (*finalizerOwner, []*splitShare, *splitShare) {
	if c.owner == nil && c.retained == nil && c.split == nil || c.funcExposed || c.state.Load() != codeClosed {
		return nil, nil, nil
	}
	owner, retained, split := c.owner, c.retained, c.split
	c.owner, c.retained, c.split = nil, nil, nil
	return owner, retained, split
}

// releaseRetained ends the references a closed Code held to its generated
// CallGo targets.
func releaseRetained(retained []*splitShare) {
	for _, share := range retained {
		share.release()
	}
}

func (c *Code) releaseMapping() error {
	if c.state.Load() != codeClosed || c.options.GoManaged || c.funcExposed || c.mem == nil {
		return nil
	}
	var err error
	if c.shared != nil {
		err = c.arena.releaseShared(c.shared, c.mem)
	} else {
		err = freeMapping(c.mem, c.arena)
	}
	if err != nil && c.arena == nil {
		return err // a later Close retries the unmap
	}
	// Arena pages are accounted for even when they could not be decommitted.
	c.mem = nil
	return err
}

// beginCall acquires the mapping without taking the close/release mutex.
func (c *Code) beginCall() bool {
	if c.state.Add(1)&codeClosed == 0 {
		return true
	}
	// An increment ordered after Close never grants entry. It may arrive
	// after reclamation; undoing that reference only touches Code itself.
	c.endCall()
	return false
}

func (c *Code) endCall() {
	if c.state.Add(^uint64(0)) == codeClosed {
		// Only the last call after Close needs the release lock. Close either
		// sees our zero count itself or leaves reclamation to this call.
		c.mu.Lock()
		_ = c.releaseMapping()
		owner, retained, split := c.takeOwner()
		c.mu.Unlock()
		owner.release(c.options.Finalizers)
		releaseRetained(retained)
		if split != nil {
			split.release()
		}
	}
}
