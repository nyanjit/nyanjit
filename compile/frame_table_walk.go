package compile

import (
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetppc64 "github.com/nyanjit/nyanjit/backend/target/ppc64"
)

// Frame tables (Unit.FrameTable) come from the unit's final physical code,
// after layout: the baseline engine's records or the SSA pipeline's machine
// instructions, each at its final offset. Both are turned into frameSteps,
// which frameWalk runs through a per-target model of the frame operations:
// where in a FrameEnter, FrameLeave or tail call SP moves and the return
// address and frame pointer are stored, and where a spill slot lies.
//
// The rows describe the code in its order, as it runs:
//   - the entry state (CFA at SP plus the call's push on amd64 and 386);
//   - each SP move of the prologue, with the saves the frame operation made;
//   - the callee-saved stores after it, declared after each store on
//     amd64 and together after the last store elsewhere;
//   - the body state, from the end of the prologue on;
//   - in an epilogue, each SP rise, dropping the saves SP passes (a save
//     stays in force through its reload: slot and register agree);
//   - after a return or a tail call's jump, the body state again: stubs and
//     the code after an inline epilogue run with the frame open;
//   - the 386 OpLocalAddress dip (CALL pushes, POP pops), and Undefined from
//     the instruction of a Resume that makes the caller unreachable (its SP
//     move, or an earlier zeroing of an unsaved frame pointer or link
//     register) through its jump, and over a ppc64le BCL sequence that
//     keeps an unsaved LR in another register.

// frameStep is one instruction or record of a unit's code, as the frame walk
// sees it.
type frameStep struct {
	pc, size int
	kind     uint8
	// frame is the frame bytes of a FrameEnter, FrameLeave or tail call.
	frame int
	// form is the arm64 frame record (1), loong64's SP-only leaf frame (1)
	// or ppc64le's resource saves (1, 2 with VRSAVE).
	form uint8
	// reg and off are a save's DWARF register and its offset from SP.
	reg uint16
	off int
	seq *bSequence
}

const (
	fsOther uint8 = iota
	fsEnter
	fsLeave
	fsTail
	fsReturn
	fsSave
	fsSequence
	// fsLinkWindow: ppc64le's link register is in another register over
	// [pc+off, pc+frame) of the step (a BCL that takes the PC), which
	// matters only where LR is not saved.
	fsLinkWindow
)

// frameDwarf is a target's DWARF view of its frames.
type frameDwarf struct {
	arch       string
	sp, ra     uint16
	entryCFA   int // CFA - SP at entry
	raInMemory bool
	// backChain: ppc64le's ELFv2 frame, LR in the caller's frame at CFA+16.
	backChain bool
	// record: arm64's AAPCS64 frame record, which SSA units take for C
	// frames (the baseline engine marks each record).
	record bool
	// ppc sizes ppc64le's frame operations.
	ppc *targetppc64.Emitter
}

func newFrameDwarf(architecture string, o *compileOptions) (frameDwarf, error) {
	d := frameDwarf{arch: architecture}
	switch architecture {
	case "amd64":
		d.sp, d.ra, d.entryCFA, d.raInMemory = 7, 16, 8, true
	case "386":
		d.sp, d.ra, d.entryCFA, d.raInMemory = 4, 8, 4, true
	case "arm64":
		d.sp, d.ra = 31, 30
		d.record = arm64FrameRecord(*o)
	case "riscv64":
		d.sp, d.ra = 2, 1
	case "loong64":
		d.sp, d.ra = 3, 1
	case "ppc64le":
		d.sp, d.ra = 1, 65
		// The emitter's layout: the profile's (C's when the ABI has none),
		// without the back chain when Go-managed.
		profile, err := ppc64Profile(*o)
		if err != nil {
			profile, _ = abi.NewPPC64Profile("ppc64le", abi.C)
		}
		d.backChain = profile.Frame().BackChain && !o.ManagedCalls
		d.ppc = ppc64EmitterFor(o)
	default:
		return d, ErrUnsupported
	}
	return d, nil
}

// gp returns the DWARF number of general register r.
func (d *frameDwarf) gp(r int) uint16 {
	if d.arch == "amd64" {
		// RAX, RCX, RDX, RBX, RSP, RBP, RSI, RDI in encoding order are
		// DWARF 0, 2, 1, 3, 7, 6, 4, 5; R8-R15 keep their numbers.
		return [16]uint16{0, 2, 1, 3, 7, 6, 4, 5, 8, 9, 10, 11, 12, 13, 14, 15}[r&15]
	}
	return uint16(r)
}

