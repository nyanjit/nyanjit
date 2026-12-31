package compile

import (
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/sequence"
)

// Split prologues. Every ContextGoManaged function begins as a Go function
// does that checks its stack (cmd/internal/obj's stacksplit): at SP delta
// zero, machine.OpStackCheck compares SP less the frame with g.stackguard0,
// and branches to an out-of-line slow path when the goroutine stack cannot
// hold the frame and Go's 800-byte nosplit allowance below it. The slow
// path, after everything else in the function, is
//
//	the address of runtime.morestack_noctxt into the scratch register
//	the stores of the entry's register arguments to the caller's spill area
//	machine.OpMoreStack
//	the loads of the arguments
//	a jump back to the entry, which checks again
//
// The spill area is the one a Go caller reserves above the return address
// (amd64) or the link word (arm64, riscv64, loong64), or above ppc64le's
// fixed frame, with Go's layout: each argument at its natural size and
// alignment, in order (cmd/compile's ABI spill area). 386 passes arguments
// on the stack and spills nothing. morestack may grow (copy) or shrink the
// stack, run the garbage collector or park the goroutine: the call is a
// synchronous safe point, at which no frame exists yet and every live value
// is a spilled scalar. The runtime resumes after the call with only SP, the
// frame pointer, the link register and g kept, so the loads restore the
// arguments and the entry runs again.
//
// The Go unwind table describes the slow path at SP delta zero
// (goUnwindFromProgram's slow argument), and goregister.Frame.Splittable
// lets the frame exceed the nosplit limit: the runtime grows the stack by
// the table's largest delta. Go's slow path is inline on riscv64 and
// ppc64le, for the reach of their conditional branches; OpStackCheck
// branches to its slow path on failure, so there its forms jump over a long
// jump instead, with the same instructions on the fast path.

// morestackSymbol is the symbol of runtime.morestack_noctxt, which a
// Template links to this process's runtime (linkRuntimeSymbols).
const morestackSymbol = "nyanjit.runtime.morestack_noctxt"

// splitFrameLimit bounds a split frame (StackBytes plus CallStackBytes): a
// sanity bound, goregister's for Splittable frames.
const splitFrameLimit = 1 << 20

// splitSpillBase is the offset from SP at entry of the caller's spill area
// on architecture.
func splitSpillBase(architecture string) int {
	if architecture == "ppc64le" {
		return 32
	}
	return 8
}

// splitScratch is the register the slow path calls morestack through, one
// that both the Go and the C convention let a callee write and that passes
// no argument: amd64 R11, 386 EAX, arm64 X16, riscv64 X6, loong64 R12 and
// ppc64le R12.
func splitScratch(architecture string) backend.Register {
	switch architecture {
	case "amd64":
		return 11
	case "arm64":
		return 16
	case "riscv64":
		return 6
	case "loong64", "ppc64le":
		return 12
	}
	return 0
}

// splitStackPointer is the architecture's stack pointer.
func splitStackPointer(architecture string) backend.Register {
	switch architecture {
	case "amd64", "386":
		return 4
	case "arm64":
		return 31
	case "riscv64":
		return 2
	case "loong64":
		return 3
	}
	return 1
}

// splitArgument is an entry argument the slow path spills: its register
// and its size in bytes.
type splitArgument struct {
	reg   backend.Register
	bytes int
}

// splitArguments returns the register arguments of an entry with layout
// entry, parameter widths bits and float passing floats, whose register
// names register maps to the target's numbering.
func splitArguments(architecture string, entry abiEntryLayout, bits []uint8, register func(string) (backend.Register, bool)) ([]splitArgument, error) {
	if architecture == "386" {
		return nil, nil
	}
	if len(entry.arguments) != len(bits) {
		return nil, fmt.Errorf("split prologue: %d argument locations for %d parameters: %w", len(entry.arguments), len(bits), ErrInvalidFunction)
	}
	args := make([]splitArgument, len(bits))
	for k, location := range entry.arguments {
		name := singleABIRegister(location)
		reg, ok := register(name)
		if name == "" || !ok {
			return nil, fmt.Errorf("split prologue: parameter %d is not in one register: %w", k, ErrBackendLimit)
		}
		size := (int(bits[k]) + 7) / 8
		switch size {
		case 1, 2, 4, 8:
		default:
			return nil, fmt.Errorf("split prologue: a %d-bit parameter: %w", bits[k], ErrBackendLimit)
		}
		args[k] = splitArgument{reg: reg, bytes: size}
	}
	return args, nil
}

