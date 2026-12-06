// Package sequence builds the machine instruction sequences that NyanJIT's
// checkpoints share across targets: Checkpoint fills a resume record that a
// later Resume returns to, CheckpointStart fills one that a later Resume
// starts on a fresh stack, and Resume transfers control to a record. Each
// target describes what the sequences need to know with a Target, which its
// package returns from Sequences.
//
// A resume record is RecordWords native words: the scrambled resume PC, the
// scrambled stack pointer and a check word. Words are 64 bits, or 32 on 386,
// and every operation acts at that width. With key the per-process secret
// and W the word width in bits,
//
//	pcS   = rotr(pc ^ key, 17)
//	spS   = rotr(sp ^ key, 29)
//	check = rotr((pcS + spS) ^ key, 11)
//
// Resume recomputes the check word from the first two words and traps (the
// target's OpTrap) when it differs, so a corrupted or forged record, or one
// filled with another key, does not become a jump to an arbitrary address.
// The stack pointer is always aligned, so bit 0 of the stack pointer a record
// holds marks a CheckpointStart record; it is set before scrambling, so the
// check word covers it. The layout and the scrambling are private to NyanJIT
// and may change between versions.
//
// Branch targets. A machine OpJump or OpJumpIf takes an absolute code
// position in Imm, which a sequence cannot know. The sequences therefore emit
// every OpJump and OpJumpIf Imm as a byte offset from the start of the
// sequence: the caller must add the position where the sequence starts to
// the Imm of each of them before encoding. OpLocalAddress Imm is already
// relative to the instruction itself and needs no rebasing. Offsets are
// computed with Target.Size, so a sequence must be encoded with the
// assembler configuration whose sizes Size reports.
package sequence

import (
	"fmt"
	"math/bits"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// RecordWords is the size of a resume record in native words: the scrambled
// resume PC, the scrambled SP, and a check word.
const RecordWords = 3

// Target is what the shared sequences need to know about a target. Each
// target package returns its own from Sequences.
type Target struct {
	Architecture string              // "arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"
	Scratch      [2]backend.Register // registers every sequence may clobber
	Result       backend.Register    // integer result register
	Arguments    []backend.Register  // integer argument registers in order; empty where C arguments go on the stack (386)
	// FramePointer is the register a function's frame keeps equal to SP
	// after its prologue, or backend.NoRegister.
	FramePointer backend.Register
	// LinkRegister is the general register holding the return address at
	// entry, or backend.NoRegister.
	LinkRegister backend.Register
	EntryAlign   int                           // SP alignment required at a function's entry
	ReturnSlot   bool                          // an entry expects its return address at [SP] (amd64, 386)
	Size         func(machine.Instruction) int // exact encoded size of one instruction
}

// Rotation counts of the scrambling.
const (
	rotatePC    = 17
	rotateSP    = 29
	rotateCheck = 11
)

// ppc64HeaderBytes is the ELFv2 frame header a callee may write in its
// caller's frame: the back chain, CR save, LR save and TOC save words.
const ppc64HeaderBytes = 32

// wordBytes returns the native word size of an architecture.
func wordBytes(architecture string) (uint64, error) {
	switch architecture {
	case "386":
		return 4, nil
	case "arm64", "amd64", "riscv64", "loong64", "ppc64le":
		return 8, nil
	}
	return 0, fmt.Errorf("sequence: unknown architecture %q: %w", architecture, backend.ErrInvalidFunction)
}

func general(r backend.Register) bool { return r < 64 }

// check validates the target and the register contract for inputs: distinct
// general registers, none of them one the sequences clobber.
func (t Target) check(inputs ...backend.Register) (uint64, error) {
	w, err := wordBytes(t.Architecture)
	if err != nil {
		return 0, err
	}
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("sequence: "+format+": %w", append(args, backend.ErrInvalidFunction)...)
	}
	if t.Size == nil {
		return 0, invalid("%s target has no Size", t.Architecture)
	}
	if !general(t.Scratch[0]) || !general(t.Scratch[1]) || !general(t.Result) ||
		t.Scratch[0] == t.Scratch[1] || t.Result == t.Scratch[0] || t.Result == t.Scratch[1] {
		return 0, invalid("%s target needs distinct general Scratch and Result registers", t.Architecture)
	}
	if len(t.Arguments) > 0 && !general(t.Arguments[0]) ||
		t.FramePointer != backend.NoRegister && !general(t.FramePointer) ||
		t.LinkRegister != backend.NoRegister && !general(t.LinkRegister) {
		return 0, invalid("%s target names a register that is not general", t.Architecture)
	}
	reserved := []backend.Register{t.Scratch[0], t.Scratch[1], t.Result, t.FramePointer, t.LinkRegister}
	if len(t.Arguments) > 0 {
		reserved = append(reserved, t.Arguments[0])
	}
	for i, r := range inputs {
		if !general(r) {
			return 0, invalid("operand %d (register %d) is not a general register", i, r)
		}
		for _, other := range inputs[:i] {
			if r == other {
				return 0, invalid("operand %d (register %d) repeats another operand", i, r)
			}
		}
		for _, other := range reserved {
			if r == other {
				return 0, invalid("operand %d (register %d) is a register the sequence clobbers", i, r)
			}
		}
	}
	return w, nil
}

