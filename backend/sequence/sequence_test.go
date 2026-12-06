package sequence_test

import (
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/backend/sequence"
	"github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
	"github.com/moriyoshi/nyanjit/backend/target/i386"
	"github.com/moriyoshi/nyanjit/backend/target/loong64"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/backend/target/riscv64"
)

// encoder assembles instructions at given code positions into one buffer.
type encoder interface {
	emit(pc int, ins machine.Instruction) error
	bytes() []byte
}

type visitEncoder struct {
	a interface {
		machine.Assembler
		Bytes() []byte
		Err() error
	}
}

func (e visitEncoder) emit(pc int, ins machine.Instruction) error {
	e.a.SetPC(pc)
	if err := machine.Visit(ins, e.a); err != nil {
		return err
	}
	return e.a.Err()
}

func (e visitEncoder) bytes() []byte { return e.a.Bytes() }

type ppcEncoder struct {
	emitter *ppc64.Emitter
	a       *ppc64.ByteAssembler
}

func (e ppcEncoder) emit(pc int, ins machine.Instruction) error {
	natives, err := e.emitter.Expand(ins, pc)
	if err != nil {
		return err
	}
	for _, native := range natives {
		if err := e.a.Visit(native); err != nil {
			return err
		}
	}
	return nil
}

func (e ppcEncoder) bytes() []byte { return e.a.Bytes() }

// operands are registers a test may pass to the sequences: general, and
// none of them clobbered by the sequences.
type operands struct{ record, key, value, stackTop, entry backend.Register }

type testTarget struct {
	name    string
	seq     sequence.Target
	regs    operands
	encoder func(t *testing.T) encoder
}

func testTargets() []testTarget {
	stack := abi.StackPlatform
	return []testTarget{
		{"arm64", arm64.Sequences(), operands{9, 10, 11, 12, 13},
			func(*testing.T) encoder { return visitEncoder{arm64.NewByteAssembler(stack, 0)} }},
		{"amd64", amd64.Sequences(), operands{3, 12, 13, 14, 15},
			func(*testing.T) encoder { return visitEncoder{amd64.NewByteAssembler(stack, 0)} }},
		{"386", i386.Sequences(), operands{3, 6, 7, 5, 7},
			func(*testing.T) encoder { return visitEncoder{i386.NewByteAssembler(stack)} }},
		{"riscv64", riscv64.Sequences(), operands{5, 6, 7, 18, 19},
			func(*testing.T) encoder { return visitEncoder{riscv64.NewByteAssembler(stack, 0)} }},
		{"loong64", loong64.Sequences(), operands{13, 14, 15, 16, 17},
			func(*testing.T) encoder { return visitEncoder{loong64.NewByteAssembler(stack, 0)} }},
		{"ppc64le", ppc64.Sequences(), operands{14, 15, 16, 17, 18},
			func(t *testing.T) encoder {
				profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
				if err != nil {
					t.Fatal(err)
				}
				emitter, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
				if err != nil {
					t.Fatal(err)
				}
				return ppcEncoder{emitter, ppc64.NewByteAssembler()}
			}},
	}
}

// sequences returns the three sequences of a target. On 386, CheckpointStart
// takes EBP as its fourth operand, since 386 has only four free registers.
func sequences(t *testing.T, tt testTarget) map[string][]machine.Instruction {
	t.Helper()
	r := tt.regs
	checkpoint, err := sequence.Checkpoint(tt.seq, r.record, r.key)
	if err != nil {
		t.Fatalf("%s Checkpoint: %v", tt.name, err)
	}
	entry := r.entry
	if tt.name == "386" {
		entry = r.value
	}
	start, err := sequence.CheckpointStart(tt.seq, r.record, r.stackTop, entry, r.key)
	if err != nil {
		t.Fatalf("%s CheckpointStart: %v", tt.name, err)
	}
	resume, err := sequence.Resume(tt.seq, r.record, r.value, r.key)
	if err != nil {
		t.Fatalf("%s Resume: %v", tt.name, err)
	}
	return map[string][]machine.Instruction{"Checkpoint": checkpoint, "CheckpointStart": start, "Resume": resume}
}