// splitCheck is the stack check of a frame of frame bytes, whose slow path
// is at PC slow.
func splitCheck(frame, slow int) machine.Instruction {
	return machine.Instruction{Op: machine.OpStackCheck, Imm: uint64(frame), Disp: uint64(slow)}
}

// splitSlowPath appends to code the slow path's spills, OpMoreStack through
// the scratch register (which already holds morestack's address) and
// reloads.
func splitSlowPath(code []machine.Instruction, architecture string, args []splitArgument) []machine.Instruction {
	sp, base := splitStackPointer(architecture), splitSpillBase(architecture)
	offsets := make([]int, len(args))
	offset := 0
	for k, arg := range args {
		offset = (offset + arg.bytes - 1) &^ (arg.bytes - 1)
		offsets[k] = base + offset
		offset += arg.bytes
	}
	for k, arg := range args {
		code = append(code, machine.Instruction{Op: machine.OpStoreOffset, A: sp, B: arg.reg, Disp: uint64(offsets[k]), Bits: uint8(8 * arg.bytes)})
	}
	code = append(code, machine.Instruction{Op: machine.OpMoreStack, A: splitScratch(architecture)})
	for k, arg := range args {
		code = append(code, machine.Instruction{Op: machine.OpLoadOffset, A: arg.reg, B: sp, Disp: uint64(offsets[k]), Bits: uint8(8 * arg.bytes)})
	}
	return code
}

// baselineSplit is the engine's split prologue: the labels of the entry and
// of the slow path, the stack check (a pkSequence record, whose branch
// target finish sets once the slow path is laid out) and the slow path's
// records.
type baselineSplit struct {
	entry, slowLabel int32
	check            bPhys
	slow             []bPhys
}

// splitPrologue builds the engine's split prologue for a frame of frame
// bytes.
func (e *baselineEngine) splitPrologue(frame int) (baselineSplit, error) {
	split := baselineSplit{entry: e.newLabel(), slowLabel: e.newLabel()}
	arch := e.target.architecture
	t := e.sequenceTarget()
	check, err := e.splitSequence(t, []machine.Instruction{splitCheck(frame, 0)})
	if err != nil {
		return baselineSplit{}, err
	}
	split.check = check
	entry, err := e.entryLayoutNow()
	if err != nil {
		return baselineSplit{}, err
	}
	bits := make([]uint8, len(e.params))
	for k, v := range e.params {
		bits[k] = e.recs[v].bits
	}
	args, err := splitArguments(arch, entry, bits, func(name string) (backend.Register, bool) {
		r, ok := e.arch.register(name)
		return breg(r), ok
	})
	if err != nil {
		return baselineSplit{}, err
	}
	scratch, width := int8(splitScratch(arch)), uint8(64)
	if arch == "386" {
		width = 32
	}
	e.symbols = append(e.symbols, morestackSymbol)
	call, err := e.splitSequence(t, splitSlowPath(nil, arch, args))
	if err != nil {
		return baselineSplit{}, err
	}
	split.slow = append(split.slow,
		bPhys{k: pkLabel, imm: uint64(split.slowLabel)},
		bPhys{k: pkSymbol, w: width, a: scratch, imm: uint64(len(e.symbols) - 1)},
		call,
		bPhys{k: pkJump, imm: uint64(split.entry)},
	)
	return split, nil
}