// builder collects one sequence. Labels name instruction indexes; jumps and
// local addresses refer to them until resolve fixes their Imm.
type builder struct {
	t      Target
	w      uint64
	bits   uint8
	out    []machine.Instruction
	target []int // per instruction: label it refers to, or -1
	labels []int // per label: the instruction index it precedes
}

func newBuilder(t Target, w uint64) *builder {
	return &builder{t: t, w: w, bits: uint8(w * 8)}
}

func (b *builder) add(ins machine.Instruction) {
	b.out = append(b.out, ins)
	b.target = append(b.target, -1)
}

func (b *builder) newLabel() int {
	b.labels = append(b.labels, -1)
	return len(b.labels) - 1
}

func (b *builder) bind(label int) { b.labels[label] = len(b.out) }

func (b *builder) refer(ins machine.Instruction, label int) {
	b.add(ins)
	b.target[len(b.target)-1] = label
}

func (b *builder) binary(o op.Opcode, dst, x, y backend.Register) {
	b.add(machine.Instruction{Op: machine.OpBinary, Arithmetic: o, Bits: b.bits, A: dst, B: x, C: y})
}

func (b *builder) immediate(o op.Opcode, r backend.Register, imm uint64) {
	b.add(machine.Instruction{Op: machine.OpBinaryImmediate, Arithmetic: o, Bits: b.bits, A: r, B: r, Imm: imm})
}

func (b *builder) shift(o op.Opcode, r backend.Register, count uint64) {
	b.add(machine.Instruction{Op: machine.OpShift, Arithmetic: o, Bits: b.bits, A: r, B: r, Imm: count})
}

func (b *builder) rotateRight(r backend.Register, count uint64) { b.shift(op.OpRotateRight, r, count) }

func (b *builder) load(dst, base backend.Register, word uint64) {
	b.add(machine.Instruction{Op: machine.OpLoadOffset, A: dst, B: base, Disp: word * b.w})
}

func (b *builder) store(base, value backend.Register, word uint64) {
	b.add(machine.Instruction{Op: machine.OpStoreOffset, A: base, B: value, Disp: word * b.w})
}

func (b *builder) constant(r backend.Register, value uint64) {
	b.add(machine.Instruction{Op: machine.OpConst, A: r, Imm: value})
}

// scramble turns the PC or SP in r into its record word in place.
func (b *builder) scramble(r, key backend.Register, count uint64) {
	b.binary(op.OpXor, r, r, key)
	b.rotateRight(r, count)
}

// unscramble inverts scramble in place.
func (b *builder) unscramble(r, key backend.Register, count uint64) {
	b.rotateRight(r, uint64(b.bits)-count)
	b.binary(op.OpXor, r, r, key)
}

// checkWord writes the check word of pcS and spS to dst, which may be pcS
// but not spS.
func (b *builder) checkWord(dst, pcS, spS, key backend.Register) {
	b.binary(op.OpAdd, dst, pcS, spS)
	b.binary(op.OpXor, dst, dst, key)
	b.rotateRight(dst, rotateCheck)
}

// resolve fixes the Imm of every jump (an offset from the sequence's start)
// and local address (an offset from the instruction itself). Sizes may depend
// on these offsets, so it repeats until they settle.
func (b *builder) resolve() ([]machine.Instruction, error) {
	positions := make([]int, len(b.out)+1)
	for range 16 {
		for i, ins := range b.out {
			positions[i+1] = positions[i] + b.t.Size(ins)
		}
		changed := false
		for i, label := range b.target {
			if label < 0 {
				continue
			}
			to := positions[b.labels[label]]
			var imm uint64
			if b.out[i].Op == machine.OpLocalAddress {
				imm = uint64(int64(to - positions[i]))
			} else {
				imm = uint64(to)
			}
			if b.out[i].Imm != imm {
				b.out[i].Imm, changed = imm, true
			}
		}
		if !changed {
			return b.out, nil
		}
	}
	return nil, fmt.Errorf("sequence: %s offsets do not settle: %w", b.t.Architecture, backend.ErrInvalidFunction)
}