// positions returns each instruction's offset from the sequence's start,
// and the total size as the last entry.
func positions(seq sequence.Target, instructions []machine.Instruction) []int {
	p := make([]int, len(instructions)+1)
	for i, ins := range instructions {
		p[i+1] = p[i] + seq.Size(ins)
	}
	return p
}

// rebase adds start to every jump's Imm, as the package requires.
func rebase(instructions []machine.Instruction, start int) []machine.Instruction {
	out := slices.Clone(instructions)
	for i := range out {
		if out[i].Op == machine.OpJump || out[i].Op == machine.OpJumpIf {
			out[i].Imm += uint64(start)
		}
	}
	return out
}

// TestSequencesEncode assembles every sequence of every target, at two start
// positions, and checks that Size accounts for every byte.
func TestSequencesEncode(t *testing.T) {
	for _, tt := range testTargets() {
		for name, instructions := range sequences(t, tt) {
			p := positions(tt.seq, instructions)
			for i, ins := range instructions {
				if (ins.Op == machine.OpJump || ins.Op == machine.OpJumpIf) && ins.Imm > uint64(p[len(p)-1]) {
					t.Errorf("%s %s: jump %d targets %d, past the sequence's %d bytes", tt.name, name, i, ins.Imm, p[len(p)-1])
				}
			}
			for _, start := range []int{0, 256} {
				e := tt.encoder(t)
				pad := machine.Instruction{Op: machine.OpTrap}
				pc := 0
				for pc < start {
					if err := e.emit(pc, pad); err != nil {
						t.Fatal(err)
					}
					pc = len(e.bytes())
				}
				if pc != start {
					t.Fatalf("%s: padding reached %d, not %d", tt.name, pc, start)
				}
				for i, ins := range rebase(instructions, start) {
					if err := e.emit(start+p[i], ins); err != nil {
						t.Fatalf("%s %s: instruction %d (%+v): %v", tt.name, name, i, ins, err)
					}
					if got := len(e.bytes()) - start; got != p[i+1] {
						t.Fatalf("%s %s: instruction %d (%+v) ends at %d, Size says %d", tt.name, name, i, ins, got, p[i+1])
					}
				}
				if start == 0 {
					t.Logf("%s %s: %d instructions, %d bytes", tt.name, name, len(instructions), p[len(p)-1])
				}
			}
		}
	}
}

// state is a model of the machine for the subset of operations the
// sequences use, at the target's word width.
type state struct {
	mask       uint64
	regs       [256]uint64
	sp         uint64
	memory     map[uint64]uint64
	compared   [2]uint64
	wordBytes  uint64
	codeOrigin uint64 // address of the sequence's first byte
}

// outcome is how a run of a sequence ended.
type outcome struct {
	jump    bool   // OpJumpRegister
	target  uint64 // its address
	trapped bool
}