// fp returns the DWARF number of floating-point register n: arm64 V8-V15
// (their low halves, D8-D15) at 64+n, the others' F registers at 32+n.
func (d *frameDwarf) fp(n int) uint16 {
	if d.arch == "arm64" {
		return uint16(64 + n)
	}
	return uint16(32 + n)
}

// ppc64le's vector registers (V20-V31 are callee-saved) and the
// callee-saved condition register fields CR2-CR4, which GCC and Clang
// describe all at the one saved CR word.
func ppcVectorDwarf(n int) uint16 { return uint16(77 + n) }

var ppcConditionDwarf = [3]uint16{70, 71, 72}

// frameWalk builds a frame table's rows.
type frameWalk struct {
	d     *frameDwarf
	rows  []FrameRow
	cfa   int
	saves []FrameSave
	// pending are the callee-saved stores of the prologue not yet declared.
	pending  []FrameSave
	prologue bool
	body     frameState
	err      error
}

type frameState struct {
	cfa   int
	saves []FrameSave
}

func newFrameWalk(d *frameDwarf) *frameWalk {
	w := &frameWalk{d: d, cfa: d.entryCFA, prologue: true}
	if d.raInMemory {
		w.saves = []FrameSave{{Register: d.ra, Offset: -d.entryCFA}}
	}
	return w
}

func (w *frameWalk) state() frameState { return frameState{w.cfa, slices.Clone(w.saves)} }

func (w *frameWalk) restore(s frameState) { w.cfa, w.saves = s.cfa, slices.Clone(s.saves) }

// save declares reg's caller value at CFA+off.
func (w *frameWalk) save(reg uint16, off int) {
	i, found := slices.BinarySearchFunc(w.saves, reg, func(s FrameSave, r uint16) int { return int(s.Register) - int(r) })
	if found {
		w.saves[i].Offset = off
		return
	}
	w.saves = slices.Insert(w.saves, i, FrameSave{Register: reg, Offset: off})
}

// setCFA sets CFA-SP to cfa; when SP rises, the saves it passes end.
func (w *frameWalk) setCFA(cfa int) {
	if cfa < w.cfa {
		w.saves = slices.DeleteFunc(w.saves, func(s FrameSave) bool { return s.Offset < -cfa })
	}
	w.cfa = cfa
}

// row records the current state from pc on.
func (w *frameWalk) row(pc int) {
	w.put(FrameRow{Offset: pc, CFARegister: w.d.sp, CFAOffset: w.cfa, Saved: slices.Clone(w.saves)})
}

func (w *frameWalk) undefined(pc int) { w.put(FrameRow{Offset: pc, Undefined: true}) }

func (w *frameWalk) put(r FrameRow) {
	n := len(w.rows)
	if n > 0 && w.rows[n-1].Offset == r.Offset {
		w.rows, n = w.rows[:n-1], n-1
	}
	if n > 0 && sameFrameRow(&w.rows[n-1], &r) {
		return
	}
	if n > 0 && r.Offset < w.rows[n-1].Offset && w.err == nil {
		w.err = fmt.Errorf("frame table: row at %d after one at %d: %w", r.Offset, w.rows[n-1].Offset, ErrInvalidFunction)
	}
	w.rows = append(w.rows, r)
}

func sameFrameRow(a, b *FrameRow) bool {
	return a.Undefined == b.Undefined && a.CFARegister == b.CFARegister && a.CFAOffset == b.CFAOffset && slices.Equal(a.Saved, b.Saved)
}

// endPrologue declares the pending callee-saved stores at pc and takes the
// body state.
func (w *frameWalk) endPrologue(pc int) {
	if !w.prologue {
		return
	}
	for _, s := range w.pending {
		w.save(s.Register, s.Offset)
	}
	w.pending, w.prologue = nil, false
	w.row(pc)
	w.body = w.state()
}

