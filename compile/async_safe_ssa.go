package compile

import (
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// Async-safe scopes (ir.ScopeExit.AsyncSafe) in the SSA pipeline, with the
// baseline engine's rules (async_safe.go).
//
// lowerSSA sets compileOptions.asyncSafe for a ContextGoManaged program
// with a block wholly inside an async-safe scope (ssaAsyncProgram): the
// machine targets then keep arm64 X27 and loong64 R30 out of the preserved
// registers, the only way either reaches an SSA allocator, and a C entry
// saves them. lowerControlProgram marks the blocks wholly inside such a
// scope (ssaAsyncBlocks), and the control emitter records where each
// block's code begins after layout, from the block labels, and where the
// code after the body begins (the write-barrier stubs, then the split slow
// path): an ssaAsyncPlan. Layout passes keep labels in order and move none
// of them past code, so the code from a block label's PC to the next label's
// is the last such block's, in step order.
//
// At encoding, the plan's ranges cover the code of marked blocks except:
// frame entry and every instruction from a frame leave, a callee-saved
// restore, a 386 x87 return value's load or an instruction that names the
// withheld register (a C entry's restore) to the next block label;
// returns, tail calls, jump tables, literal data, sequence operations and
// the stack check; a write barrier's fast path, from the flag's address to
// the store, inclusive; and the code after the body. As in the engine,
// riscv64 instructions that use X31 are safe at their first PC only and
// none where X31 is live into them, ppc64le instructions that may write R0,
// CTR or LR or use VSX registers are safe at their first PC only and none
// where a VMX register or CTR is live (the pipeline scalarizes ppc64le
// vectors and forms no CTR loop in such a program), and 386 x87 results are
// unsafe. checkAsyncSafeFrame and
// ssaAsyncPlan.checkLayout verify the ranges as the engine's checks do.

// ssaAsyncProgram reports whether lowering program for f through the SSA
// pipeline honours an async-safe scope: a ContextGoManaged
// function, this Go release, and a block wholly inside a marked scope.
func ssaAsyncProgram(program ir.Input, f Func) bool {
	if !asyncPreemption || f.Context != ContextGoManaged || program == nil {
		return false
	}
	var exits []ir.ScopeExit
	var control *ir.Control
	switch p := program.(type) {
	case *ir.SealedProgram:
		if p == nil {
			return false
		}
		exits, control = p.ScopeExits(), p.Control()
	case *ir.Program:
		if p == nil {
			return false
		}
		exits, control = p.ScopeExits, p.Control
	default:
		c := program.Clone()
		if c == nil {
			return false
		}
		exits, control = c.ScopeExits, c.Control
	}
	marked := false
	for i := range exits {
		marked = marked || exits[i].AsyncSafe && exits[i].ID != 0
	}
	if !marked || control == nil {
		return false
	}
	return slices.Contains(ssaAsyncBlocks(control, exits), true)
}

// ssaAsyncBlocks reports, for each block of control (its segments in step
// order), whether it lies wholly inside an async-safe scope of exits: one
// entered before the block's first instruction and left after its last.
// Nested scopes inherit the mark, and lie inside their parents, so the
// marked scopes themselves decide. It returns nil when no block does.
func ssaAsyncBlocks(control *ir.Control, exits []ir.ScopeExit) []bool {
	var blocks []bool
	any := false
	for _, step := range control.Steps {
		if step.IsLabel {
			continue
		}
		in := false
		for i := range exits {
			x := &exits[i]
			if x.AsyncSafe && x.ID != 0 && x.Enter < step.Start && x.Position-1 >= step.End {
				in = true
				break
			}
		}
		blocks = append(blocks, in)
		any = any || in
	}
	if !any {
		return nil
	}
	return blocks
}

// asyncWithheldRegister returns the register t keeps out of allocation in
// a function with async-safe blocks.
func asyncWithheldRegister(t machineTarget) (physReg, bool) {
	if w, ok := t.(interface{ asyncWithheld() bool }); ok && w.asyncWithheld() {
		if r := asyncClobberedRegister(t.Architecture()); r >= 0 {
			return physReg(r), true
		}
	}
	return 0, false
}

// ssaAsyncClobbers counts the withheld register as written, which the
// runtime may change: the report lists it, and a C entry saves and
// restores it.
func ssaAsyncClobbers(target machineTarget, e *physicalEmitter, written *registerWrites) {
	r, ok := asyncWithheldRegister(target)
	if !ok {
		return
	}
	written[r] = true
	if target.ABIFlavor() == abi.C && !slices.Contains(e.allocatedSaves, r) {
		e.allocatedSaves = append(e.allocatedSaves, r)
	}
}

// ssaAsyncMark is a block label's PC after layout and whether its block is
// async-safe.
type ssaAsyncMark struct {
	pc   int
	safe bool
}

// ssaAsyncPlan locates the async-safe blocks of an SSA function's final
// code.
type ssaAsyncPlan struct {
	// marks are the block labels in step order; their PCs do not decrease.
	marks []ssaAsyncMark
	// outOfLine is the PC of the code after the body: the write-barrier
	// stubs, then the split slow path, or the end of the code.
	outOfLine    int
	architecture string
	// withheld is the register asyncPreempt clobbers, kept out of the
	// allocation, or -1.
	withheld int
}

// newSSAAsyncPlan returns the plan of the control emitter's final layout:
// labels holds each label's PC; outOfLine is the first label after the
// body, or -1 for none, when the body ends at end.
func (e *Emitter) newSSAAsyncPlan(labels []int, outOfLine ir.Label, end int, target machineTarget) *ssaAsyncPlan {
	plan := &ssaAsyncPlan{outOfLine: end, architecture: target.Architecture(), withheld: -1}
	if outOfLine >= 0 {
		plan.outOfLine = labels[outOfLine]
	}
	if r, ok := asyncWithheldRegister(target); ok {
		plan.withheld = int(r)
	}
	for _, step := range e.steps {
		if step.kind != stepLabel {
			continue
		}
		block := e.blockOf[step.label]
		plan.marks = append(plan.marks, ssaAsyncMark{pc: labels[step.label], safe: block < len(e.asyncBlocks) && e.asyncBlocks[block]})
	}
	return plan
}

// apply adds the plan's ranges in program, whose code is code, to info,
// after checking them.
func (p *ssaAsyncPlan) apply(info goUnwindInfo, program *physicalProgram, code []byte) (goUnwindInfo, error) {
	ranges := p.ranges(program, code)
	if len(ranges) == 0 {
		return info, nil
	}
	if err := checkAsyncSafeFrameOf("ssa", info, ranges); err != nil {
		return info, err
	}
	if err := p.checkLayout(program, info.CodeBytes, ranges); err != nil {
		return info, err
	}
	info.AsyncSafe = ranges
	return info, nil
}

// names reports whether ins names register r in a register field.
func names(ins *machine.Instruction, r int) bool {
	x := physReg(r)
	return ins.A == x || ins.B == x || ins.C == x || ins.D == x || ins.E == x || ins.HighA == x || ins.HighB == x || ins.HighC == x
}

// ssaAsyncUnsafe reports an instruction that is never async-safe, and
// whether every instruction after it to the next block label is unsafe too
// (an epilogue's).
func (p *ssaAsyncPlan) ssaAsyncUnsafe(ins *machine.Instruction) (unsafe, tail bool) {
	switch ins.Op {
	case machine.OpFrameEnter, machine.OpReturn, machine.OpTailCall, machine.OpJumpTable, machine.OpLiteralData,
		machine.OpSaveLink, machine.OpSaveCFloat, machine.OpSaveCVector, machine.OpSaveCondition,
		machine.OpStackCheck, machine.OpMoreStack, machine.OpStackPointer, machine.OpSetStackPointer,
		machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
		return true, false
	case machine.OpFrameLeave, machine.OpRestoreLink, machine.OpRestoreCFloat, machine.OpRestoreCVector, machine.OpRestoreCondition:
		return true, true
	case machine.OpX87Result:
		// Imm 0 loads a C return value into ST(0), before the return.
		return true, ins.Imm == 0
	}
	if p.withheld >= 0 && names(ins, p.withheld) {
		// A C entry's restore of the withheld register, which the caller
		// then expects unchanged.
		return true, true
	}
	return false, false
}

// writeBarrierFlagRegister is the register an OpStorePointer's fast path
// loads the flag through (store_pointer.go).
func writeBarrierFlagRegister(architecture string) physReg {
	if architecture == "arm64" {
		return 16
	}
	return 11
}

// ranges returns the plan's async-safe ranges in program, whose code is
// code, sorted and merged.
func (p *ssaAsyncPlan) ranges(program *physicalProgram, code []byte) []goregister.PCRange {
	n := program.code.count()
	pcs := make([]int, n+1)
	for i := range n {
		pcs[i] = program.code.pcAt(i)
	}
	pcs[n] = len(code)
	end := n
	for i := range n {
		if pcs[i] >= p.outOfLine {
			end = i
			break
		}
	}
	grain := make([]uint8, end)
	flag := writeBarrierFlagRegister(p.architecture)
	k := 0
	state, tail, barrier := false, false, false
	var batch [decodeBatch]machine.Instruction
	var window []machine.Instruction
	for i := 0; i < end; i += len(window) {
		window = program.code.decodeFrom(i, batch[:min(len(batch), end-i)])
		for j := range window {
			at, ins := i+j, &window[j]
			for k < len(p.marks) && p.marks[k].pc <= pcs[at] {
				state, tail = p.marks[k].safe, false
				k++
			}
			safe := state && !tail
			unsafe, epilogue := p.ssaAsyncUnsafe(ins)
			if unsafe {
				safe = false
				tail = tail || epilogue
			}
			if k > 0 && (ins.Op == machine.OpBranchZero || ins.Op == machine.OpJumpIf) && int(ins.Imm) >= p.outOfLine {
				// A write barrier's branch to its slow path: the fast path
				// began with the flag's address, two (arm64: address,
				// load) or three (amd64: and the compare) instructions
				// back.
				start := at - 1
				for start >= 0 && at-start <= 3 {
					if op := program.code.opAt(start); (op == machine.OpConst || op == machine.OpSymbol) && program.code.at(start).A == flag {
						break
					}
					start--
				}
				if start < 0 || at-start > 3 {
					return nil
				}
				for x := start; x < at; x++ {
					grain[x] = asyncNone
				}
				barrier = true
			}
			if barrier {
				safe = false
				if ins.Op == machine.OpStore64 {
					barrier = false
				}
			}
			if safe && pcs[at+1] > pcs[at] {
				grain[at] = asyncWhole
			}
		}
	}
	switch p.architecture {
	case "riscv64":
		if !p.liveness(program, grain, pcs, code, ssaRISCV64X31Effect) {
			return nil
		}
	case "386":
		if !p.liveness(program, grain, pcs, code, ssaI386X87Effect) {
			return nil
		}
	case "ppc64le":
		for i, g := range grain {
			if g == asyncWhole && ppc64AsyncStartOnly(code[pcs[i]:pcs[i+1]]) {
				grain[i] = asyncStart
			}
		}
		p.ppc64Liveness(program, grain, pcs, code)
	}
	return asyncMergeRanges(grain, pcs, p.architecture)
}

// asyncMergeRanges turns per-instruction granularity into sorted, merged
// ranges at the architecture's PC quantum.
func asyncMergeRanges(grain []uint8, pcs []int, architecture string) []goregister.PCRange {
	quantum := 1
	switch architecture {
	case "arm64", "ppc64le", "loong64":
		quantum = 4
	case "riscv64":
		quantum = 2
	}
	var out []goregister.PCRange
	for i, g := range grain {
		start, stop := pcs[i], pcs[i+1]
		switch g {
		case asyncNone:
			continue
		case asyncStart:
			stop = start + quantum
		}
		if n := len(out); n != 0 && out[n-1].End == start {
			out[n-1].End = stop
			continue
		}
		out = append(out, goregister.PCRange{Start: start, End: stop})
	}
	return out
}

// ssaAsyncEffect is asyncEffect for an SSA instruction ins, whose code is
// code.
type ssaAsyncEffect func(ins *machine.Instruction, code []byte) (reads, kills, touches bool)

// ssaRISCV64X31Effect decodes an instruction's code for X31.
func ssaRISCV64X31Effect(_ *machine.Instruction, code []byte) (reads, kills, touches bool) {
	return riscv64X31Effect(nil, code)
}

// ssaI386X87Effect follows the x87 stack between a C call and the
// OpX87Result that takes its float result from ST(0).
func ssaI386X87Effect(ins *machine.Instruction, _ []byte) (reads, kills, touches bool) {
	switch ins.Op {
	case machine.OpX87Result:
		return ins.Imm == 1, ins.Imm == 0, true
	case machine.OpCallC, machine.OpCallSymbol, machine.OpCallGo, machine.OpSyscall:
		return false, true, false
	}
	return false, false, false
}

// liveness is asyncLiveness for an SSA function: the state effect
// describes, kept within straight-line code, makes an instruction it is
// live into unsafe and one that touches it safe at its first PC only; live
// into a block label or a branch target, it leaves the function without
// ranges.
func (p *ssaAsyncPlan) liveness(program *physicalProgram, grain []uint8, pcs []int, code []byte, effect ssaAsyncEffect) bool {
	var targets []int
	for _, m := range p.marks {
		targets = append(targets, m.pc)
	}
	for i := range program.code.count() {
		switch program.code.opAt(i) {
		case machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
			targets = append(targets, int(program.code.at(i).Imm))
		case machine.OpJumpTable:
			targets = append(targets, program.code.at(i).Table...)
		}
	}
	slices.Sort(targets)
	live := false
	for i := len(grain) - 1; i >= 0; i-- {
		ins := program.code.at(i)
		switch ins.Op {
		case machine.OpJump, machine.OpReturn, machine.OpTailCall, machine.OpJumpTable, machine.OpJumpRegister:
			// The successor is a label (checked there), or none.
			live = false
		}
		reads, kills, touches := effect(&ins, code[pcs[i]:pcs[i+1]])
		live = reads || live && !kills
		switch {
		case live:
			grain[i] = asyncNone
		case touches && grain[i] == asyncWhole:
			grain[i] = asyncStart
		}
		if _, label := slices.BinarySearch(targets, pcs[i]); label && live {
			return false
		}
	}
	return true
}

// checkLayout verifies async-safe ranges against program's code,
// independently of how ranges chose them: each lies after the first
// async-safe block label and before the code after the body (the first
// slow path the split check or a write barrier's branch reaches), and outside
// frame entries, epilogues (from a frame leave, a callee-saved restore, a
// 386 x87 return value's load or the withheld register's restore to the
// return), returns, tail calls, jump tables, literal data, sequences, the
// stack check and write-barrier fast paths (from the flag's address to the
// store). A failure is an internal error.
func (p *ssaAsyncPlan) checkLayout(program *physicalProgram, codeBytes int, ranges []goregister.PCRange) error {
	bad := func(r goregister.PCRange, format string, args ...any) error {
		return fmt.Errorf("ssa: async-safe range [%d,%d) %s: %w", r.Start, r.End, fmt.Sprintf(format, args...), ErrInvalidFunction)
	}
	first := -1
	for _, m := range p.marks {
		if m.safe {
			first = m.pc
			break
		}
	}
	if first < 0 {
		return bad(ranges[0], "in a function without async-safe blocks")
	}
	flagAddress, flagKnown, err := writeBarrierAddress(writeBarrierFlagSymbol)
	flagKnown = flagKnown && err == nil
	flag := writeBarrierFlagRegister(p.architecture)
	type span struct{ start, end int }
	var forbidden []span
	n := program.code.count()
	pcAfter := func(i int) int {
		if i+1 < n {
			return program.code.pcAt(i + 1)
		}
		return codeBytes
	}
	// through returns the end of the first instruction from i on that is
	// one of ops, or the end of the code.
	through := func(i int, ops ...machine.Opcode) int {
		for ; i < n; i++ {
			if slices.Contains(ops, program.code.opAt(i)) {
				return pcAfter(i)
			}
		}
		return codeBytes
	}
	// The code after the body, found from what reaches it: the split
	// check's slow path and the write barriers' slow paths.
	last := codeBytes
	barrierBranch := -1
	for i := range n {
		ins := program.code.at(i)
		pc := program.code.pcAt(i)
		if ins.Op == machine.OpStackCheck {
			last = min(last, int(ins.Disp))
		}
		if barrierBranch >= 0 && i-barrierBranch <= 3 && (ins.Op == machine.OpBranchZero || ins.Op == machine.OpJumpIf) {
			last = min(last, int(ins.Imm))
			barrierBranch = -1
		}
		switch ins.Op {
		case machine.OpFrameEnter, machine.OpReturn, machine.OpTailCall, machine.OpJumpTable, machine.OpLiteralData,
			machine.OpSaveLink, machine.OpSaveCFloat, machine.OpSaveCVector, machine.OpSaveCondition,
			machine.OpStackCheck, machine.OpMoreStack, machine.OpStackPointer, machine.OpSetStackPointer,
			machine.OpLocalAddress, machine.OpJumpRegister, machine.OpTrap:
			forbidden = append(forbidden, span{pc, pcAfter(i)})
		case machine.OpFrameLeave, machine.OpRestoreLink, machine.OpRestoreCFloat, machine.OpRestoreCVector, machine.OpRestoreCondition:
			forbidden = append(forbidden, span{pc, through(i, machine.OpReturn, machine.OpTailCall)})
		case machine.OpX87Result:
			end := pcAfter(i)
			if ins.Imm == 0 {
				end = through(i, machine.OpReturn)
			}
			forbidden = append(forbidden, span{pc, end})
		case machine.OpConst, machine.OpSymbol:
			if ins.A == flag && (ins.Op == machine.OpSymbol && ins.Symbol == writeBarrierFlagSymbol || ins.Op == machine.OpConst && flagKnown && ins.Imm == flagAddress) {
				forbidden = append(forbidden, span{pc, through(i, machine.OpStore64)})
				barrierBranch = i
			}
		}
		if p.withheld >= 0 && pc >= first && names(&ins, p.withheld) {
			forbidden = append(forbidden, span{pc, through(i, machine.OpReturn, machine.OpTailCall)})
		}
	}
	for _, r := range ranges {
		if r.Start < first || r.End > last {
			return bad(r, "outside the body's safe blocks [%d,%d)", first, last)
		}
		for _, f := range forbidden {
			if f.start < r.End && r.Start < f.end {
				return bad(r, "overlaps an uninterruptible sequence [%d,%d)", f.start, f.end)
			}
		}
	}
	return nil
}

// ppc64Liveness makes each body instruction that VMX state or CTR is live
// into unsafe (ppc64AsyncLiveness over all of program's instructions).
func (p *ssaAsyncPlan) ppc64Liveness(program *physicalProgram, grain []uint8, pcs []int, code []byte) {
	n := program.code.count()
	units := make([]ppc64Flow, n)
	for i := range n {
		ins := program.code.at(i)
		f := ppc64Flow{start: pcs[i], end: pcs[i+1]}
		switch ins.Op {
		case machine.OpJump:
			f.kind, f.target = flowJump, int(ins.Imm)
		case machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
			f.kind, f.target = flowBranch, int(ins.Imm)
		case machine.OpJumpTable:
			// Its MTCTR writes CTR before its BCTR reads it, but the BCL
			// between them hides the write from ppc64AsyncEffect: it has
			// no effect of its own, and its table is no code.
			f.kind, f.targets, f.end = flowTable, ins.Table, f.start
		case machine.OpReturn, machine.OpTailCall, machine.OpJumpRegister:
			f.kind = flowStop
		}
		units[i] = f
	}
	live := ppc64AsyncLiveness(units, code)
	for i := range grain {
		if live[i] != 0 {
			grain[i] = asyncNone
		}
	}
}