func (s *state) run(t *testing.T, seq sequence.Target, instructions []machine.Instruction) outcome {
	t.Helper()
	p := positions(seq, instructions)
	index := func(position uint64) int {
		i := slices.Index(p, int(position))
		if i < 0 {
			t.Fatalf("jump to %d, which starts no instruction", position)
		}
		return i
	}
	for i := 0; i < len(instructions); {
		ins := instructions[i]
		r := &s.regs
		next := i + 1
		switch ins.Op {
		case machine.OpLocalAddress:
			r[ins.A] = (s.codeOrigin + uint64(p[i]) + ins.Imm) & s.mask
		case machine.OpStackPointer:
			r[ins.A] = s.sp
		case machine.OpSetStackPointer:
			s.sp = r[ins.A]
		case machine.OpConst:
			r[ins.A] = ins.Imm & s.mask
		case machine.OpMove:
			r[ins.A] = r[ins.B]
		case machine.OpBinary, machine.OpBinaryImmediate:
			x, y := r[ins.B], ins.Imm
			if ins.Op == machine.OpBinary {
				y = r[ins.C]
			}
			switch ins.Arithmetic {
			case op.OpAdd:
				r[ins.A] = (x + y) & s.mask
			case op.OpSub:
				r[ins.A] = (x - y) & s.mask
			case op.OpXor:
				r[ins.A] = x ^ y
			case op.OpAnd:
				r[ins.A] = x & y
			case op.OpOr:
				r[ins.A] = x | y
			default:
				t.Fatalf("unmodelled %v", ins.Arithmetic)
			}
		case machine.OpShift:
			x, n, w := r[ins.B], ins.Imm, uint64(ins.Bits)
			switch ins.Arithmetic {
			case op.OpRotateRight:
				r[ins.A] = (x>>n | x<<(w-n)) & s.mask
			case op.OpShiftRight:
				r[ins.A] = x >> n
			case op.OpShiftLeft:
				r[ins.A] = x << n & s.mask
			default:
				t.Fatalf("unmodelled %v", ins.Arithmetic)
			}
		case machine.OpLoadOffset:
			r[ins.A] = s.memory[(r[ins.B]+ins.Disp)&s.mask]
		case machine.OpStoreOffset:
			address := (r[ins.A] + ins.Disp) & s.mask
			if address%s.wordBytes != 0 {
				t.Fatalf("unaligned store at %#x", address)
			}
			s.memory[address] = r[ins.B]
		case machine.OpCompareRegister:
			s.compared = [2]uint64{r[ins.A], r[ins.B]}
		case machine.OpCompareImmediate:
			s.compared = [2]uint64{r[ins.A], ins.Imm & s.mask}
		case machine.OpJumpIf:
			equal := s.compared[0] == s.compared[1]
			if equal == (ins.Condition == op.BranchEqual) {
				next = index(ins.Imm)
			} else if ins.Condition != op.BranchEqual && ins.Condition != op.BranchNotEqual {
				t.Fatalf("unmodelled condition %v", ins.Condition)
			}
		case machine.OpJumpRegister:
			return outcome{jump: true, target: r[ins.A]}
		case machine.OpTrap:
			return outcome{trapped: true}
		default:
			t.Fatalf("unmodelled opcode %d", ins.Op)
		}
		i = next
	}
	return outcome{}
}

func (s *state) clone() *state {
	c := *s
	c.memory = make(map[uint64]uint64, len(s.memory))
	for k, v := range s.memory {
		c.memory[k] = v
	}
	return &c
}