// run walks steps, which cover [0, codeBytes) in order.
func (w *frameWalk) run(steps []frameStep, codeBytes int) (FrameTable, error) {
	w.row(0)
	for i := range steps {
		s := &steps[i]
		if s.size == 0 && s.kind != fsSave {
			continue
		}
		switch {
		case s.kind == fsSave && w.prologue:
			if w.d.arch == "amd64" {
				// Windows x64 unwind codes need the end of each store
				// to unwind a partially executed prologue.
				w.save(s.reg, s.off-w.cfa)
				w.row(s.pc + s.size)
			} else {
				w.pending = append(w.pending, FrameSave{Register: s.reg, Offset: s.off - w.cfa})
			}
			continue
		case s.kind == fsEnter && w.prologue:
		default:
			w.endPrologue(s.pc)
		}
		end := s.pc + s.size
		switch s.kind {
		case fsEnter:
			w.enter(s)
		case fsLeave:
			w.leave(s.pc, end, s.frame, s.form)
		case fsTail:
			w.tail(s)
			w.restore(w.body)
			w.row(end)
		case fsReturn:
			w.restore(w.body)
			w.row(end)
		case fsSequence:
			w.sequence(s)
		case fsLinkWindow:
			if !w.saved(w.d.ra) {
				// A FrameSave cannot place LR in another register.
				keep := w.state()
				w.undefined(s.pc + s.off)
				w.restore(keep)
				w.row(s.pc + s.frame)
			}
		}
	}
	w.endPrologue(codeBytes)
	if w.err != nil {
		return FrameTable{}, w.err
	}
	for len(w.rows) > 1 && w.rows[len(w.rows)-1].Offset >= codeBytes {
		w.rows = w.rows[:len(w.rows)-1]
	}
	return FrameTable{CodeBytes: codeBytes, ReturnColumn: w.d.ra, Rows: w.rows}, nil
}

// enter applies FrameEnter step s.
func (w *frameWalk) enter(s *frameStep) {
	start, end, f := s.pc, s.pc+s.size, s.frame
	d := w.d
	switch d.arch {
	case "amd64":
		// Probes with RSP unchanged, then SUB RSP.
		w.setCFA(f + 8)
		w.row(end)
	case "386":
		// PUSH EBX, ESI, EDI, EBP (those of a saved-set form), the probes,
		// then SUB ESP (none when the pushes are the frame).
		k := 0
		for i, r := range [4]uint16{3, 6, 7, 5} {
			if s.form&i386SavedForm != 0 && s.form&(1<<i) == 0 {
				continue
			}
			k++
			w.setCFA(w.cfa + 4)
			w.save(r, -w.cfa)
			w.row(start + k)
		}
		w.setCFA(f + 4)
		w.row(end)
	case "arm64":
		if s.form != 0 {
			w.arm64RecordEnter(start, end, f)
			return
		}
		// Go's layout: LR at 0(SP), FP below SP at -8(SP).
		if f <= 240 {
			w.setCFA(f)
			w.save(30, -f)
			w.row(start + 4)
			w.save(29, -f-8)
			w.row(start + 8)
			return
		}
		// Built in X17; SP moves once, before the last instruction.
		w.setCFA(f)
		w.save(29, -f-8)
		w.save(30, -f)
		w.row(end - 4)
	case "riscv64", "loong64":
		if s.form != 0 {
			// loong64's leaf frame keeps RA in R1: SP-only steps.
			for k, rest := 1, f; rest > 0; k++ {
				w.setCFA(w.cfa + min(rest, 2032))
				rest -= 2032
				w.row(start + 4*k)
			}
			return
		}
		// RA stored below SP, then SP moves once, last.
		w.setCFA(f)
		w.save(d.ra, -f)
		w.row(end)
	case "ppc64le":
		at := start + d.ppc.Size(machine.Instruction{Op: machine.OpFrameEnter, Imm: uint64(f)})
		// SP moves (STDU, STDUX, or ADDI or ADD in Go's layout) just
		// before the TOC save that ends the operation. With the back
		// chain LR is in the caller's frame; in Go's layout at 0(SP).
		w.setCFA(f)
		if d.backChain {
			w.save(65, 16)
		} else {
			w.save(65, -f)
		}
		w.row(at - 4)
		if s.form != 0 {
			// CR2-CR4 and V20-V31 at the frame's top (VRSAVE, below them,
			// is not described), declared with the callee-saved stores.
			for _, r := range ppcConditionDwarf {
				w.pending = append(w.pending, FrameSave{Register: r, Offset: -8 * ppc64ManagedWords})
			}
			for k := range 12 {
				w.pending = append(w.pending, FrameSave{Register: ppcVectorDwarf(20 + k), Offset: -16 * (12 - k)})
			}
		}
	}
}