// splitSequence returns the pkSequence record of instructions, laid out with
// t's sizes, as putSequence does without emitting it.
func (e *baselineEngine) splitSequence(t sequence.Target, instructions []machine.Instruction) (bPhys, error) {
	s := bSequence{ins: instructions, at: make([]int32, len(instructions))}
	size := 0
	for k, ins := range instructions {
		s.at[k] = int32(size)
		n := t.Size(ins)
		if n == 0 {
			return bPhys{}, fmt.Errorf("baseline: split prologue operation %d does not encode: %w", ins.Op, ErrBackendLimit)
		}
		size += n
	}
	if size > 255 {
		return bPhys{}, fmt.Errorf("baseline: a split prologue sequence of %d bytes: %w", size, ErrBackendLimit)
	}
	e.seqs = append(e.seqs, s)
	return bPhys{k: pkSequence, imm: uint64(len(e.seqs) - 1), sz: uint8(size)}, nil
}

// entryLayoutNow is the entry layout finish reports, with float passing.
func (e *baselineEngine) entryLayoutNow() (abiEntryLayout, error) {
	var wordBuffer [8]int
	words := wordBuffer[:0]
	regBits := int(architecturePointerBits(e.target.architecture))
	for _, p := range e.params {
		words = append(words, (int(e.recs[p].bits)+regBits-1)/regBits)
	}
	entry, err := cachedEntryLayoutFor(e.target.architecture, e.options.ABI, words)
	if err != nil {
		return abiEntryLayout{}, err
	}
	entry = e.floatEntryLayout(entry)
	if e.target.architecture == "386" && e.options.ABI == abi.Go {
		// ABI0 packs narrow parameters: their widths place them.
		sig := abi.Signature{Params: make([]abi.Word, len(e.params)), Results: e.options.signature.Results}
		for k, v := range e.params {
			sig.Params[k] = abi.Word{Bits: e.recs[v].bits}
		}
		if len(sig.Results) <= 1 {
			sig.Results = []abi.Word{{Bits: 64}}
		}
		layout, err := rootEntryLayout(abi.ClassifyEntry("386", abi.Go, sig))
		if err != nil {
			return abiEntryLayout{}, err
		}
		entry.arguments = layout.arguments
		if len(e.floatEntry.resultLocations) == 0 {
			entry.result = layout.result
		}
	}
	if locations := e.floatEntry.resultLocations; len(locations) > 1 {
		entry.result, entry.results = locations[0], locations
	}
	if e.resultless() && e.returns != 0 {
		// The function has no result, and its report lists none. One
		// that only tail calls passes its callee's result on.
		entry.result, entry.results = abi.ValueLocation{}, nil
	}
	return entry, nil
}

// linkMorestack links the split prologue's morestack symbol in code to this
// process's runtime, as linkBridges links the gateways, and returns the
// relocations that remain.
func linkMorestack(code []byte, relocs []machine.Relocation) ([]byte, []machine.Relocation, error) {
	var calls, rest []machine.Relocation
	for _, r := range relocs {
		if r.Symbol == morestackSymbol {
			calls = append(calls, r)
		} else {
			rest = append(rest, r)
		}
	}
	if len(calls) == 0 {
		return code, relocs, nil
	}
	address, err := morestackAddress()
	if err != nil {
		return nil, nil, err
	}
	linked, err := machine.LinkRelocations(code, calls, map[string]uint64{morestackSymbol: uint64(address)})
	return linked, rest, err
}

// splitPlan is the SSA pipeline's split prologue for a Go-managed function:
// its architecture and register arguments.
type splitPlan struct {
	architecture string
	args         []splitArgument
}

// newSplitPlan returns the split prologue of a Go-managed entry with options
// and parameter widths bits, or nil for another function.
func newSplitPlan(options compileOptions, architecture string, bits []uint8) (*splitPlan, error) {
	if !splitManaged(&options) {
		return nil, nil
	}
	plan := &splitPlan{architecture: architecture}
	if architecture == "386" {
		return plan, nil
	}
	layout, err := floatCall(architecture, abi.FunctionCall, options.ABI, len(bits), nil, options.Floats)
	if err != nil {
		return nil, err
	}
	entry := abiEntryLayout{arguments: make([]abi.ValueLocation, len(layout.ArgumentRegisters))}
	for k, name := range layout.ArgumentRegisters {
		entry.arguments[k] = registerABIValue(name)
	}
	arch := baselineArchFor(architecture)
	plan.args, err = splitArguments(architecture, entry, bits, func(name string) (backend.Register, bool) {
		r, ok := arch.register(name)
		return breg(r), ok
	})
	return plan, err
}

