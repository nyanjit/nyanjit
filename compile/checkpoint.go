package compile

import (
	"fmt"
	"math/bits"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/sequence"
	targetamd64 "github.com/nyanjit/nyanjit/backend/target/amd64"
	targetarm64 "github.com/nyanjit/nyanjit/backend/target/arm64"
	target386 "github.com/nyanjit/nyanjit/backend/target/i386"
	targetloong64 "github.com/nyanjit/nyanjit/backend/target/loong64"
	targetppc64 "github.com/nyanjit/nyanjit/backend/target/ppc64"
	targetriscv64 "github.com/nyanjit/nyanjit/backend/target/riscv64"
	"github.com/nyanjit/nyanjit/ir"
)

// Checkpoints (ir.OpCheckpoint, ir.OpCheckpointStart and ir.TermResume,
// docs/ir.md §4.9) are lowered by the baseline engine only, at both tiers,
// in C-ABI functions of ContextForeign or ContextExternal with a platform
// stack. Each one becomes one physical record (pkSequence) that holds a
// backend/sequence sequence, with its operands in registers that satisfy the
// sequence's contract.
//
// A function with an OpCheckpoint (e.checkpoints):
//   - saves every callee-saved register of the C convention in its prologue
//     and restores them all in its epilogues: a Resume reaches the landing
//     without restoring the registers that the frames it skips saved;
//   - pins nothing: no Var, loop pin, FP or vector constant lives in a
//     register across the function;
//   - has a frame, with the frame record on arm64 (the landing sets X29 to
//     SP);
//   - treats each OpCheckpoint as a call that clobbers every register: values
//     live across it wait in frame slots and dirty Var parts in their homes;
//   - never reuses a spill slot for another value, nor lends a value a Var's
//     home, so the slots the code after a landing reads still hold what they
//     held at the OpCheckpoint.
//
// The SSA pipeline does not lower them, nor frame values
// (frame_values.go): a program with either never takes it, and its entry
// points refuse one as a safety net.

// isCheckpoint reports whether o is a checkpoint operation.
func isCheckpoint(o ir.Opcode) bool { return o == ir.OpCheckpoint || o == ir.OpCheckpointStart }

// checkpointUnsupported is the SSA pipeline's refusal of a checkpoint.
func checkpointUnsupported(what string) error {
	return unsupportedf("%s is lowered only by the baseline engine", what)
}

// checkpointCode returns checkpointUnsupported for the first checkpoint,
// frame value (frame_values.go) or faulting access (fault_access.go) in
// code or the steps, or nil.
func checkpointCode(code []ir.Instruction, steps []ir.ControlStep) error {
	for i := range code {
		// OpCheckpoint, OpCheckpointStart, OpReturnAddress and
		// OpFrameAddress are consecutive.
		if o := code[i].Op; o >= ir.OpCheckpoint && o <= ir.OpFrameAddress || o == ir.OpFaultAddress {
			return checkpointUnsupported(o.String())
		}
	}
	for i := range steps {
		if s := &steps[i]; !s.IsLabel && s.Term >= ir.TermResume {
			return checkpointStepUnsupported(s.Term)
		}
	}
	return nil
}

// checkpointStepUnsupported is checkpointUnsupported for a TermResume or a
// TermAccess.
func checkpointStepUnsupported(term ir.ControlTerm) error {
	if term == ir.TermAccess {
		return checkpointUnsupported("TermAccess")
	}
	return checkpointUnsupported("TermResume")
}

// programCheckpoints is checkpointCode for a whole program.
func programCheckpoints(p *ir.Program) error {
	var steps []ir.ControlStep
	if p.Control != nil {
		steps = p.Control.Steps
	}
	return checkpointCode(p.Instructions, steps)
}

// checkCheckpoints applies the checkpoints' context rule (docs/ir.md §4.9),
// which OpFrameAddress shares (§4.10): the C ABI, ContextForeign or
// ContextExternal, and a platform stack.
func (e *baselineEngine) checkCheckpoints() error {
	if !e.checkpointOps && !e.frameAddress {
		return nil
	}
	o := &e.options
	if o.ABI != abi.C || e.f.Context != ContextForeign && e.f.Context != ContextExternal || o.ManagedCalls ||
		o.Stack != abi.StackPlatform || o.StackPointer != abi.StackPointerReserved {
		if !e.checkpointOps {
			return unsupportedf("FrameAddress needs a C-ABI function of ContextForeign or ContextExternal with a platform stack, since goroutine stacks move")
		}
		return unsupportedf("checkpoints need a C-ABI function of ContextForeign or ContextExternal with a platform stack")
	}
	return nil
}