// arm64RecordEnter: up to 496 bytes STP pre-indexed; up to 4096 SUB steps
// then STP; above, built in X17 with probes, then ADD SP, X17, STP and MOV.
func (w *frameWalk) arm64RecordEnter(start, end, f int) {
	switch {
	case f <= 496:
		w.setCFA(f)
		w.save(29, -f)
		w.save(30, 8-f)
		w.row(start + 4)
		return
	case f <= 4096:
		pc := start
		for rest := f; rest > 0; rest -= 4080 {
			pc += 4
			w.setCFA(w.cfa + min(rest, 4080))
			w.row(pc)
		}
		w.save(29, -f)
		w.save(30, 8-f)
		w.row(pc + 4)
		return
	}
	w.setCFA(f)
	w.row(end - 8)
	w.save(29, -f)
	w.save(30, 8-f)
	w.row(end - 4)
}

// leave applies the FrameLeave of frame bytes that spans [start, end).
func (w *frameWalk) leave(start, end, f int, form uint8) {
	d := w.d
	switch d.arch {
	case "amd64":
		w.setCFA(8)
		w.row(start + 7)
	case "386":
		n := i386SavedPushes(form)
		pc := start + i386AdjustSize(f, form)
		w.setCFA(4 + 4*n)
		w.row(pc)
		for range n {
			pc++
			w.setCFA(w.cfa - 4)
			w.row(pc)
		}
	case "arm64":
		pc := start + 4 // LDP, or LDUR of FP
		if form != 0 {
			if f <= 496 {
				w.setCFA(0)
				w.row(pc)
				return
			}
		} else {
			pc += 4 // LDR of LR
			if f <= 240 {
				w.setCFA(0)
				w.row(pc)
				return
			}
		}
		w.steps(pc, f, 4080)
	case "riscv64":
		w.steps(start+4, f, 2032)
	case "loong64":
		if form != 0 {
			w.steps(start, f, 2032)
		} else {
			w.steps(start+4, f, 2032)
		}
	case "ppc64le":
		// Restores, then the leave, whose last instruction moves SP.
		w.setCFA(0)
		w.row(end)
	}
}

// steps raises SP by f in steps of at most step bytes, one instruction each
// from pc on.
func (w *frameWalk) steps(pc, f, step int) {
	for rest := f; rest > 0; rest -= step {
		pc += 4
		w.setCFA(w.cfa - min(rest, step))
		w.row(pc)
	}
}

// tail applies a tail call: copies (386), restores (ppc64le), the leave,
// then the jump.
func (w *frameWalk) tail(s *frameStep) {
	if s.frame == 0 {
		return
	}
	start, end, f := s.pc, s.pc+s.size, s.frame
	switch w.d.arch {
	case "amd64":
		w.leave(start, end, f, 0)
	case "386":
		// The argument copies, the leave, then JMP EAX.
		w.leave(end-2-i386AdjustSize(f, s.form)-i386SavedPushes(s.form), end-2, f, s.form)
	case "arm64", "riscv64", "loong64":
		w.leave(start, end-4, f, s.form)
	case "ppc64le":
		// MTCTR and BCTR follow the leave.
		w.leave(start, end-8, f, 0)
	}
}

// i386AdjustSize is the size of the 386 frame's ESP adjustment.
func i386AdjustSize(f int, form uint8) int {
	rest := f - 4*i386SavedPushes(form)
	if rest == 0 && form&i386SavedForm != 0 {
		return 0
	}
	if v := int32(rest); v >= -128 && v <= 127 {
		return 3
	}
	return 6
}

// sequence applies a checkpoint sequence: the 386 OpLocalAddress dip, and a
// Resume's Undefined range.
func (w *frameWalk) sequence(s *frameStep) {
	seq := s.seq
	set := -1
	for k, ins := range seq.ins {
		if ins.Op == machine.OpSetStackPointer {
			set = k
		}
	}
	if w.d.arch == "386" {
		for k, ins := range seq.ins {
			if ins.Op == machine.OpLocalAddress {
				at := s.pc + int(seq.at[k])
				w.setCFA(w.cfa + 4) // CALL pushes
				w.row(at + 5)
				w.cfa -= 4 // POP
				w.row(at + 6)
			}
		}
	}
	if set < 0 {
		return
	}
	// Undefined from the first instruction that loses the caller: a
	// zeroed frame pointer or link register the frame did not save, or the
	// SP move; through the jump.
	from := set
	for k := set - 1; k >= 0 && seq.ins[k].Op == machine.OpConst; k-- {
		if r := seq.ins[k].A; r < 64 && !w.saved(w.d.gp(int(r))) && (w.d.gp(int(r)) == w.d.ra || w.d.arch == "arm64" && r == 29) {
			from = k
		}
	}
	jump := set + 1
	for jump < len(seq.ins) && seq.ins[jump].Op != machine.OpJumpRegister {
		jump++
	}
	end := s.pc + s.size
	if jump < len(seq.ins) {
		end = s.pc + w.endOf(seq, jump, s.size)
	}
	keep := w.state()
	w.undefined(s.pc + w.endOf(seq, from, s.size))
	w.restore(keep)
	w.row(end)
}

