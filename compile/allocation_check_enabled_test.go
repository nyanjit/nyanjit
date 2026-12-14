//go:build nyanjit_alloc_check

package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/regalloc"
)

func allocationCheckTestTarget(t *testing.T) machineTarget {
	t.Helper()
	return newMachineTarget(mustTarget(t, TargetSpec{Architecture: "amd64"}).options(Func{ABI: abi.C}))
}
func allocationCheckTestVM(t *testing.T) *allocationChecker {
	return &allocationChecker{target: allocationCheckTestTarget(t), emitter: &physicalEmitter{size: func(physicalInsn) int { return 1 }}, slots: map[int]uint64{}, incoming: map[int]uint64{}, constants: map[uint64]uint64{}, symbols: map[string]uint64{}, homes: map[int][]uint64{}, widths: map[uint64]uint8{}}
}

func TestAllocationCheckerLastUseReads(t *testing.T) {
	// The input is consumed by this operation: there is no later Remaining
	// obligation that could expose a wrong reload. The emitted read must fail.
	c := allocationCheckTestVM(t)
	c.values = [][]uint64{{11}, {12}}
	c.regs[0], c.regs[1] = 11, 12
	c.slots[0], c.slots[1] = 11, 12
	c.emitter.reload(0, 1)
	_ = c.operands([]int{0, 1}, []physReg{0, 1}, false)
	err := c.recordedError()
	if err == nil || !strings.Contains(err.Error(), "SSA operand v0 (including last use)") {
		t.Fatalf("wrong last-use reload: %v", err)
	}
}
func TestAllocationCheckerNonFirstSpillWord(t *testing.T) {
	c := allocationCheckTestVM(t)
	p := allocationProgram{values: []machineValue{{Class: backend.Float, Bits: 64, Words: 1}}, result: 0, resultHigh: -1, registerBits: 32}
	a := &regalloc.Residency{}
	if e := a.Reset(regalloc.Config{Registers: c.target.Registers(), ReservedSlots: 2, SlotLimit: 8}, &p, nil); e != nil {
		t.Fatal(e)
	}
	defer a.Finish()
	a.Locations()[0] = regalloc.ValueLocation{Slot: 0, SlotWords: 2}
	c.alloc = a
	c.program.Values = p.values
	c.started = true
	c.pending = machineInstruction{Dst: -1}
	c.values = [][]uint64{{11}}
	c.addLive(0)
	c.slots[0], c.slots[1] = c.part(11, 0), 12
	_ = c.end(0, -1)
	err := c.recordedError()
	if err == nil || !strings.Contains(err.Error(), "slot 1 lost live SSA v0 word 1") {
		t.Fatalf("wrong second spill word: %v", err)
	}
}
func TestAllocationCheckerResidentBackedValue(t *testing.T) {
	c := allocationCheckTestVM(t)
	p := allocationProgram{values: []machineValue{{Class: backend.General, Bits: 64, Words: 1}}, result: 0, resultHigh: -1, registerBits: 64}
	a := &regalloc.Residency{}
	if e := a.Reset(regalloc.Config{Registers: c.target.Registers(), ReservedSlots: 1, SlotLimit: 8}, &p, nil); e != nil {
		t.Fatal(e)
	}
	defer a.Finish()
	if e := a.Claim(0, regalloc.SingleRegister(0)); e != nil {
		t.Fatal(e)
	}
	a.Locations()[0] = regalloc.ValueLocation{Slot: 0, SlotWords: 1}
	c.alloc = a
	c.program.Values = p.values
	c.started = true
	c.pending = machineInstruction{Dst: -1}
	c.values = [][]uint64{{11}}
	c.addLive(0)
	c.regs[0], c.slots[0] = 12, 11
	_ = c.end(0, -1)
	err := c.recordedError()
	if err == nil || !strings.Contains(err.Error(), "RAX lost live SSA v0") {
		t.Fatalf("backing slot masked resident corruption: %v", err)
	}
}
func TestAllocationCheckerEdgeMoves(t *testing.T) {
	target := allocationCheckTestTarget(t)
	for _, bad := range []bool{false, true} {
		e := &physicalEmitter{size: func(physicalInsn) int { return 1 }}
		c := newAllocationEdgeChecker(target, e, []int{4, 5}, map[int]exportLocation{4: {Register: 0, Slot: -1}, 5: {Register: 1, Slot: -1}}, nil, []int{1, 0}, []int{0, 1}, []uint8{1, 1})
		if bad {
			e.move(1, 0)
			e.move(0, 1)
		} else {
			e.move(2, 1)
			e.move(1, 0)
			e.move(0, 2)
		}
		err := c.end()
		if bad && (err == nil || !strings.Contains(err.Error(), "label parameter")) {
			t.Fatalf("bad edge accepted: %v", err)
		}
		if !bad && err != nil {
			t.Fatal(err)
		}
	}
}
func TestAllocationCheckerSavedContents(t *testing.T) {
	target := allocationCheckTestTarget(t)
	for _, bad := range []bool{false, true} {
		ops := []allocationFrameOp{{ins: physicalInsn{Op: pSpill, A: 12, Slot: 0}, words: 1}, {ins: physicalInsn{Op: pConst, A: 12}}}
		if bad {
			ops = append(ops, allocationFrameOp{ins: physicalInsn{Op: pSpill, A: 0, Slot: 0}, words: 1})
		}
		ops = append(ops, allocationFrameOp{ins: physicalInsn{Op: pReload, A: 12, Slot: 0}, words: 1}, allocationFrameOp{ins: physicalInsn{Op: pReturn}, terminal: true})
		err := checkAllocationFrame(target, ops, 1, map[physReg]bool{12: true})
		if bad && (err == nil || !strings.Contains(err.Error(), "entry callee-saved register contents")) {
			t.Fatalf("corrupt saved slot accepted: %v", err)
		}
		if !bad && err != nil {
			t.Fatal(err)
		}
	}
}
func TestAllocationCheckerSpillInitializationJoin(t *testing.T) {
	// Only one predecessor initializes the second word; the join must retain
	// that fact rather than accepting the last predecessor visited.
	target := allocationCheckTestTarget(t)
	ops := []allocationFrameOp{{ins: physicalInsn{Op: pJumpIf}, targets: []int{3}}, {ins: physicalInsn{Op: pSpill, A: 0, Slot: 0}, words: 2}, {ins: physicalInsn{Op: pJump}, targets: []int{4}, terminal: true}, {ins: physicalInsn{Op: pSpill, A: 0, Slot: 0}, words: 1}, {ins: physicalInsn{Op: pReload, A: 1, Slot: 0}, words: 2}}
	err := checkAllocationFrame(target, ops, 2, nil)
	if err == nil || !strings.Contains(err.Error(), "slot 1 lost definitely initialized") {
		t.Fatalf("missing second word at join: %v", err)
	}
}

