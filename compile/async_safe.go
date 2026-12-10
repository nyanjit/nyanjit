package compile

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/ir"
)

// Async-safe scopes (ir.ScopeExit.AsyncSafe) in the baseline engine.
//
// A ContextGoManaged function registers every PC unsafe for asynchronous
// preemption (goregister: FuncFlagAsm, PCDATA_UnsafePoint -2) unless its
// program marks scopes async-safe. Then the code of each reachable block
// that lies wholly inside such a scope, or a scope nested in one, is
// registered safe (goregister.Frame.AsyncSafe), except:
//
//   - the prologue (split check, frame entry, callee saves, area zeroing),
//     which precedes every block label, and everything from the first label
//     after the body on (shared epilogue, tail-call epilogues, write-barrier
//     and edge stubs, the split slow path): bLabelOutOfLine ends the walk;
//   - frame leaves, returns and tail calls in the body (inline epilogues),
//     sequences (pkSequence), embedded tables, and jump tables (pkJumpTable)
//     with their data (pkData);
//   - an OpStorePointer's fast path, from the flag's address to the store:
//     a stop there could enable the write barrier between the flag's load
//     and the store;
//   - state that the runtime's asyncPreempt does not restore. arm64 X27 and
//     loong64 R30, which it returns through, are not allocated in such a
//     function (prepareAsyncSafe). riscv64 X31 (the call target and the
//     encoders' temporary) is tracked by decoding each record: a record that
//     uses it is safe at its first PC only, and none where X31 is live into
//     it. ppc64le records that write R0, CTR or LR or use VSX registers are
//     safe at their first PC only (R0 is zero between records), and none
//     where a VMX register or CTR is live (async_safe_vmx.go). The 386
//     x87 records of a C float result are unsafe, as is the code after the
//     load of a C float return value.
//
// The ranges follow the final layout: goUnwind derives them from the unit's
// records and code, and checkAsyncSafe verifies that each lies where the
// frame is fully open and outside the sequences above, or fails the
// Template with ErrInvalidFunction. Marks in other contexts and on Go
// releases other than 1.26 and 1.27 are ignored: that code stays unpreemptible. The
// SSA pipeline applies the same rules (async_safe_ssa.go).

// pkLabel sub flags of a function with async-safe blocks.
const (
	// bLabelAsyncSafe marks the label of a block wholly inside an
	// async-safe scope.
	bLabelAsyncSafe uint8 = 1
	// bLabelOutOfLine marks a label that begins code after the body.
	bLabelOutOfLine uint8 = 2
)

// asyncPreemption reports whether this process honours async-safe scopes:
// goregister registers async-safe ranges only on Go 1.26 and 1.27, whose
// runtime contract is verified (goregister's verifiedLayout).
var asyncPreemption = asyncPreemptionRelease(runtime.Version())

// asyncPreemptionRelease reports whether Go release version, as
// runtime.Version gives it, has the verified asynchronous preemption
// protocol: go1.26, go1.27 and their patch releases. Widen it with
// goregister's verifiedLayout.
func asyncPreemptionRelease(version string) bool {
	for _, family := range []string{"go1.26", "go1.27"} {
		if version == family {
			return true
		}
		patch, ok := strings.CutPrefix(version, family+".")
		if !ok || patch == "" {
			continue
		}
		digits := true
		for _, c := range patch {
			if c < '0' || c > '9' {
				digits = false
				break
			}
		}
		if digits {
			return true
		}
	}
	return false
}

// asyncClobberedRegister is the allocatable register asyncPreempt returns
// through on architecture, or -1.
func asyncClobberedRegister(architecture string) int8 {
	switch architecture {
	case "arm64":
		return 27
	case "loong64":
		return 30
	}
	return -1
}

// prepareAsyncSafe marks the blocks that lie wholly inside an async-safe
// scope of a ContextGoManaged function, and keeps the register asyncPreempt
// clobbers out of the allocation when a reachable one exists.
func (e *baselineEngine) prepareAsyncSafe() {
	if !asyncPreemption || e.f.Context != ContextGoManaged || len(e.scopes) < 2 {
		return
	}
	// Scopes follow their parents: inherit the mark in one pass.
	marked := false
	for i := 1; i < len(e.scopes); i++ {
		s := &e.scopes[i]
		if s.parent > 0 && e.scopes[s.parent].asyncSafe {
			s.asyncSafe = true
		}
		marked = marked || s.asyncSafe
	}
	if !marked {
		return
	}
	// A block is inside the innermost scope active at its first instruction
	// (the previous block's end) that it does not leave.
	active := int32(0)
	for b := range e.blocks {
		blk := &e.blocks[b]
		s := active
		active = blk.scopeEnd
		for s > 0 && e.scopes[s].position-1 < int32(blk.end) {
			s = e.scopes[s].parent
		}
		if s > 0 && e.scopes[s].asyncSafe {
			blk.async = true
			e.async = e.async || blk.reach
		}
	}
	if !e.async {
		return
	}
	if r := asyncClobberedRegister(e.target.architecture); r >= 0 && e.m.allocatable&regBit(r) != 0 {
		e.m.allocatable &^= regBit(r)
		gp := make([]int8, 0, len(e.m.calleeSavedGP))
		for _, x := range e.m.calleeSavedGP {
			if x != r {
				gp = append(gp, x)
			}
		}
		e.m.calleeSavedGP = gp
	}
}