// checkpointWidth checks that the operands of checkpoint operation o at
// value id (-1 for a TermResume), of bits, have the target's pointer
// width, as frameValue checks frame values: ErrBackendLimit otherwise.
func (e *baselineEngine) checkpointWidth(id int, o ir.Opcode, bits uint8) error {
	if want := architecturePointerBits(e.target.architecture); bits != want {
		if id < 0 {
			return fmt.Errorf("TermResume record has %d bits on %s, whose pointers have %d: %w", bits, e.target.architecture, want, ErrBackendLimit)
		}
		return fmt.Errorf("%v at value %d has %d-bit operands on %s, whose pointers have %d: %w", o, id, bits, e.target.architecture, want, ErrBackendLimit)
	}
	return nil
}

// bSequence is the code of one pkSequence record: its instructions, whose
// jumps take positions relative to the record, and each one's offset in it.
// A pkJumpTable record's is its one OpJumpTable, whose Table holds labels
// (switchTable), and no offsets.
type bSequence struct {
	ins []machine.Instruction
	at  []int32
}

// checkpointSaved returns the callee-saved registers of the target's C
// convention that its model does not list (its saved mask lists those the
// engine allocates): a checkpointing function saves them too. X29 on arm64
// is the frame record's.
func checkpointSaved(architecture string) uint64 {
	var regs []int8
	switch architecture {
	case "arm64":
		regs = []int8{28}
	case "amd64":
		regs = []int8{5} // RBP
	case "riscv64":
		regs = []int8{8, 9, 27} // s0, s1, s11
	case "loong64":
		regs = []int8{22} // fp
	case "ppc64le":
		regs = []int8{29, 30, 31}
	}
	m := uint64(0)
	for _, r := range regs {
		m |= regBit(r)
	}
	return m
}

// sequenceTarget returns the target's sequence.Target, with sizes from the
// engine's own encoder configuration (CPU profile included).
func (e *baselineEngine) sequenceTarget() sequence.Target {
	if e.seqReady {
		return e.seqTarget
	}
	stack, homes := e.options.Stack, e.m.goHomes
	var t sequence.Target
	switch e.target.architecture {
	case "arm64":
		t = targetarm64.Sequences()
		if !e.emit.armCPUReady {
			e.emit.bindARM64CPU(e)
		}
		cpu := e.emit.armCPU
		t.Size = func(ins machine.Instruction) int { return targetarm64.PhysicalSizeWithCPU(ins, stack, cpu, homes) }
	case "amd64":
		t = targetamd64.Sequences()
		cpu := e.emit.amd64.features(e).cpu
		t.Size = func(ins machine.Instruction) int { return targetamd64.PhysicalSizeWithCPU(ins, stack, cpu, homes) }
	case "386":
		t = target386.Sequences()
		t.Size = func(ins machine.Instruction) int { return target386.PhysicalSize(ins, stack, homes) }
	case "riscv64":
		t = targetriscv64.Sequences()
		cpu := rvState(e).profile
		t.Size = func(ins machine.Instruction) int { return targetriscv64.PhysicalSizeWithCPU(ins, stack, cpu, homes) }
	case "loong64":
		t = targetloong64.Sequences()
		t.Size = func(ins machine.Instruction) int { return targetloong64.PhysicalSize(ins, stack, homes) }
	case "ppc64le":
		t = targetppc64.Sequences()
		t.Size = e.ppc64Emitter().Size
	}
	e.seqTarget, e.seqReady = t, true
	return t
}

// sequenceRegisters returns n general registers that the sequences take
// operands in: allocatable, and none of those the sequences clobber.
func (e *baselineEngine) sequenceRegisters(t sequence.Target, n int) ([4]int8, error) {
	reserved := regBit(int8(t.Scratch[0])) | regBit(int8(t.Scratch[1])) | regBit(int8(t.Result))
	for _, r := range []backend.Register{t.FramePointer, t.LinkRegister} {
		if r != backend.NoRegister {
			reserved |= regBit(int8(r))
		}
	}
	if len(t.Arguments) > 0 {
		reserved |= regBit(int8(t.Arguments[0]))
	}
	var regs [4]int8
	m := e.m.allocatable & bankMaskGP &^ reserved &^ e.alloc.pinned
	for k := range n {
		if m == 0 {
			return regs, fmt.Errorf("baseline: no register for a checkpoint operand: %w", ErrBackendLimit)
		}
		regs[k] = int8(bits.TrailingZeros64(m))
		m &= m - 1
	}
	return regs, nil
}

