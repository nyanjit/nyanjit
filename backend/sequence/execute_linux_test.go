//go:build linux && (arm64 || amd64)

package sequence_test

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/backend/sequence"
	"github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
)

// program lays out a host function from single instructions, which may
// refer to labels, and sequences, whose jumps are rebased to their start.
type program struct {
	t      *testing.T
	seq    sequence.Target
	items  []item
	labels []int // label -> item index
}

type item struct {
	ins   machine.Instruction
	base  int // item index whose position rebases a sequence jump, or -1
	label int // label a jump (absolute) or OpLocalAddress (relative) names, or -1
}

func (p *program) add(ins machine.Instruction) {
	p.items = append(p.items, item{ins: ins, base: -1, label: -1})
}

func (p *program) sequence(instructions []machine.Instruction, err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatal(err)
	}
	base := len(p.items)
	for _, ins := range instructions {
		p.items = append(p.items, item{ins: ins, base: base, label: -1})
	}
}

func (p *program) newLabel() int {
	p.labels = append(p.labels, -1)
	return len(p.labels) - 1
}

func (p *program) bind(label int) { p.labels[label] = len(p.items) }

func (p *program) refer(ins machine.Instruction, label int) {
	p.items = append(p.items, item{ins: ins, base: -1, label: label})
}

// code lays out and assembles the program into executable memory.
func (p *program) code(t *testing.T, e encoder) []byte {
	t.Helper()
	instructions := make([]machine.Instruction, len(p.items))
	for i, it := range p.items {
		instructions[i] = it.ins
	}
	at := make([]int, len(p.items)+1)
	for range 16 {
		for i, ins := range instructions {
			at[i+1] = at[i] + p.seq.Size(ins)
		}
		changed := false
		for i, it := range p.items {
			imm := it.ins.Imm
			switch {
			case it.base >= 0 && (it.ins.Op == machine.OpJump || it.ins.Op == machine.OpJumpIf):
				imm += uint64(at[it.base])
			case it.label >= 0 && it.ins.Op == machine.OpLocalAddress:
				imm = uint64(int64(at[p.labels[it.label]] - at[i]))
			case it.label >= 0:
				imm = uint64(at[p.labels[it.label]])
			}
			if instructions[i].Imm != imm {
				instructions[i].Imm, changed = imm, true
			}
		}
		if !changed {
			for i, ins := range instructions {
				if err := e.emit(at[i], ins); err != nil {
					t.Fatalf("instruction %d (%+v): %v", i, ins, err)
				}
			}
			mem, err := execution.Map(e.bytes())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { execution.Unmap(mem) })
			return mem
		}
	}
	t.Fatal("layout does not settle")
	return nil
}

// host names the registers the execution tests use on this machine.
type host struct {
	seq                    sequence.Target
	encoder                func() encoder
	args                   [3]backend.Register // incoming C arguments
	record, key, value     backend.Register
	other, stackTop, entry backend.Register // a second record, and the start operands
	temp, temp2            backend.Register
	saves                  [][2]backend.Register // (save, saved) pairs kept across the function
}

func hostTarget(t *testing.T) host {
	switch runtime.GOARCH {
	case "arm64":
		return host{
			seq:     arm64.Sequences(),
			encoder: func() encoder { return visitEncoder{arm64.NewByteAssembler(abi.StackPlatform, 0)} },
			args:    [3]backend.Register{0, 1, 2},
			record:  9, key: 10, value: 11, other: 15, stackTop: 14, entry: 7, temp: 6, temp2: 5,
			saves: [][2]backend.Register{{12, 30}, {13, 29}},
		}
	case "amd64":
		return host{
			seq:     amd64.Sequences(),
			encoder: func() encoder { return visitEncoder{amd64.NewByteAssembler(abi.StackPlatform, 0)} },
			args:    [3]backend.Register{7, 6, 2},
			record:  8, key: 9, value: 1, other: 3, stackTop: 12, entry: 13, temp: 6, temp2: 2,
		}
	}
	t.Skip("no execution test for " + runtime.GOARCH)
	return host{}
}

func (h host) enter(p *program) {
	for _, s := range h.saves {
		p.add(machine.Instruction{Op: machine.OpMove, A: s[0], B: s[1]})
	}
	p.add(machine.Instruction{Op: machine.OpMove, A: h.record, B: h.args[0]})
	p.add(machine.Instruction{Op: machine.OpMove, A: h.key, B: h.args[1]})
}

func (h host) leave(p *program) {
	for _, s := range h.saves {
		p.add(machine.Instruction{Op: machine.OpMove, A: s[1], B: s[0]})
	}
	p.add(machine.Instruction{Op: machine.OpReturn})
}

// branchIfResult jumps to label when the result register is not zero.
func (h host) branchIfResult(p *program, label int) {
	p.add(machine.Instruction{Op: machine.OpCompareImmediate, A: h.seq.Result, Imm: 0})
	p.refer(machine.Instruction{Op: machine.OpJumpIf, Condition: op.BranchNotEqual}, label)
}

// checkpointCode is f(record, key, mask): Checkpoint, and on its first
// return xor mask into the record's first word and Resume with 42; the
// second return returns the Checkpoint's result.
func checkpointCode(t *testing.T, h host) []byte {
	p := &program{t: t, seq: h.seq}
	h.enter(p)
	p.sequence(sequence.Checkpoint(h.seq, h.record, h.key))
	done := p.newLabel()
	h.branchIfResult(p, done)
	p.add(machine.Instruction{Op: machine.OpLoadOffset, A: h.temp, B: h.record})
	p.add(machine.Instruction{Op: machine.OpBinary, Arithmetic: op.OpXor, Bits: 64, A: h.temp, B: h.temp, C: h.args[2]})
	p.add(machine.Instruction{Op: machine.OpStoreOffset, A: h.record, B: h.temp})
	p.add(machine.Instruction{Op: machine.OpConst, A: h.value, Imm: 42})
	p.sequence(sequence.Resume(h.seq, h.record, h.value, h.key))
	p.bind(done)
	h.leave(p)
	return p.code(t, h.encoder())
}