// asyncClobbers is the register asyncPreempt clobbers in a function with
// async-safe blocks, which finish counts as written: a C entry saves and
// restores it, and the report lists it.
func (e *baselineEngine) asyncClobbers() uint64 {
	if !e.async {
		return 0
	}
	if r := asyncClobberedRegister(e.target.architecture); r >= 0 {
		return regBit(r)
	}
	return 0
}

// asyncStubs flags the labels of stubs, the code after the body, which
// must begin with one; otherwise the function gets no async-safe ranges.
func (e *baselineEngine) asyncStubs(stubs []bPhys) bool {
	if len(stubs) != 0 && stubs[0].k != pkLabel {
		return false
	}
	for i := range stubs {
		if stubs[i].k == pkLabel {
			stubs[i].sub = bLabelOutOfLine
		}
	}
	return true
}

// Per-record async-safe granularity.
const (
	asyncNone  uint8 = iota // no PC of the record is safe
	asyncStart              // only its first PC
	asyncWhole              // every PC
)

// asyncSafe adds u's async-safe ranges to info, after checking them.
func (u *baselineUnit) asyncSafe(info goUnwindInfo) (goUnwindInfo, error) {
	ranges := u.asyncSafeRanges()
	if len(ranges) == 0 {
		return info, nil
	}
	if err := checkAsyncSafeFrame(info, ranges); err != nil {
		return info, err
	}
	if err := u.checkAsyncSafeLayout(info.CodeBytes, ranges); err != nil {
		return info, err
	}
	info.AsyncSafe = ranges
	return info, nil
}