// A widthless baseline transit copies eight bytes even for a narrow value.
// Its unused high word may be undefined; copying it must not invent contents
// that would make a later genuinely wide reload valid.
func TestAllocationCheckerRawStorageCopies(t *testing.T) {
	target := allocationCheckTestTarget(t)
	for _, wide := range []bool{false, true} {
		words := 1
		if wide {
			words = 2
		}
		ops := []allocationFrameOp{
			{ins: physicalInsn{Op: pSpill, A: 0, Slot: 0}, words: 1},
			{ins: physicalInsn{Op: pReload, A: 64, Slot: 0}, words: 2, rawStorage: true},
			{ins: physicalInsn{Op: pSpill, A: 64, Slot: 2}, words: 2, rawStorage: true},
			{ins: physicalInsn{Op: pReload, A: 1, Slot: 2}, words: words},
		}
		err := checkAllocationFrame(target, ops, 4, nil)
		if wide && (err == nil || !strings.Contains(err.Error(), "slot 3 lost definitely initialized")) {
			t.Fatalf("wide consumption after rawcopy: %v", err)
		}
		if !wide && err != nil {
			t.Fatalf("narrow consumption after rawcopy: %v", err)
		}
	}
}

func TestAllocationCheckerTailCallFrame(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		t.Run(arch, func(t *testing.T) {
			target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
			for _, frame := range []uint64{0, 32} {
				ops := []allocationFrameOp{
					{ins: physicalInsn{Op: pFrameEnter, Imm: 32}},
					{ins: physicalInsn{Op: pCallC}},
					{ins: physicalInsn{Op: machine.OpTailCall, Imm: frame}, terminal: true},
				}
				err := checkAllocationFrame(target, ops, 0, nil)
				bad := frame == 0 && target.ReturnAddress().InRegister()
				if bad && (err == nil || !strings.Contains(err.Error(), "link register lost")) {
					t.Fatalf("unrestored link accepted: %v", err)
				}
				if !bad && err != nil {
					t.Fatalf("tail frame restore rejected: %v", err)
				}
			}
		})
	}
}

