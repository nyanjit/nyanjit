//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"errors"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func TestCorpusGuardMemory(t *testing.T) {
	data := onHeap(make([]byte, 32))
	data[0] = 37
	base := uint64(uintptr(unsafe.Pointer(&data[0])))
	for _, test := range []struct {
		name string
		ops  []ir.Instruction
		span corpusRange
		ok   bool
	}{
		{"load-in-world", []ir.Instruction{{Op: ir.OpConst, Imm: base}, {Op: ir.OpLoad8, Bits: 8, A: 0}}, corpusRange{base, base + 8}, true},
		{"load-crosses-end", []ir.Instruction{{Op: ir.OpConst, Imm: base + 4}, {Op: ir.OpLoad64, A: 0}}, corpusRange{base, base + 8}, false},
		{"load-before-start", []ir.Instruction{{Op: ir.OpConst, Imm: base}, {Op: ir.OpLoad8, Bits: 8, A: 0}}, corpusRange{base + 1, base + 8}, false},
		{"atomic-backing-word", []ir.Instruction{{Op: ir.OpConst, Imm: base + 1}, {Op: ir.OpAtomicLoad, Bits: 8, A: 0}}, corpusRange{base + 1, base + 2}, false},
		{"vector-crosses-end", []ir.Instruction{{Op: ir.OpConst, Imm: base}, {Op: ir.OpVLoad, Bits: 64, Type: ir.Vec(2, 64), A: 0}, {Op: ir.OpVExtract, Bits: 64, Type: ir.Scalar(64), A: 1}}, corpusRange{base, base + 8}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := &ir.Program{Instructions: test.ops, Result: len(test.ops) - 1}
			_, err := runCorpusReference(p, nil, nil, []corpusRange{test.span})
			if test.ok && err != nil || !test.ok && (err == nil || !strings.Contains(err.Error(), "corpus memory")) {
				t.Fatalf("accepted=%v: %v", err == nil, err)
			}
		})
	}
	// A refused store must not change even an allocated byte outside the world.
	p := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Imm: base}, {Op: ir.OpConst, Imm: 9}, {Op: ir.OpStore64, A: 0, B: 1}, {Op: ir.OpConst, Imm: 1}}, Result: 3}
	if _, err := runCorpusReference(p, nil, nil, []corpusRange{{base + 1, base + 32}}); err == nil || data[0] != 37 {
		t.Fatalf("refused store: err=%v byte=%d", err, data[0])
	}
	runtime.KeepAlive(data)
}

func TestCorpusGuardStackAndReentry(t *testing.T) {
	p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: 8, Align: 8}}, Instructions: []ir.Instruction{{Op: ir.OpConst, Imm: 42}, {Op: ir.OpStackAddress, Imm: 0}, {Op: ir.OpStore64, A: 1, B: 0}, {Op: ir.OpLoad64, A: 1}}, Result: 3}
	if result, err := runCorpusReference(p, nil, nil, nil); err != nil || !result.Matches(42, 0) {
		t.Fatalf("private stack: %v %v", result, err)
	}
	callee := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Imm: 71}}, Result: 0}
	caller := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Imm: 1234}, {Op: ir.OpCallC, Args: []int{0}}}, Result: 1}
	opts := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) {
		if c.Index != 1 {
			t.Fatalf("original call index changed to %d", c.Index)
		}
		result, err := irinterp.Run(callee, nil, nil)
		return result.Lo, err
	}}
	if result, err := runCorpusReference(caller, nil, opts, nil); err != nil || !result.Matches(71, 0) {
		t.Fatalf("reentrant callback: %v %v", result, err)
	}
}

func TestCorpusGuardOriginalFuel(t *testing.T) {
	b := n.NewBuilder()
	v := b.Var(b.ConstBits(32, 3))
	head, done := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(v)), done)
	b.Set(v, b.Sub(b.Get(v), b.ConstBits(32, 1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Get(v))
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for budget := 1; budget <= 80; budget++ {
		opts := &irinterp.Options{MaxSteps: budget}
		want, a := irinterp.Run(program, nil, opts)
		got, z := runCorpusReference(program.Clone(), nil, opts, nil)
		if errors.Is(a, irinterp.ErrStepLimit) != errors.Is(z, irinterp.ErrStepLimit) || a == nil && (z != nil || !want.Matches(got.Lo, got.Hi)) {
			t.Fatalf("budget%d original=%v/%v guarded=%v/%v", budget, want, a, got, z)
		}
	}
}

func TestCorpusGuardScopeControl(t *testing.T) {
	env := scenarioEnv{targets: [2]uint64{0x1000, 0x2000}, widths: [2][]uint8{scenarioWidths(6, false), scenarioWidths(8, false)}}
	program, _, err := scenarioProgram(15, 0, 8, env)
	if err != nil {
		t.Fatal(err)
	}
	args := []uint64{0x4555, 3, 5, 7, 11, 2}
	opts := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return scenarioHash(c.Target, c.Args), nil }}
	want, err := irinterp.Run(program, args, opts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := runCorpusReference(program.Clone(), args, opts, nil)
	if err != nil || !want.Matches(got.Lo, got.Hi) {
		t.Fatalf("nested scopes: original%v guarded%v err%v", want, got, err)
	}
}