// sequenceClobbers returns the allocatable registers sequence code for t
// writes besides its operands: the Scratch registers, Result and
// Arguments[0].
func (e *baselineEngine) sequenceClobbers(t sequence.Target) uint64 {
	m := regBit(int8(t.Scratch[0])) | regBit(int8(t.Scratch[1])) | regBit(int8(t.Result))
	if len(t.Arguments) > 0 {
		m |= regBit(int8(t.Arguments[0]))
	}
	return m
}

// putSequence appends the pkSequence record of instructions, laid out with
// t's sizes.
func (e *baselineEngine) putSequence(t sequence.Target, instructions []machine.Instruction, err error) error {
	if err != nil {
		return fmt.Errorf("baseline: checkpoint sequence: %w: %w", ErrBackendLimit, err)
	}
	s := bSequence{ins: instructions, at: make([]int32, len(instructions))}
	size := 0
	for k, ins := range instructions {
		s.at[k] = int32(size)
		// Zero is a size: a compare that the next branch encodes
		// (riscv64, loong64).
		size += t.Size(ins)
	}
	if size > 255 {
		return fmt.Errorf("baseline: a checkpoint sequence of %d bytes: %w", size, ErrBackendLimit)
	}
	e.seqs = append(e.seqs, s)
	e.put(bPhys{k: pkSequence, imm: uint64(len(e.seqs) - 1), sz: uint8(size)})
	return nil
}

// placeOperands moves values vs to registers regs.
func (e *baselineEngine) placeOperands(vs []uint32, regs []int8) {
	for k, v := range vs {
		e.addMove(int16(regs[k]), v)
		e.alloc.used |= regBit(regs[k])
	}
	e.resolveMoves()
}

// lowerCheckpoint lowers OpCheckpoint record i (r): a call that clobbers
// every register, whose code is the Checkpoint sequence and whose result,
// 0 or the Resume's value, arrives in the sequence's Result register.
func (e *baselineEngine) lowerCheckpoint(i uint32, r *bRec) error {
	a := &e.alloc
	k := 3 * int(i-e.blocks[a.block].first)
	t := e.sequenceTarget()
	regs, err := e.sequenceRegisters(t, 2)
	if err != nil {
		return err
	}
	liveAfter := func(v uint32) bool {
		switch v {
		case r.a:
			return a.nu[k] != noValue
		case r.b:
			return a.nu[k+1] != noValue
		}
		return a.vs[v].next != noValue
	}
	// Dirty Var parts go to their homes, and every value live after the
	// checkpoint to a slot of its own: the landing finds no register.
	for _, list := range [2][]int32{a.touched, a.cached} {
		for _, p := range list {
			if a.varDirty[p] {
				e.writeBack(p)
			}
		}
	}
	for m := e.m.allocatable; m != 0; m &= m - 1 {
		reg := int8(trailingZeros(m))
		if v := a.regVal[reg]; v != noValue && liveAfter(v) {
			e.evict(reg)
		}
	}
	e.placeOperands([]uint32{r.a, r.b}, regs[:2])
	if r.b != r.a {
		e.advance(r.b, a.nu[k+1])
	}
	e.advance(r.a, a.nu[k])
	for reg := range a.regVal {
		if a.regVal[reg] != noValue {
			e.unbind(int8(reg))
		}
	}
	seq, err := sequence.Checkpoint(t, backend.Register(regs[0]), backend.Register(regs[1]))
	if err := e.putSequence(t, seq, err); err != nil {
		return err
	}
	if e.options.Harden {
		// The landing is reached by a Resume's indirect jump.
		e.put(bPhys{k: pkBarrier})
	}
	all := e.m.allocatable | e.sequenceClobbers(t)
	a.used |= all
	a.callers |= all
	a.hasCall, a.flags = true, true
	a.cmp, a.cmpBlock, a.fcmp, a.fcmpBlock = -1, -1, -1, -1
	if a.vs[i].next != noValue {
		res := int8(t.Result)
		bank := bankGP
		if r.fl&rfDefFP != 0 {
			bank = bankFP
		}
		if bank == bankGP && e.m.allocatable&regBit(res) != 0 {
			e.bind(i, res)
		} else {
			dst := e.def(i, bank, regBit(res))
			e.put(bPhys{k: pkMove, w: r.bits, a: dst, b: res})
		}
		e.defined(i)
	}
	return nil
}