// endOf returns the offset of the end of instruction k of seq.
func (w *frameWalk) endOf(seq *bSequence, k, size int) int {
	if k+1 < len(seq.at) {
		return int(seq.at[k+1])
	}
	return size
}

func (w *frameWalk) saved(reg uint16) bool {
	for _, s := range w.saves {
		if s.Register == reg {
			return true
		}
	}
	return false
}

// frameTable builds a baseline unit's frame table.
func (u *baselineUnit) frameTable() (FrameTable, error) {
	o := u.options
	f := &u.facts
	if o.Stack != abi.StackPlatform && f.saved != 0 {
		// The callee-saved registers wait in the workspace, which no CFA
		// offset locates.
		return FrameTable{}, unsupportedf("a frame table for callee-saved registers saved in a workspace")
	}
	d, err := newFrameDwarf(u.architecture, o)
	if err != nil {
		return FrameTable{}, err
	}
	slot := func(s uint64) int {
		switch u.architecture {
		case "amd64":
			return 8 * (int(s) + u.m.goHomes)
		case "ppc64le":
			return ppc64SpillOffset + 8*int(s)
		}
		return 8 * (int(s) + 1 + u.m.goHomes)
	}
	reg := func(r int8) uint16 {
		if r >= fpBase {
			return d.fp(int(r - fpBase))
		}
		return d.gp(int(r))
	}
	isSave := func(r int8, s uint64) bool {
		return f.saved&regBit(r) != 0 && s >= f.saveBase && s < f.saveBase+64
	}
	steps := make([]frameStep, 0, len(u.phys))
	pc := 0
	for i := range u.phys {
		p := &u.phys[i]
		st := frameStep{pc: pc, size: int(p.sz), frame: int(p.imm)}
		switch p.k {
		case pkFrameEnter:
			st.kind, st.form = fsEnter, p.sub
		case pkFrameLeave:
			st.kind, st.form = fsLeave, p.sub
		case pkTailCall:
			st.kind, st.form = fsTail, p.sub
			// Direct tails carry a symbol reference. Any leave is separate.
			if u.architecture == "arm64" && p.sub == arm64DirectTail {
				st.frame = 0
			}
		case pkRet:
			st.kind = fsReturn
		case pkSpill:
			// 386 marks its callee-saved stores (sz 0): the frame's pushes
			// save them.
			if p.sz != 0 && p.w != 128 && isSave(p.a, p.imm) {
				st.kind, st.reg, st.off = fsSave, reg(p.a), slot(p.imm)
			}
		case pkSpillPair:
			if isSave(p.a, p.imm) {
				// One STP stores both.
				steps = append(steps, frameStep{pc: pc, kind: fsSave, reg: reg(p.a), off: slot(p.imm)})
				st.kind, st.reg, st.off = fsSave, reg(p.b), slot(p.imm+1)
			}
		case pkSequence:
			st.kind, st.seq = fsSequence, &u.sequences[p.imm]
		case pkTable:
			if u.architecture == "ppc64le" {
				// Without a frame, ppc64TableAddress keeps LR in R11 (or
				// R0) from its BCL to its MTLR.
				st.kind, st.off, st.frame = fsLinkWindow, 8, 24
			}
		case pkJumpTable:
			if u.architecture == "ppc64le" {
				// As for the SSA pipeline's OpJumpTable: LR is in R12
				// from the BCL to the MTLR.
				k := ppcJumpTableWords(len(jumpTableLabels(u.sequences, p)))
				st.kind, st.off, st.frame = fsLinkWindow, 4*(k+4), 4*(k+6)
			}
		}
		steps = append(steps, st)
		pc += int(p.sz)
	}
	return newFrameWalk(&d).run(steps, pc)
}

