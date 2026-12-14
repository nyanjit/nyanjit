//go:build nyanjit_alloc_check

package compile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/backend/regalloc"
)

func TestAllocationCheckerDefinitionWrites(t *testing.T) {
	for _, mode := range []string{"omitted", "written", "same-register", "preparation-only", "missing-high", "wide-divide", "masked-shift-same", "masked-shift-missing"} {
		t.Run(mode, func(t *testing.T) {
			c := allocationCheckTestVM(t)
			if mode == "wide-divide" {
				c.target = newMachineTarget(mustTarget(t, TargetSpec{Architecture: "386"}).options(Func{}))
			}
			p := allocationProgram{values: []machineValue{{Class: backend.General, Bits: 32, Words: 1}, {Class: backend.General, Bits: 64, Words: 1}}, result: 1, resultHigh: -1, registerBits: 64}
			if mode == "wide-divide" {
				p.registerBits, p.values[1].Words = 32, 2
			}
			a := &regalloc.Residency{}
			if e := a.Reset(regalloc.Config{Registers: c.target.Registers(), SlotLimit: 8}, &p, nil); e != nil {
				t.Fatal(e)
			}
			defer a.Finish()
			c.alloc = a
			c.program.Values = p.values
			c.values = [][]uint64{{11}, nil}
			c.regs[0], c.regs[1], c.regs[2] = 11, 12, 13
			c.widths[11] = 32
			c.pending = machineInstruction{Op: mNarrow, Dst: 1, A: 0, Imm: 32}
			c.started = true
			c.aliasGroup = regalloc.SingleRegister(0)
			c.inputCount = 1
			c.inputRegs[0] = 0
			c.resultDeclared = true
			c.resultGroup = regalloc.SingleRegister(1)
			c.resultStart = -1
			if mode == "written" {
				c.emitter.move(1, 0)
			}
			if mode == "same-register" {
				c.resultGroup = regalloc.SingleRegister(0)
			}
			if mode == "preparation-only" {
				c.emitter.constant(1, 7)
				c.beginResult()
			}
			if mode == "missing-high" {
				c.resultGroup = regalloc.Group{Registers: [2]physReg{1, 2}, Words: 2}
				c.emitter.move(1, 0)
			}
			if mode == "wide-divide" {
				c.pending = machineInstruction{Op: mDivide, Dst: 1, A: 0, B: 0, Bits: 64}
				c.resultGroup = regalloc.Group{Registers: [2]physReg{0, 2}, Words: 2}
				c.emitter.append(physicalInsn{Op: machine.OpDivide, A: 0, HighA: 2, Bits: 64})
			}
			if mode == "masked-shift-same" || mode == "masked-shift-missing" {
				if err := c.physical(physicalInsn{Op: machine.OpShiftBy, Arithmetic: opShiftLeft, Bits: 8, A: 0, B: 0, C: 2}); err != nil {
					t.Fatal(err)
				}
				c.values[0] = []uint64{c.regs[0]}
				c.stepWrites = [256]bool{}
				c.pending.Imm = 8
				c.resultGroup = regalloc.SingleRegister(0)
				if mode == "masked-shift-missing" {
					c.resultGroup = regalloc.SingleRegister(2)
				}
			}
			_ = c.end(0, -1)
			err := c.recordedError()
			bad := mode == "omitted" || mode == "preparation-only" || mode == "missing-high" || mode == "masked-shift-missing"
			if bad && (err == nil || !strings.Contains(err.Error(), "was not written")) {
				t.Fatalf("missing definition accepted: %v", err)
			}
			if !bad && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAllocationCheckerTransferWidths(t *testing.T) {
	for _, width := range []uint8{32, 64} {
		c := allocationCheckTestVM(t)
		c.regs[64] = 11
		c.widths[11] = 64
		if e := c.physical(physicalInsn{Op: machine.OpFloatMove, A: 65, B: 64, Bits: width}); e != nil {
			t.Fatal(e)
		}
		if width == 64 && c.regs[65] != 11 {
			t.Fatal("full-width identity lost")
		}
		if width == 32 && (c.regs[65] == 11 || c.width(c.regs[65]) != 32) {
			t.Fatal("truncated identity retained")
		}
	}
	c := allocationCheckTestVM(t)
	c.regs[64] = 11
	c.widths[11] = 32
	if e := c.physical(physicalInsn{Op: machine.OpFloatMove, A: 65, B: 64, Bits: 32}); e != nil {
		t.Fatal(e)
	}
	if c.regs[65] != 11 {
		t.Fatal("known narrow value changed on equal-width copy")
	}
	c.widths[11] = 64
	if e := c.physical(physicalInsn{Op: machine.OpFloatSpill, A: 64, Slot: 0, Bits: 32}); e != nil {
		t.Fatal(e)
	}
	if e := c.physical(physicalInsn{Op: machine.OpFloatReload, A: 65, Slot: 0, Bits: 64}); e != nil {
		t.Fatal(e)
	}
	if c.regs[65] == 11 {
		t.Fatal("narrow spill satisfied a wide reload")
	}
}

func TestAllocationCheckerSelectPhysicalReads(t *testing.T) {
	for _, dst := range []physReg{1, 2, 3} {
		c := allocationCheckTestVM(t)
		c.started = true
		c.pending = machineInstruction{Op: mSelect, Dst: 3, A: 0, B: 1, C: 2}
		c.values = [][]uint64{{11}, {12}, {13}, nil}
		c.regs[0], c.regs[1], c.regs[2] = 11, 12, 13
		err := c.physical(physicalInsn{Op: machine.OpSelect, A: dst, B: 0, C: 1, D: 2})
		if dst == 1 && (err == nil || !strings.Contains(err.Error(), "overwritten before its read")) {
			t.Fatalf("destructive true operand accepted: %v", err)
		}
		if dst != 1 && err != nil {
			t.Fatal(err)
		}
	}
}

func TestAllocationCheckerPredecessorState(t *testing.T) {
	for _, bad := range []string{"", "export", "destination"} {
		t.Run(bad, func(t *testing.T) {
			c := allocationCheckTestVM(t)
			c.values = [][]uint64{{11}, {12}}
			c.regs[0], c.regs[1] = 11, 12
			e := &physicalEmitter{size: func(physicalInsn) int { return 1 }}
			homes := map[int]exportLocation{0: {Register: 0, Slot: -1}, 1: {Register: 1, Slot: -1}}
			dest := []int{2, 3}
			if bad == "export" {
				homes[0] = exportLocation{Register: 1, Slot: -1}
				homes[1] = exportLocation{Register: 0, Slot: -1}
			}
			if bad == "destination" {
				dest[1] = 2
			}
			edge := newAllocationEdgeCheckerFromSnapshot(c.target, e, []int{0, 1}, homes, nil, dest, []int{0, 1}, []uint8{1, 1}, &allocationSnapshot{state: *c})
			e.move(physReg(dest[0]), physReg(homes[0].Register))
			e.move(physReg(dest[1]), physReg(homes[1].Register))
			err := edge.end()
			if bad != "" && err == nil {
				t.Fatal("corrupt predecessor/export transition accepted")
			}
			if bad == "" && err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAllocationCheckerWideStorageRoundTrip(t *testing.T) {
	for _, vector := range []bool{false, true} {
		c := allocationCheckTestVM(t)
		c.target = newMachineTarget(mustTarget(t, TargetSpec{Architecture: "386"}).options(Func{}))
		c.next = 100
		c.regs[64] = 11
		c.widths[11] = 64
		spill, reload := machine.OpFloatSpill, machine.OpFloatReload
		width := uint8(64)
		words := 2
		if vector {
			spill, reload = machine.OpVectorSpill, machine.OpVectorReload
			width = 128
			words = 4
			c.widths[11] = 128
		}
		if err := c.physical(physicalInsn{Op: spill, A: 64, Slot: 0, Bits: width}); err != nil {
			t.Fatal(err)
		}
		for k := range words {
			if c.width(c.slots[k]) != 32 {
				t.Fatalf("spill word%d width%d", k, c.width(c.slots[k]))
			}
		}
		if err := c.physical(physicalInsn{Op: reload, A: 65, Slot: 0, Bits: width}); err != nil {
			t.Fatal(err)
		}
		if c.regs[65] != 11 || c.width(c.regs[65]) != width {
			t.Fatal("wide roundtrip lost identity")
		}
		c.slots[words-1] = c.fresh()
		if err := c.physical(physicalInsn{Op: reload, A: 65, Slot: 0, Bits: width}); err != nil {
			t.Fatal(err)
		}
		if c.regs[65] == 11 {
			t.Fatal("corrupt last word accepted")
		}
	}
}

func TestAllocationCheckerKnownCalleeContract(t *testing.T) {
	for _, custom := range []bool{false, true} {
		c := allocationCheckTestVM(t)
		c.target = newMachineTarget(mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{ABI: abi.C}))
		c.pending = machineInstruction{Op: mCallC, Dst: 1, Args: []int{0}}
		if custom {
			c.pending.Effect = &abi.CallEffect{ClobberedRegisters: []string{"X0"}}
		}
		c.values = [][]uint64{{11}, nil}
		c.regs[16], c.regs[9] = 11, 12
		if err := c.physical(physicalInsn{Op: pCallC}); err != nil {
			t.Fatal(err)
		}
		if custom && c.regs[9] != 12 {
			t.Fatal("explicit known-callee preservation ignored")
		}
		if !custom && c.regs[9] == 12 {
			t.Fatal("ordinary C clobber witness ignored")
		}
		if len(c.callWitnesses) != 1 || c.callWitnesses[0].custom != custom {
			t.Fatal("missing committed call-contract metadata")
		}
	}
	target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{ABI: abi.C}))
	for _, custom := range []bool{false, true} {
		call := allocationFrameOp{ins: physicalInsn{Op: pCallGo}}
		if custom {
			call.call = &allocationCallSummary{custom: true, clobbers: []physReg{0}}
		}
		ops := []allocationFrameOp{
			{ins: physicalInsn{Op: pFrameEnter, Imm: 32}},
			call,
			{ins: physicalInsn{Op: pFrameLeave, Imm: 32}},
			{ins: physicalInsn{Op: pReturn}, terminal: true},
		}
		err := checkAllocationFrame(target, ops, 0, map[physReg]bool{19: true})
		if custom && err != nil {
			t.Fatal("frame ignored custom callee contract", err)
		}
		if !custom && err == nil {
			t.Fatal("frame did not independently clobber ordinary Go scratch")
		}
	}
}

func TestAllocationCheckerEntryAgreement(t *testing.T) {
	for _, bad := range []bool{false, true} {
		c := allocationCheckTestVM(t)
		c.values = [][]uint64{{11}}
		c.regs[0] = 11
		e := &physicalEmitter{size: func(physicalInsn) int { return 1 }}
		edge := newAllocationEdgeCheckerFromSnapshot(c.target, e, []int{0}, map[int]exportLocation{0: {Register: 0, Slot: -1}}, nil, []int{2}, []int{4}, []uint8{1}, &allocationSnapshot{state: *c})
		actual := 2
		if bad {
			actual = 3
		}
		edge.checkEntry(&allocationSnapshot{state: allocationChecker{entryHomes: map[int]exportLocation{4: {Register: actual, Slot: 4}}}})
		e.move(2, 0)
		err := edge.end()
		if bad && err == nil {
			t.Fatal("edge/initial Residency disagreement accepted")
		}
		if !bad && err != nil {
			t.Fatal(err)
		}
	}
}

func TestAllocationCheckerTransferWriteWitness(t *testing.T) {
	for _, kind := range []string{"move", "reload", "incoming", "rematerialize", "spill"} {
		for _, omit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/omit%v", kind, omit), func(t *testing.T) {
				c := allocationCheckTestVM(t)
				c.next = 100
				tok := uint64(11)
				if kind == "rematerialize" {
					tok = c.constant(7)
				}
				c.values = [][]uint64{{tok}}
				c.program.Values = []machineValue{{Class: backend.General, Bits: 64, Words: 1}}
				c.regs[0], c.regs[1], c.slots[0], c.incoming[0] = tok, tok, tok, tok
				m := &allocationMoverCheck{checker: c}
				start := m.beginTransfer()
				if !omit {
					switch kind {
					case "move":
						c.emitter.move(1, 0)
					case "reload":
						c.emitter.reload(1, 0)
					case "incoming":
						c.emitter.incomingWord(1, 0)
					case "rematerialize":
						c.emitter.constant(1, 7)
					case "spill":
						c.emitter.spill(0, 0)
					}
				}
				if kind == "spill" {
					m.checkSpill(0, 0, start)
				} else {
					m.checkTransfer(0, regalloc.SingleRegister(1), start)
				}
				err := c.recordedError()
				if omit && (err == nil || !strings.Contains(err.Error(), "did not write")) {
					t.Fatalf("stale correct token accepted without %s: %v", kind, err)
				}
				if !omit && err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestAllocationCheckerWideLiteralIdentity(t *testing.T) {
	c := allocationCheckTestVM(t)
	lo := make([]byte, 16)
	hi := make([]byte, 16)
	hi[12] = 1
	if err := c.physical(physicalInsn{Op: machine.OpLiteralLoad, A: 64, Bits: 128, Data: lo}); err != nil {
		t.Fatal(err)
	}
	if err := c.physical(physicalInsn{Op: machine.OpLiteralLoad, A: 65, Bits: 128, Data: hi}); err != nil {
		t.Fatal(err)
	}
	if c.regs[64] == c.regs[65] {
		t.Fatal("different high literal words share identity")
	}
	tok := c.regs[65]
	if err := c.physical(physicalInsn{Op: machine.OpVectorMove, A: 66, B: 65, Bits: 64}); err != nil {
		t.Fatal(err)
	}
	if c.regs[66] == tok {
		t.Fatal("narrow copy retained wide literal identity")
	}
}

func TestAllocationCheckerKnownWordComposition(t *testing.T) {
	c := allocationCheckTestVM(t)
	c.target = newMachineTarget(mustTarget(t, TargetSpec{Architecture: "386"}).options(Func{}))
	low, high := c.constant(0x1234), c.constant(1)
	full := c.combine([]uint64{low, high})
	if c.width(full) != 33 || c.part(full, 0) != low || c.part(full, 1) != high {
		t.Fatal("numeric pair lost its word positions")
	}
	if c.transfer(full, 32) == full {
		t.Fatal("nonzero high word survived a narrow copy")
	}
	zero := c.constant(0)
	if c.combine([]uint64{zero, zero}) != zero {
		t.Fatal("wide numeric zero differs from the same literal bits")
	}
	if c.part(c.constant(1), 1) != zero {
		t.Fatal("known narrow value acquired a nonzero high word")
	}
	narrow := c.fresh()
	c.widths[narrow] = 12
	if c.part(narrow, 1) != zero {
		t.Fatal("proved narrow symbolic value acquired a nonzero high word")
	}
}

// TestAllocationCheckerSlotHomeWidth covers a block beginning with an FP
// reload of a stack-resident Var. A binary32 reload must preserve a 32-bit
// home, but it must still lose the high bits of a binary64 home.
func TestAllocationCheckerSlotHomeWidth(t *testing.T) {
	target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{ABI: abi.C}))
	for _, bits := range []uint8{32, 64, 0} {
		plan := &machine.HomePlan{Slots: []int{0}, Words: []int{1}, Regions: map[int]map[int]machine.Home{0: {0: {Slot: 0, Register: -1, Bits: bits}}}}
		c := newAllocationChecker(machineProgram{HomePlan: plan}, target, allocationCheckTestVM(t).emitter, nil)
		r := backend.VectorRegister(29)
		if err := c.physical(physicalInsn{Op: machine.OpFloatReload, A: r, Bits: 32, Slot: 0}); err != nil {
			t.Fatal(err)
		}
		if same := c.regs[r] == c.homes[0][0]; same != (bits == 32) {
			t.Errorf("home width %d: reload preserved token = %v", bits, same)
		}
	}
}

// The flag-preserving x86 add uses LEA and can overwrite either input.
// Ordinary binary operations copy the left input before reading the right.
func TestAllocationCheckerBinaryOverlap(t *testing.T) {
	for _, arch := range []string{"386", "amd64", "arm64"} {
		c := allocationCheckTestVM(t)
		c.target = newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		c.started = true
		c.resultStart = -1 // also cover the 386 multi-instruction path
		for _, tc := range []struct {
			dst            physReg
			preserve, same bool
		}{
			{0, false, false}, {1, false, false}, {2, false, false}, {1, true, false}, {1, false, true},
		} {
			c.regs[0], c.regs[1] = 11, 12
			if tc.same {
				c.regs[1] = 11
			}
			p := physicalInsn{Op: machine.OpBinary, Arithmetic: op.OpAdd, A: tc.dst, B: 0, C: 1, Bits: 32, PreserveFlags: tc.preserve}
			err := c.physicalReads(p)
			want := arch != "arm64" && tc.dst == 1 && !tc.preserve && !tc.same
			if (err != nil) != want {
				t.Errorf("%s %+v: %v, want error %v", arch, tc, err, want)
			}
		}
	}
}

func TestAllocationCheckerPairExit(t *testing.T) {
	for low := physReg(0); low < 4; low++ {
		for high := physReg(0); high < 4; high++ {
			if low == high {
				continue
			}
			e := pairTestEmitter()
			if _, _, err := e.finishPair(low, high, 0, 2, 3); err != nil {
				t.Fatalf("source (%d,%d): %v", low, high, err)
			}
		}
	}
	for _, code := range [][]physicalInsn{
		{{Op: pMove, A: 0, B: 2}, {Op: pMove, A: 2, B: 0}},
		{{Op: pSpill, A: 2, Slot: 3}, {Op: pMove, A: 2, B: 0}, {Op: pReload, A: 0, Slot: 2}},
		{{Op: pSpill, A: 2, Slot: 3}, {Op: pMove, A: 2, B: 0}},
	} {
		if err := checkPairExit(code, 2, 0, 0, 2, 3, 4); err == nil {
			t.Errorf("accepted broken swap: %v", code)
		}
	}
}

func TestAllocationCheckerOnlineCallSummaries(t *testing.T) {
	target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{ABI: abi.C}))
	custom := &abi.CallEffect{ClobberedRegisters: []string{"X19"}}
	selected := machineProgram{Instructions: []machineInstruction{
		{Op: mCallC, Effect: custom}, {Op: mMove}, {Op: mCallGo}, {Op: mSyscall},
	}}
	for _, tc := range []struct {
		name string
		ops  []machine.Opcode
	}{
		{"ordered", []machine.Opcode{pCallC, pMove, pCallGo, pSyscall}},
		{"swapped", []machine.Opcode{pCallGo, pCallC, pSyscall}},
		{"missing", []machine.Opcode{pCallC, pCallGo}},
		{"extra", []machine.Opcode{pCallC, pCallGo, pSyscall, pSyscall}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := physicalProgram{code: newPhysicalCode(len(tc.ops), 0)}
			for i, op := range tc.ops {
				p.code.add(&machine.Instruction{Op: op}, 4*i)
			}
			err := p.checkOnlineCalls(target, &selected)
			if tc.name != "ordered" {
				if !allocationCheckFailure(err) || len(p.allocationCalls()) != 0 {
					t.Fatalf("error %v, witnesses %v", err, p.allocationCalls())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			calls := p.allocationCalls()
			if len(calls) != 3 || !calls[0].custom || calls[1].custom || calls[2].custom || !slices.Contains(calls[0].clobbers, 19) || !slices.Contains(calls[0].clobbers, 30) {
				t.Fatalf("unexpected call witnesses %v", calls)
			}
		})
	}
}