// check is the plan's stack check for a frame of frame bytes; assembly
// gives it the slow path's PC (resolveSplit).
func (p *splitPlan) check(frame int) machine.Instruction { return splitCheck(frame, 0) }

// slowPath appends the slow path to code: morestack's address, the spills,
// the call and the reloads. The caller adds the jump back to the entry.
func (p *splitPlan) slowPath(code []machine.Instruction) []machine.Instruction {
	code = append(code, machine.Instruction{Op: machine.OpSymbol, A: splitScratch(p.architecture), Symbol: morestackSymbol})
	return splitSlowPath(code, p.architecture, p.args)
}

// resolveSplit sets the branch target of the SSA pipeline's stack check in
// program, its first instruction, to its slow path, which begins with the
// load of morestack's address, and returns the slow path's PC, or -1
// without a split prologue.
func resolveSplit(program *physicalProgram) int {
	if program.code.count() == 0 || program.code.opAt(0) != machine.OpStackCheck {
		return -1
	}
	for n := program.code.count() - 1; n > 0; n-- {
		if program.code.opAt(n) != machine.OpSymbol {
			continue
		}
		if ins := program.code.at(n); ins.Symbol != morestackSymbol {
			continue
		}
		pc := program.code.pcAt(n)
		if check := program.code.at(0); check.Disp != uint64(pc) {
			check.Disp = uint64(pc)
			program.code.set(0, &check, 0)
		}
		return pc
	}
	return -1
}

// splitReport adds to the report of a Go-managed function what its split
// prologue can change for a caller. The stack check writes its scratch
// registers and the flags; the slow path writes morestack's address, the
// link moves (arm64 X3, riscv64 X5, loong64 R31, ppc64le R5 and CTR) and,
// with its call, the link register; runtime.morestack_noctxt resumes it
// with every register but SP, the frame pointer, the link register and g
// clobbered, by Go code (newstack): what a Go call may clobber, the C
// callee-saved registers of a C entry included, since the prologue's saves
// follow the check. The report lists that set, which contains every scratch
// and link register named above.
func splitReport(r *abi.EmissionReport) {
	effect, err := cachedCall(r.Architecture, abi.FunctionCall, abi.Go, 0, nil, 0)
	if err != nil {
		return
	}
	merge := func(have, add []string) []string {
		for _, name := range add {
			if !slices.Contains(have, name) {
				have = append(have, name)
			}
		}
		return have
	}
	r.ClobberedRegisters = merge(r.ClobberedRegisters, effect.ClobberedRegisters)
	r.ClobberedFPRegisters = merge(r.ClobberedFPRegisters, effect.ClobberedFPRegisters)
	r.ClobberedSpecialRegisters = merge(r.ClobberedSpecialRegisters, effect.ClobberedSpecialRegisters)
	r.FlagsClobbered = true
	r.FPStatusModified = r.FPStatusModified || len(effect.ClobberedFPRegisters) != 0
}

// splitManaged reports whether a function with options gets a split
// prologue: a Go-managed one, in a build with split prologues.
func splitManaged(options *compileOptions) bool { return splitPrologues && options.ManagedCalls }

// managedNosplitLimit is the frame limit of a Go-managed function without a
// split prologue (split_gate_off.go): Go's nosplit allowance less room for
// the gateways, 640 bytes, or 240 on 386; zero where the target lays out no
// managed frames.
func managedNosplitLimit(target machineTarget) int {
	switch {
	case !target.managedFrames():
		return 0
	case target.Architecture() == "386":
		return 240
	}
	return 640
}