// asyncSafeRanges walks the unit's final records and returns the PC ranges
// at which the runtime may preempt it asynchronously, sorted and merged.
func (u *baselineUnit) asyncSafeRanges() []goregister.PCRange {
	phys, arch := u.phys, u.architecture
	pcs := make([]int, len(phys)+1)
	end := len(phys)
	for i, pc := 0, 0; i < len(phys); i++ {
		pcs[i] = pc
		if p := &phys[i]; end == len(phys) && p.k == pkLabel && p.sub&bLabelOutOfLine != 0 {
			end = i
		}
		pc += int(phys[i].sz)
		pcs[i+1] = pc
	}
	grain := make([]uint8, end)
	nblocks := uint64(u.facts.blocks)
	state, barrier, x87 := false, false, false
	for i := 0; i < end; i++ {
		p := &phys[i]
		if p.k == pkLabel {
			if p.imm < nblocks {
				state = p.sub&bLabelAsyncSafe != 0
			}
			x87 = false
			continue
		}
		safe := state
		switch p.k {
		case pkFrameEnter, pkFrameLeave, pkRet, pkTailCall, pkSequence, pkTable, pkJumpTable, pkData:
			safe = false
		case pkSymbol:
			if u.symbols[p.imm] == writeBarrierFlagSymbol {
				barrier = true
			}
		case pkOp:
			if arch == "386" && p.sub == i386X87 {
				// A C float result leaves ST(0) (Imm 1, after the call),
				// or a C float return value enters it (Imm 0, before the
				// return).
				safe = false
				x87 = x87 || p.c == 0
			}
		}
		if barrier {
			safe = false
			if p.k == pkMemory && p.sub == uint8(ir.OpStore64) {
				barrier = false
			}
		}
		if safe && !x87 && p.sz != 0 {
			grain[i] = asyncWhole
		}
	}
	switch arch {
	case "riscv64":
		if !u.asyncLiveness(grain, pcs, riscv64X31Effect) {
			return nil
		}
	case "386":
		if !u.asyncLiveness(grain, pcs, i386X87Effect) {
			return nil
		}
	case "ppc64le":
		for i, g := range grain {
			if g == asyncWhole && ppc64AsyncStartOnly(u.code[pcs[i]:pcs[i+1]]) {
				grain[i] = asyncStart
			}
		}
		u.asyncPPC64Liveness(grain, pcs)
	}
	quantum := 1
	switch arch {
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

// asyncEffect describes how record p (whose code is code) treats a register
// or state asyncPreempt does not restore: reads reports a use before any
// write in the record, kills a write that ends an earlier value, touches
// any use.
type asyncEffect func(p *bPhys, code []byte) (reads, kills, touches bool)

// asyncLiveness refines grain with the liveness of the state effect
// describes, which the encoders keep within straight-line code: a record
// into which it is live is unsafe, one that touches it is safe at its first
// PC only. It reports false, for no ranges, when the state is live into a
// label, which this local analysis does not follow.
func (u *baselineUnit) asyncLiveness(grain []uint8, pcs []int, effect asyncEffect) bool {
	live := false
	for i := len(grain) - 1; i >= 0; i-- {
		p := &u.phys[i]
		switch p.k {
		case pkLabel:
			if live {
				return false
			}
			continue
		case pkJump, pkRet, pkTailCall:
			// The successor is a label (checked there), or none.
			live = false
		case pkJumpTable, pkData:
			// Labels succeed a jump table, and its data is no code; the
			// record is unsafe whatever it uses.
			live = false
			continue
		}
		reads, kills, touches := effect(p, u.code[pcs[i]:pcs[i+1]])
		live = reads || live && !kills
		switch {
		case live:
			grain[i] = asyncNone
		case touches && grain[i] == asyncWhole:
			grain[i] = asyncStart
		}
	}
	return true
}

// riscv64X31Effect decodes a riscv64 record's instructions for X31, which
// asyncPreempt returns through: the call target and the encoders'
// temporary.
func riscv64X31Effect(_ *bPhys, code []byte) (reads, kills, touches bool) {
	for k := 0; k+4 <= len(code); k += 4 {
		w := uint32(code[k]) | uint32(code[k+1])<<8 | uint32(code[k+2])<<16 | uint32(code[k+3])<<24
		r, wr := riscv64UsesX31(w)
		if r && !kills {
			reads = true
		}
		kills = kills || wr
		touches = touches || r || wr
	}
	return reads, kills, touches
}

// riscv64UsesX31 reports whether uncompressed riscv64 instruction w reads
// or writes X31. Unknown encodings do both.
func riscv64UsesX31(w uint32) (reads, writes bool) {
	rd, rs1, rs2 := (w>>7)&31 == 31, (w>>15)&31 == 31, (w>>20)&31 == 31
	switch w & 0x7f {
	case 0x37, 0x17, 0x6f: // LUI, AUIPC, JAL
		return false, rd
	case 0x67, 0x03, 0x13, 0x1b, 0x73: // JALR, LOAD, OP-IMM, OP-IMM-32, SYSTEM
		return rs1, rd
	case 0x33, 0x3b, 0x2f: // OP, OP-32, AMO
		return rs1 || rs2, rd
	case 0x23, 0x63: // STORE, BRANCH
		return rs1 || rs2, false
	case 0x07, 0x27: // LOAD-FP, STORE-FP: an integer base
		return rs1, false
	case 0x53: // OP-FP
		switch w >> 27 {
		case 0x1c, 0x18, 0x14: // FMV.X.W and FCLASS, FCVT to an integer, compares
			return false, rd
		case 0x1e, 0x1a: // FMV.W.X, FCVT from an integer
			return rs1, false
		}
		return false, false
	case 0x43, 0x47, 0x4b, 0x4f: // fused multiply-adds
		return false, false
	case 0x0f: // MISC-MEM: FENCE (atomics' fences, PAUSE), FENCE.I, CBO: rs1 and rd only
		return rs1, rd
	}
	return true, true
}

// i386X87Effect follows the x87 stack between a C call and the record that
// takes its float result from ST(0).
func i386X87Effect(p *bPhys, _ []byte) (reads, kills, touches bool) {
	switch {
	case p.k == pkOp && p.sub == i386X87:
		return p.c == 1, p.c == 0, true
	case p.k == pkCall:
		return false, true, false
	}
	return false, false, false
}

// ppc64AsyncStartOnly reports whether a ppc64le record may write R0, CTR or
// LR, or use VSX or VMX registers, which asyncPreempt does not preserve
// (R0 must also read as zero in the runtime's Go code): it is safe at its
// first PC only, where R0 is zero and the rest dead. The decoding is
// conservative: any instruction with a zero RT, RS or BO field counts.
func ppc64AsyncStartOnly(code []byte) bool {
	for k := 0; k+4 <= len(code); k += 4 {
		w := uint32(code[k]) | uint32(code[k+1])<<8 | uint32(code[k+2])<<16 | uint32(code[k+3])<<24
		op := w >> 26
		switch {
		case (w>>21)&31 == 0:
			return true
		case op == 4 || op == 56 || op == 57 || op == 60 || op == 61:
			return true
		case (op == 16 || op == 18 || op == 19) && w&1 != 0: // a branch that links
			return true
		case op == 19 && (w>>1)&0x3ff == 528: // bcctr
			return true
		case op == 31 && ppc64VectorOrSPR((w>>1)&0x3ff):
			return true
		}
	}
	return false
}

// ppc64VectorOrSPR reports whether extended opcode xo of primary opcode 31
// is mtspr, mfspr, or a VSX or VMX load, store or move.
func ppc64VectorOrSPR(xo uint32) bool {
	switch xo {
	case 467, 339, // mtspr, mfspr
		6, 7, 38, 39, 71, 103, 135, 167, 199, 231, 359, 487, // VMX loads and stores
		12, 76, 140, 268, 269, 301, 332, 396, 397, 429, 524, 588, 652, 716, // VSX loads and stores
		780, 781, 812, 813, 844, 876, 908, 909, 940, 941, 972, 1004,
		51, 115, 179, 211, 243, 307, 403, 435: // VSX moves to and from GPRs
		return true
	}
	return false
}

// checkAsyncSafeFrame verifies that each async-safe range lies where the
// frame is fully open, as the unwinder of an injected call needs: pcsp
// exact and the return address where it looks. A failure is an internal
// error.
func checkAsyncSafeFrame(info goUnwindInfo, ranges []goregister.PCRange) error {
	return checkAsyncSafeFrameOf("baseline", info, ranges)
}

// checkAsyncSafeFrameOf is checkAsyncSafeFrame for the ranges pipeline
// (baseline or ssa) chose.
func checkAsyncSafeFrameOf(pipeline string, info goUnwindInfo, ranges []goregister.PCRange) error {
	for _, r := range ranges {
		for k, point := range info.SP {
			next := info.CodeBytes
			if k+1 < len(info.SP) {
				next = info.SP[k+1].PC
			}
			if next > r.Start && point.PC < r.End && point.Delta != info.FrameBytes {
				return fmt.Errorf("%s: async-safe range [%d,%d) overlaps SP delta %d at %d of a %d-byte frame: %w", pipeline, r.Start, r.End, point.Delta, point.PC, info.FrameBytes, ErrInvalidFunction)
			}
		}
	}
	return nil
}

func asyncRangeError(r goregister.PCRange, format string, args ...any) error {
	return fmt.Errorf("baseline: async-safe range [%d,%d) %s: %w", r.Start, r.End, fmt.Sprintf(format, args...), ErrInvalidFunction)
}

// checkAsyncSafeLayout verifies async-safe ranges against the records,
// independently of how asyncSafeRanges chose them: each lies after the
// prologue and before the code after the body, and outside frame entries
// and leaves, returns, tail calls, sequences, tables, jump tables and
// write-barrier fast paths. A failure is an internal error.
func (u *baselineUnit) checkAsyncSafeLayout(codeBytes int, ranges []goregister.PCRange) error {
	bad := asyncRangeError
	// The forbidden PCs: before the first safe block, from the first label
	// after the body on, and the excluded records.
	first, last := -1, codeBytes
	type span struct{ start, end int }
	var forbidden []span
	barrier := -1
	for i, pc := 0, 0; i < len(u.phys); i++ {
		p := &u.phys[i]
		end := pc + int(p.sz)
		switch p.k {
		case pkLabel:
			if first < 0 && p.sub&bLabelAsyncSafe != 0 {
				first = pc
			}
			if p.sub&bLabelOutOfLine != 0 && last == codeBytes {
				last = pc
			}
		case pkFrameEnter, pkFrameLeave, pkRet, pkTailCall, pkSequence, pkTable, pkJumpTable, pkData:
			forbidden = append(forbidden, span{pc, end})
		case pkSymbol:
			if u.symbols[p.imm] == writeBarrierFlagSymbol {
				barrier = pc
			}
		case pkMemory:
			if barrier >= 0 && p.sub == uint8(ir.OpStore64) {
				forbidden = append(forbidden, span{barrier, end})
				barrier = -1
			}
		}
		pc = end
	}
	if first < 0 {
		return bad(ranges[0], "in a function without async-safe blocks")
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