// lowerCheckpointStart lowers OpCheckpointStart record i (r): its code is
// the CheckpointStart sequence, which writes the Scratch registers, Result,
// Arguments[0] and the flags.
func (e *baselineEngine) lowerCheckpointStart(i uint32, r *bRec) error {
	a := &e.alloc
	t := e.sequenceTarget()
	regs, err := e.sequenceRegisters(t, 4)
	if err != nil {
		return err
	}
	args := e.args[r.x : r.x+uint32(r.n)]
	liveAfter := func(v uint32) bool {
		for j, x := range args {
			if x == v {
				return a.argNu[int(r.x)+j] != noValue
			}
		}
		return a.vs[v].next != noValue
	}
	over := e.sequenceClobbers(t)
	for _, reg := range regs {
		over |= regBit(reg)
	}
	for m := ^a.free & e.m.allocatable & over; m != 0; m &= m - 1 {
		reg := int8(trailingZeros(m))
		if v := a.regVal[reg]; v != noValue && liveAfter(v) {
			e.evict(reg)
		}
	}
	e.placeOperands(args, regs[:4])
	seq, err := sequence.CheckpointStart(t, backend.Register(regs[0]), backend.Register(regs[1]), backend.Register(regs[2]), backend.Register(regs[3]))
	if err := e.putSequence(t, seq, err); err != nil {
		return err
	}
	for m := over; m != 0; m &= m - 1 {
		if reg := int8(trailingZeros(m)); a.regVal[reg] != noValue {
			e.unbind(reg)
		}
	}
	a.used |= over
	a.flags = true
	a.cmp, a.cmpBlock, a.fcmp, a.fcmpBlock = -1, -1, -1, -1
	for j, v := range args {
		dup := false
		for q := 0; q < j; q++ {
			dup = dup || args[q] == v
		}
		if !dup {
			e.advance(v, a.argNu[int(r.x)+j])
		}
	}
	return nil
}

// resume lowers block blk's TermResume: its operands in contract registers,
// then the Resume sequence, which never falls through.
func (e *baselineEngine) resume(blk *bBlock) error {
	t := e.sequenceTarget()
	regs, err := e.sequenceRegisters(t, 3)
	if err != nil {
		return err
	}
	e.placeOperands(e.args[blk.argStart:blk.argStart+blk.nArgs], regs[:3])
	seq, err := sequence.Resume(t, backend.Register(regs[0]), backend.Register(regs[1]), backend.Register(regs[2]))
	if err := e.putSequence(t, seq, err); err != nil {
		return err
	}
	a := &e.alloc
	a.used |= e.sequenceClobbers(t)
	a.flags = true
	return nil
}

// encodeSequence encodes pkSequence record p at pc through a, rebasing its
// jumps to pc, and checks its size.
func encodeSequence(seqs []bSequence, a machine.Assembler, p *bPhys, pc int) error {
	if p.imm >= uint64(len(seqs)) {
		return fmt.Errorf("baseline: sequence %d: %w", p.imm, ErrInvalidFunction)
	}
	s := &seqs[p.imm]
	before := a.AssembledSize()
	for k, ins := range s.ins {
		if ins.Op == machine.OpJump || ins.Op == machine.OpJumpIf {
			ins.Imm += uint64(pc)
		}
		a.SetPC(pc + int(s.at[k]))
		if err := machine.Visit(ins, a); err != nil {
			return err
		}
	}
	if checked, ok := a.(interface{ Err() error }); ok {
		if err := checked.Err(); err != nil {
			return err
		}
	}
	if n := a.AssembledSize() - before; n != int(p.sz) {
		return fmt.Errorf("baseline: a checkpoint sequence encoded %d bytes, sized %d: %w", n, p.sz, ErrInvalidFunction)
	}
	return nil
}

// programHasCheckpoints reports whether p has a checkpoint operation, a
// TermResume, a frame value or a faulting access, which only the engine
// lowers.
func programHasCheckpoints(p *ir.Program) bool { return programCheckpoints(p) != nil }

// programInputCheckpoints is programHasCheckpoints for a program not yet
// validated: a Program as written, or a SealedProgram.
func programInputCheckpoints(program ir.Input) bool {
	switch p := program.(type) {
	case *ir.Program:
		return p != nil && programHasCheckpoints(p)
	case *ir.SealedProgram:
		if p == nil {
			return false
		}
		var view ir.Program
		sealedView(p, &view)
		return programHasCheckpoints(&view)
	}
	return false
}