func TestAllocationCheckerMultiwordRegisterEdge(t *testing.T) {
	target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: "386"}).options(Func{ABI: abi.C}))
	src, dst := backend.VectorRegister(0), backend.VectorRegister(1)
	for _, bad := range []bool{false, true} {
		e := &physicalEmitter{size: func(physicalInsn) int { return 1 }}
		c := newAllocationEdgeChecker(target, e, []int{4}, map[int]exportLocation{4: {Register: int(src), Slot: -1}}, nil, []int{int(dst)}, []int{0}, []uint8{2})
		if !bad {
			e.append(physicalInsn{Op: machine.OpFloatMove, A: dst, B: src, Bits: 64})
		} else {
			e.append(physicalInsn{Op: machine.OpFloatSpill, A: src, Slot: 0, Bits: 64})
			e.append(physicalInsn{Op: pConst, A: 0, Imm: 7})
			e.append(physicalInsn{Op: pSpill, A: 0, Slot: 1})
			e.append(physicalInsn{Op: machine.OpFloatReload, A: dst, Slot: 0, Bits: 64})
		}
		err := c.end()
		if bad && (err == nil || !strings.Contains(err.Error(), "label parameter")) {
			t.Fatalf("corrupt second edge word accepted: %v", err)
		}
		if !bad && err != nil {
			t.Fatalf("packed FP source rejected: %v", err)
		}
	}
}

// Removing the first live value swaps the last one into its place. Check
// that we still read both words of its current slot on that same step.
func TestAllocationCheckerLiveSpillAfterRemoval(t *testing.T) {
	for _, word := range []int{0, 1} {
		c := allocationCheckTestVM(t)
		p := allocationProgram{values: []machineValue{{Class: backend.General, Bits: 64, Words: 1}, {Class: backend.Vector, Bits: 128, Words: 1}}, result: 1, resultHigh: -1, exports: []int{0}, registerBits: 64}
		a := new(regalloc.Residency)
		if err := a.Reset(regalloc.Config{Registers: c.target.Registers(), ReservedSlots: 4, SlotLimit: 8}, &p, nil); err != nil {
			t.Fatal(err)
		}
		defer a.Finish()
		c.alloc = a
		c.program.Values = p.values
		c.started = true
		c.pending = machineInstruction{Dst: -1}
		token := c.fresh()
		c.widths[token] = 128
		c.values = [][]uint64{{c.fresh()}, {token}}
		c.addLive(0)
		c.addLive(1)
		c.addLive(1)
		if len(c.live) != 2 {
			t.Fatal("duplicate live value")
		}
		a.Locations()[1] = regalloc.ValueLocation{Slot: 0, SlotWords: 2}
		c.slots[0], c.slots[1] = c.part(token, 0), c.part(token, 1)
		if err := c.flush(0, -1); err != nil {
			t.Fatal(err)
		}
		a.Consume([]int{0})
		a.Locations()[1] = regalloc.ValueLocation{Slot: 2, SlotWords: 2}
		c.slots[2], c.slots[3] = c.slots[0], c.slots[1]
		c.slots[2+word] = c.fresh()
		err := c.flush(0, -1)
		if !allocationCheckFailure(err) || !strings.Contains(err.Error(), "lost live SSA v1 word") {
			t.Fatalf("changed word %d in relocated spill: %v", word, err)
		}
	}
}