// TestSequencesModel runs the sequences of every target on a model of the
// machine: a Checkpoint resumed returns to its landing with its SP and the
// value, a CheckpointStart resumed enters its entry on the new stack, and a
// corrupted record or a wrong key traps.
func TestSequencesModel(t *testing.T) {
	for _, tt := range testTargets() {
		seq, r := tt.seq, tt.regs
		w := uint64(8)
		if tt.name == "386" {
			w = 4
		}
		mask := ^uint64(0) >> (64 - 8*w)
		const record, sp, otherSP, origin = 0x5000_0000, 0x7000_0000, 0x6000_0010, 0x1000_0000
		key := 0x9e3779b97f4a7c15 & mask
		fresh := func() *state {
			s := &state{mask: mask, sp: sp, memory: map[uint64]uint64{}, wordBytes: w, codeOrigin: origin}
			for i := range s.regs {
				s.regs[i] = (0xdead0000 + uint64(i)) & mask
			}
			s.regs[r.record], s.regs[r.key] = record, key
			return s
		}
		all := sequences(t, tt)
		checkpoint, start, resume := all["Checkpoint"], all["CheckpointStart"], all["Resume"]

		// Checkpoint, then Resume from elsewhere.
		s := fresh()
		before := s.regs
		if o := s.run(t, seq, checkpoint); o != (outcome{}) {
			t.Fatalf("%s: Checkpoint did not fall through: %+v", tt.name, o)
		}
		if s.regs[seq.Result] != 0 || len(s.memory) != sequence.RecordWords {
			t.Fatalf("%s: Checkpoint result %#x, %d words written", tt.name, s.regs[seq.Result], len(s.memory))
		}
		for _, reg := range []backend.Register{r.record, r.key, seq.LinkRegister} {
			if reg != backend.NoRegister && s.regs[reg] != before[reg] {
				t.Errorf("%s: Checkpoint changed register %d", tt.name, reg)
			}
		}
		filled := s.clone()
		landing := uint64(origin + positions(seq, checkpoint)[len(checkpoint)])
		if seq.FramePointer != backend.NoRegister {
			landing -= uint64(seq.Size(checkpoint[len(checkpoint)-1]))
		}
		s.sp = otherSP
		s.regs[r.value] = 42
		if o := s.run(t, seq, resume); !o.jump || o.target != landing {
			t.Fatalf("%s: Resume of a Checkpoint: %+v, want a jump to %#x", tt.name, o, landing)
		}
		if s.sp != sp || s.regs[seq.Result] != 42 {
			t.Errorf("%s: resumed with SP %#x and result %d", tt.name, s.sp, s.regs[seq.Result])
		}
		if len(seq.Arguments) > 0 && s.regs[seq.Arguments[0]] != 42 {
			t.Errorf("%s: resumed with argument %d", tt.name, s.regs[seq.Arguments[0]])
		}
		for _, reg := range []backend.Register{seq.FramePointer, seq.LinkRegister} {
			if reg != backend.NoRegister && s.regs[reg] != 0 {
				t.Errorf("%s: resumed with register %d = %#x, want 0", tt.name, reg, s.regs[reg])
			}
		}
		if len(s.memory) != sequence.RecordWords {
			t.Errorf("%s: Resume of a Checkpoint stored to the stack", tt.name)
		}
		if seq.FramePointer != backend.NoRegister {
			// The landing: the last instruction sets FP to SP.
			s.run(t, seq, checkpoint[len(checkpoint)-1:])
			if s.regs[seq.FramePointer] != sp {
				t.Errorf("%s: landing left FP %#x", tt.name, s.regs[seq.FramePointer])
			}
		}

		// Every bit of every word, and a wrong key, must trap.
		for word := uint64(0); word < sequence.RecordWords; word++ {
			for bit := uint64(0); bit < 8*w; bit++ {
				c := filled.clone()
				c.memory[record+word*w] ^= 1 << bit
				c.regs[r.value] = 42
				if o := c.run(t, seq, resume); !o.trapped {
					t.Fatalf("%s: flipping bit %d of word %d: %+v, want a trap", tt.name, bit, word, o)
				}
			}
		}
		c := filled.clone()
		c.regs[r.key] ^= 0x100
		if o := c.run(t, seq, resume); !o.trapped {
			t.Fatalf("%s: wrong key: %+v, want a trap", tt.name, o)
		}

		// CheckpointStart, then Resume.
		s = fresh()
		const stackTop, entry = 0x7100_0123, 0x4000_1230
		entryRegister := r.entry
		if tt.name == "386" {
			entryRegister = r.value
		}
		s.regs[r.stackTop], s.regs[entryRegister] = stackTop, entry
		before = s.regs
		if o := s.run(t, seq, start); o != (outcome{}) {
			t.Fatalf("%s: CheckpointStart did not fall through: %+v", tt.name, o)
		}
		for _, reg := range []backend.Register{r.record, r.stackTop, entryRegister, r.key, seq.FramePointer, seq.LinkRegister} {
			if reg != backend.NoRegister && s.regs[reg] != before[reg] {
				t.Errorf("%s: CheckpointStart changed register %d", tt.name, reg)
			}
		}
		top := uint64(stackTop &^ 15)
		var wantSP uint64
		var zeros []uint64
		switch tt.name {
		case "amd64":
			wantSP, zeros = top-8, []uint64{top - 8}
		case "386":
			wantSP, zeros = top-20, []uint64{top - 20}
		case "ppc64le":
			wantSP, zeros = top-32, []uint64{top - 32}
		default:
			wantSP = top - 16
		}
		if len(s.memory) != sequence.RecordWords+len(zeros) {
			t.Errorf("%s: CheckpointStart wrote %d words", tt.name, len(s.memory))
		}
		for _, address := range zeros {
			if v, ok := s.memory[address]; !ok || v != 0 {
				t.Errorf("%s: CheckpointStart left [%#x] = %#x (written %v), want 0", tt.name, address, v, ok)
			}
		}
		s.regs[r.value] = 7
		s.sp = otherSP
		if o := s.run(t, seq, resume); !o.jump || o.target != entry {
			t.Fatalf("%s: Resume of a CheckpointStart: %+v, want a jump to %#x", tt.name, o, entry)
		}
		if s.sp != wantSP {
			t.Errorf("%s: entry SP %#x, want %#x", tt.name, s.sp, wantSP)
		}
		if tt.name == "386" {
			if s.memory[wantSP+4] != 7 || (wantSP+4)%16 != 0 {
				t.Errorf("%s: argument slot [%#x] = %d", tt.name, wantSP+4, s.memory[wantSP+4])
			}
		} else if s.regs[seq.Arguments[0]] != 7 {
			t.Errorf("%s: entry argument %d", tt.name, s.regs[seq.Arguments[0]])
		}
		if tt.name == "amd64" && (wantSP+8)%16 != 0 || tt.name != "amd64" && tt.name != "386" && wantSP%16 != 0 {
			t.Errorf("%s: entry SP %#x misaligned", tt.name, wantSP)
		}
	}
}