// ppcJumpTableWords is the number of instructions of the count's constant
// that begins ppc64le's OpJumpTable of n entries: LI, or LIS and ORI.
func ppcJumpTableWords(n int) int {
	if n-1 > 32767 {
		return 2
	}
	return 1
}

// ssaFrameTable builds an SSA-pipeline unit's frame table.
func (u *Unit) ssaFrameTable() (FrameTable, error) {
	o := &u.options
	architecture := targetArchitecture(*o)
	d, err := newFrameDwarf(architecture, o)
	if err != nil {
		return FrameTable{}, err
	}
	u.finishLiterals()
	code := &u.physical.code
	n := code.count()
	codeBytes := u.physical.codeBytes
	for n > 0 && code.opAt(n-1) == machine.OpLiteralData {
		n--
		codeBytes = code.pcAt(n)
	}
	var homes int
	switch architecture {
	case "amd64":
		if (o.ABI == abi.Go || o.ManagedCalls) && o.Stack == abi.StackPlatform {
			homes = 7
		}
	case "arm64":
		homes = 1 + arm64Homes(*o)
	case "riscv64":
		homes = 1 + riscv64GoHomes(*o)
	case "loong64":
		homes = 1 + loong64GoHomes(*o)
	}
	area := 0
	slot := func(s int) int {
		switch architecture {
		case "386":
			return area + 4*s
		case "ppc64le":
			return ppc64SpillOffset + 8*s
		}
		return 8 * (s + homes)
	}
	vector := func(r backend.Register) int {
		if backend.IsVectorRegister(r) {
			return int(backend.VectorNumber(r))
		}
		return int(r)
	}
	steps := make([]frameStep, 0, n+8)
	prologue := true
	for k := range n {
		ins := code.at(k)
		pc := code.pcAt(k)
		size := codeBytes - pc
		if k+1 < code.count() {
			size = code.pcAt(k+1) - pc
		}
		st := frameStep{pc: pc, size: size, frame: int(ins.Imm)}
		switch ins.Op {
		case machine.OpFrameEnter:
			st.kind, area = fsEnter, ins.CallAreaBytes
			if d.record {
				st.form = 1
			}
		case machine.OpFrameLeave:
			st.kind = fsLeave
			if d.record {
				st.form = 1
			}
		case machine.OpTailCall:
			st.kind = fsTail
			if d.record {
				st.form = 1
			}
		case machine.OpReturn:
			st.kind = fsReturn
		case machine.OpLiteralLoad, machine.OpLiteralAddress, machine.OpJumpTable:
			if architecture == "ppc64le" {
				// MFLR R12, BCL, MFLR, ..., MTLR R12: LR is in R12 from
				// the BCL to the MTLR (backend/target/ppc64).
				st.kind, st.off, st.frame = fsLinkWindow, 8, 24
				switch ins.Op {
				case machine.OpLiteralAddress:
					st.frame = 16
				case machine.OpJumpTable:
					k := ppcJumpTableWords(len(ins.Table))
					st.off, st.frame = 4*(k+4), 4*(k+6)
				}
			}
		case machine.OpSpill:
			if prologue {
				st.kind, st.reg, st.off = fsSave, d.gp(int(ins.A)), slot(ins.Slot)
			}
		case machine.OpSaveCFloat:
			if prologue {
				st.kind, st.reg, st.off = fsSave, d.fp(vector(ins.A)), slot(ins.Slot)
			}
		case machine.OpSaveCVector:
			if prologue && architecture == "ppc64le" {
				st.kind, st.reg, st.off = fsSave, ppcVectorDwarf(vector(ins.A)), slot(ins.Slot)
			}
		case machine.OpSaveCondition:
			if prologue && architecture == "ppc64le" {
				for _, r := range ppcConditionDwarf[:2] {
					steps = append(steps, frameStep{pc: pc, kind: fsSave, reg: r, off: slot(ins.Slot)})
				}
				st.kind, st.reg, st.off = fsSave, ppcConditionDwarf[2], slot(ins.Slot)
			}
		}
		if size != 0 && st.kind != fsSave && st.kind != fsEnter {
			prologue = false
		}
		if st.kind == fsSave && o.Stack != abi.StackPlatform {
			return FrameTable{}, unsupportedf("a frame table for callee-saved registers saved in a workspace")
		}
		steps = append(steps, st)
	}
	return newFrameWalk(&d).run(steps, codeBytes)
}