// Checkpoint returns the sequence that fills the resume record at the
// address in record, a word-aligned area of RecordWords words, with the
// sequence's own landing point and the current stack pointer, scrambled with
// key. It leaves 0 in t.Result. The landing is the end of the sequence: a
// later Resume of the record continues there with SP as it was here and the
// Resume's value in t.Result, and the landing then sets t.FramePointer, when
// the target has one, to SP again.
//
// record and key must be distinct general registers, and neither may be a
// Scratch register, Result, Arguments[0], FramePointer or LinkRegister. The
// sequence writes the Scratch registers, Result and the flags, and
// whatever the target's OpLocalAddress writes besides its destination (on
// 386 the word below ESP, on ppc64le r12, which is Scratch[1] there). It
// leaves record, key, FramePointer and LinkRegister unchanged.
//
// The caller must add the sequence's start position to the Imm of every
// OpJump and OpJumpIf in it before encoding (see the package documentation);
// Checkpoint itself emits none, so its OpLocalAddress offset is all it needs.
func Checkpoint(t Target, record, key backend.Register) ([]machine.Instruction, error) {
	w, err := t.check(record, key)
	if err != nil {
		return nil, err
	}
	b := newBuilder(t, w)
	pc, sp := t.Scratch[0], t.Scratch[1]
	landing := b.newLabel()
	// Scratch[0] takes the local address: ppc64le's OpLocalAddress keeps
	// LR in r12, which is Scratch[1] and not yet live.
	b.refer(machine.Instruction{Op: machine.OpLocalAddress, A: pc}, landing)
	b.scramble(pc, key, rotatePC)
	b.add(machine.Instruction{Op: machine.OpStackPointer, A: sp})
	b.scramble(sp, key, rotateSP) // kind bit 0: SP is aligned
	b.store(record, pc, 0)
	b.store(record, sp, 1)
	b.checkWord(pc, pc, sp, key)
	b.store(record, pc, 2)
	b.constant(t.Result, 0)
	b.bind(landing)
	if t.FramePointer != backend.NoRegister {
		b.add(machine.Instruction{Op: machine.OpStackPointer, A: t.FramePointer})
	}
	return b.resolve()
}

// CheckpointStart returns the sequence that fills the resume record at the
// address in record so that a later Resume of it calls the C function at the
// address in entry, with the Resume's value as its one argument, on a fresh
// stack below the address in stackTop. The function must never return.
//
// The entry's stack pointer is stackTop aligned down to t.EntryAlign and then
// lowered by what the target's entry expects above it: on amd64 an 8-byte
// return slot, which the sequence sets to zero (RSP+8 is then 16-aligned); on
// 386 a 16-byte argument area whose first word Resume fills, below it a zero
// return slot (ESP+4 is then 16-aligned); on ppc64le the 32-byte ELFv2 frame
// header the entry may write its LR into, with a zero back chain at SP; and on
// the other targets EntryAlign bytes, so that an entry without a frame that
// stores its return address at [SP] stays inside the stack. The sequence
// writes those zero words and nothing else of the new stack.
//
// record, stackTop, entry and key must be distinct general registers, and none
// may be a Scratch register, Result, Arguments[0], FramePointer or
// LinkRegister. The sequence writes the Scratch registers, Result and the
// flags, and leaves its operands, FramePointer and LinkRegister unchanged.
// t.EntryAlign must be a power of two of at least the word size.
//
// The caller must add the sequence's start position to the Imm of every
// OpJump and OpJumpIf in it before encoding (see the package documentation);
// CheckpointStart emits none.
func CheckpointStart(t Target, record, stackTop, entry, key backend.Register) ([]machine.Instruction, error) {
	w, err := t.check(record, stackTop, entry, key)
	if err != nil {
		return nil, err
	}
	align := uint64(t.EntryAlign)
	if t.EntryAlign <= 0 || align&(align-1) != 0 || align < w {
		return nil, fmt.Errorf("sequence: %s EntryAlign %d is not a power of two of at least a word: %w", t.Architecture, t.EntryAlign, backend.ErrInvalidFunction)
	}
	b := newBuilder(t, w)
	pc, sp := t.Scratch[0], t.Scratch[1]
	b.add(machine.Instruction{Op: machine.OpMove, A: sp, B: stackTop})
	if shift := uint64(bits.TrailingZeros64(align)); shift > 0 {
		b.shift(op.OpShiftRight, sp, shift)
		b.shift(op.OpShiftLeft, sp, shift)
	}
	zeroAtSP := false
	switch {
	case t.ReturnSlot && len(t.Arguments) == 0:
		// The argument area, then the return slot below it.
		b.immediate(op.OpSub, sp, align+w)
		zeroAtSP = true
	case t.ReturnSlot:
		b.immediate(op.OpSub, sp, w)
		zeroAtSP = true
	case t.Architecture == "ppc64le":
		b.immediate(op.OpSub, sp, ppc64HeaderBytes)
		zeroAtSP = true
	default:
		b.immediate(op.OpSub, sp, align)
	}
	if zeroAtSP {
		b.constant(pc, 0)
		b.store(sp, pc, 0)
	}
	b.immediate(op.OpOr, sp, 1) // the kind bit
	b.scramble(sp, key, rotateSP)
	b.binary(op.OpXor, pc, entry, key)
	b.rotateRight(pc, rotatePC)
	b.store(record, pc, 0)
	b.store(record, sp, 1)
	b.checkWord(t.Result, pc, sp, key)
	b.store(record, t.Result, 2)
	return b.resolve()
}