// TestSequencesRejectRegisters checks the register contract.
func TestSequencesRejectRegisters(t *testing.T) {
	for _, tt := range testTargets() {
		seq, r := tt.seq, tt.regs
		bad := map[string][3]backend.Register{
			"repeated":     {r.record, r.record, r.key},
			"scratch":      {seq.Scratch[0], r.value, r.key},
			"scratch 1":    {r.record, seq.Scratch[1], r.key},
			"result":       {r.record, r.value, seq.Result},
			"no register":  {backend.NoRegister, r.value, r.key},
			"vector":       {backend.VectorRegister(1), r.value, r.key},
			"out of range": {200, r.value, r.key},
		}
		if len(seq.Arguments) > 0 {
			bad["argument"] = [3]backend.Register{seq.Arguments[0], r.value, r.key}
		}
		if seq.FramePointer != backend.NoRegister {
			bad["frame pointer"] = [3]backend.Register{r.record, seq.FramePointer, r.key}
		}
		if seq.LinkRegister != backend.NoRegister {
			bad["link register"] = [3]backend.Register{r.record, r.value, seq.LinkRegister}
		}
		for name, regs := range bad {
			if _, err := sequence.Resume(seq, regs[0], regs[1], regs[2]); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Errorf("%s Resume with %s registers %v: %v", tt.name, name, regs, err)
			}
			if name != "repeated" && regs[1] == r.value {
				if _, err := sequence.Checkpoint(seq, regs[0], regs[2]); !errors.Is(err, backend.ErrInvalidFunction) {
					t.Errorf("%s Checkpoint with %s registers %v: %v", tt.name, name, regs, err)
				}
			}
			if _, err := sequence.CheckpointStart(seq, regs[0], regs[1], 20, regs[2]); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Errorf("%s CheckpointStart with %s registers %v: %v", tt.name, name, regs, err)
			}
		}
	}
	broken := arm64.Sequences()
	broken.Architecture = "mips"
	if _, err := sequence.Checkpoint(broken, 9, 10); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Errorf("unknown architecture: %v", err)
	}
	broken = arm64.Sequences()
	broken.EntryAlign = 12
	if _, err := sequence.CheckpointStart(broken, 9, 10, 11, 12); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Errorf("EntryAlign 12: %v", err)
	}
}

// TestSequencesRotate checks the model's rotation against math/bits, so the
// model is not wrong in the same way as the sequences.
func TestSequencesRotate(t *testing.T) {
	s := &state{mask: ^uint64(0), memory: map[uint64]uint64{}, wordBytes: 8}
	s.regs[1] = 0x0123456789abcdef
	s.run(t, arm64.Sequences(), []machine.Instruction{{Op: machine.OpShift, Arithmetic: op.OpRotateRight, Bits: 64, A: 1, B: 1, Imm: 17}})
	if want := bits.RotateLeft64(0x0123456789abcdef, -17); s.regs[1] != want {
		t.Fatal(fmt.Sprintf("%#x, want %#x", s.regs[1], want))
	}
}