func callCode(code []byte, args ...uintptr) uintptr {
	var words execution.ArgumentWords
	copy(words[:], args)
	return execution.Call(abi.C, execution.Entry(code), &words, 0)
}

func TestCheckpointExecutes(t *testing.T) {
	h := hostTarget(t)
	code := checkpointCode(t, h)
	var record [sequence.RecordWords]uint64
	key := uint64(0x9e3779b97f4a7c15)
	got := callCode(code, uintptr(unsafe.Pointer(&record[0])), uintptr(key), 0)
	runtime.KeepAlive(&record)
	if got != 42 {
		t.Fatalf("resumed Checkpoint returned %d, want 42", got)
	}
}

const trapEnv = "NYANJIT_SEQUENCE_TRAP_CHILD"

// TestCheckpointCorruptTraps resumes a record with a flipped bit in a child
// process, which must die of the target's trap.
func TestCheckpointCorruptTraps(t *testing.T) {
	h := hostTarget(t)
	if os.Getenv(trapEnv) == "1" {
		code := checkpointCode(t, h)
		var record [sequence.RecordWords]uint64
		got := callCode(code, uintptr(unsafe.Pointer(&record[0])), 0x1234_5678_9abc_def1, 1<<20)
		runtime.KeepAlive(&record)
		t.Fatalf("corrupted record resumed, returning %d", got)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCheckpointCorruptTraps$", "-test.count=1")
	cmd.Env = append(os.Environ(), trapEnv+"=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("child succeeded:\n%s", out)
	}
	want := map[string]string{"arm64": "SIGTRAP", "amd64": "SIGILL"}[runtime.GOARCH]
	if !strings.Contains(string(out), want) {
		t.Fatalf("child failed without %s: %v\n%s", want, err, out)
	}
}

// TestCheckpointStartExecutes is f(record, key, stackTop): Checkpoint into
// record; on its first return CheckpointStart a second record (record+24)
// with entry E on the stack below stackTop and Resume it with 7. E stores
// its SP, its argument and, on amd64, its return slot into record words 6 to
// 8, and Resumes the first record with its argument plus 35, so f returns 42.
func TestCheckpointStartExecutes(t *testing.T) {
	h := hostTarget(t)
	p := &program{t: t, seq: h.seq}
	h.enter(p)
	p.add(machine.Instruction{Op: machine.OpMove, A: h.stackTop, B: h.args[2]})
	p.sequence(sequence.Checkpoint(h.seq, h.record, h.key))
	done, entry := p.newLabel(), p.newLabel()
	h.branchIfResult(p, done)
	p.add(machine.Instruction{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAdd, Bits: 64, A: h.other, B: h.record, Imm: 24})
	p.refer(machine.Instruction{Op: machine.OpLocalAddress, A: h.entry}, entry)
	p.sequence(sequence.CheckpointStart(h.seq, h.other, h.stackTop, h.entry, h.key))
	p.add(machine.Instruction{Op: machine.OpConst, A: h.value, Imm: 7})
	p.sequence(sequence.Resume(h.seq, h.other, h.value, h.key))
	p.bind(done)
	h.leave(p)

	p.bind(entry)
	p.add(machine.Instruction{Op: machine.OpStackPointer, A: h.temp})
	p.add(machine.Instruction{Op: machine.OpStoreOffset, A: h.record, B: h.temp, Disp: 48})
	p.add(machine.Instruction{Op: machine.OpStoreOffset, A: h.record, B: h.seq.Arguments[0], Disp: 56})
	if h.seq.ReturnSlot {
		p.add(machine.Instruction{Op: machine.OpLoadOffset, A: h.temp2, B: h.temp})
		p.add(machine.Instruction{Op: machine.OpStoreOffset, A: h.record, B: h.temp2, Disp: 64})
	}
	p.add(machine.Instruction{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAdd, Bits: 64, A: h.value, B: h.seq.Arguments[0], Imm: 35})
	p.sequence(sequence.Resume(h.seq, h.record, h.value, h.key))
	code := p.code(t, h.encoder())

	stack, err := execution.Scratch(1 << 16)
	if err != nil {
		t.Fatal(err)
	}
	defer execution.FreeScratch(stack)
	top := uintptr(unsafe.Pointer(&stack[0])) + uintptr(len(stack)) - 40 - 3
	var words [9]uint64
	for i := range words {
		words[i] = 0xdead
	}
	got := callCode(code, uintptr(unsafe.Pointer(&words[0])), 0x0f1e2d3c4b5a6978, top)
	runtime.KeepAlive(&words)
	if got != 42 {
		t.Fatalf("f returned %d, want 42", got)
	}
	aligned := uint64(top) &^ 15
	wantSP := aligned - 16
	if h.seq.ReturnSlot {
		wantSP = aligned - 8
	}
	if words[6] != wantSP || words[7] != 7 {
		t.Fatalf("entry ran with SP %#x and argument %d, want SP %#x and 7", words[6], words[7], wantSP)
	}
	if h.seq.ReturnSlot && words[8] != 0 {
		t.Fatalf("entry's return slot holds %#x, want 0", words[8])
	}
}