// Resume returns the sequence that transfers control to the resume record at
// the address in record, filled with key. For a Checkpoint record the
// Checkpoint returns again with value in t.Result; for a CheckpointStart
// record its entry starts with value as its argument (in Arguments[0], or on
// 386 in the argument slot above the return slot). Either way t.Result and,
// where the target has them, Arguments[0] hold value, and FramePointer and
// LinkRegister hold zero. When the record's check word does not match, the
// sequence traps with the target's OpTrap, which is its last instruction.
// It never falls through.
//
// record, value and key must be distinct general registers, and none may be a
// Scratch register, Result, Arguments[0], FramePointer or LinkRegister. The
// sequence reads the whole record before it moves SP, so the record may lie
// below the stack it resumes. It writes the Scratch registers, Result,
// Arguments[0], FramePointer, LinkRegister, the flags and record, and
// leaves value and key unchanged until the transfer.
//
// Registers, in order: Scratch[0] and Scratch[1] load the scrambled PC and
// SP, Result computes the check word, and record, no longer needed, loads
// the stored one. After the compare, Scratch[1] unscrambles to the PC and
// Scratch[0] to the SP, and Result takes the kind bit, which then clears it
// from the SP. value stays in its own register until it is copied to Result
// and Arguments[0], after the last use of Result as a temporary. The jump
// goes through Scratch[1], which on ppc64le is r12, as an ELFv2 global entry
// expects.
//
// The caller must add the sequence's start position to the Imm of every
// OpJump and OpJumpIf in it before encoding (see the package documentation).
func Resume(t Target, record, value, key backend.Register) ([]machine.Instruction, error) {
	w, err := t.check(record, value, key)
	if err != nil {
		return nil, err
	}
	b := newBuilder(t, w)
	sp, pc, temp := t.Scratch[0], t.Scratch[1], t.Result
	trap := b.newLabel()
	b.load(pc, record, 0)
	b.load(sp, record, 1)
	b.checkWord(temp, pc, sp, key)
	b.load(record, record, 2)
	b.add(machine.Instruction{Op: machine.OpCompareRegister, A: temp, B: record})
	b.refer(machine.Instruction{Op: machine.OpJumpIf, Condition: op.BranchNotEqual}, trap)
	b.unscramble(pc, key, rotatePC)
	b.unscramble(sp, key, rotateSP)
	b.add(machine.Instruction{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAnd, Bits: b.bits, A: temp, B: sp, Imm: 1})
	b.binary(op.OpXor, sp, sp, temp)
	if len(t.Arguments) == 0 {
		// A start record passes value in the argument slot above the
		// return slot.
		skip := b.newLabel()
		b.add(machine.Instruction{Op: machine.OpCompareImmediate, A: temp, Imm: 0})
		b.refer(machine.Instruction{Op: machine.OpJumpIf, Condition: op.BranchEqual}, skip)
		b.store(sp, value, 1)
		b.bind(skip)
	}
	b.add(machine.Instruction{Op: machine.OpMove, A: t.Result, B: value})
	if len(t.Arguments) > 0 && t.Arguments[0] != t.Result {
		b.add(machine.Instruction{Op: machine.OpMove, A: t.Arguments[0], B: value})
	}
	if t.FramePointer != backend.NoRegister {
		b.constant(t.FramePointer, 0)
	}
	if t.LinkRegister != backend.NoRegister {
		b.constant(t.LinkRegister, 0)
	}
	b.add(machine.Instruction{Op: machine.OpSetStackPointer, A: sp})
	b.add(machine.Instruction{Op: machine.OpJumpRegister, A: pc})
	b.bind(trap)
	b.add(machine.Instruction{Op: machine.OpTrap})
	return b.resolve()
}
