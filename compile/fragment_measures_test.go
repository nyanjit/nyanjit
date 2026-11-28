package compile

import (
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestFragmentMeasureKeepsSizesWithoutTruncation(t *testing.T) {
	limit := int(unmeasuredFragment >> 4)
	for _, size := range []int{0, 1, 32, 65536, limit - 1} {
		for mask := machine.FlagMask(0); mask < 16; mask++ {
			m := measureFragment(size, mask)
			if m == unmeasuredFragment || int(m>>4) != size || machine.FlagMask(m&15) != mask {
				t.Fatalf("size %d, mask %v: measure %d", size, mask, m)
			}
		}
	}
	for _, size := range []int{-1, limit, int(^uint(0) >> 1)} {
		if measureFragment(size, machine.FlagZero) != unmeasuredFragment {
			t.Fatalf("size %d did not fall back", size)
		}
	}
	if measureFragment(4, machine.FlagMask(16)) != unmeasuredFragment {
		t.Fatal("unknown flags did not fall back")
	}
}

func TestMeasuredFragmentAppendRemeasuresRewrites(t *testing.T) {
	for _, mode := range []string{"unchanged", "unknown", "long", "far", "harden"} {
		t.Run(mode, func(t *testing.T) {
			queries := 0
			e := &physicalEmitter{size: func(ins physicalInsn) int {
				queries++
				if ins.Long || ins.Far {
					return 8
				}
				return 4
			}}
			ins := physicalInsn{Op: pMove}
			m := measureFragment(4, 0)
			switch mode {
			case "unknown":
				m = unmeasuredFragment
			case "long":
				e.longJump, ins.Op = true, pJump
			case "far":
				e.longJumpIf, e.farJumpIf, ins.Op, ins.Long = true, true, pJumpIf, true
			case "harden":
				e.hardenComparisons, ins.Op = true, pCompareImmediate
				e.hardenRegisters = [3]physReg{1, 2, 3}
			}
			e.appendMeasured(ins, m)
			if e.hardenErr != nil {
				t.Fatal(e.hardenErr)
			}
			if mode == "unchanged" {
				if queries != 0 || e.machineStream().PC() != 4 {
					t.Fatal("unchanged instruction was remeasured")
				}
			} else if queries == 0 {
				t.Fatal("rewrite reused stale measurements")
			}
			if (mode == "long" || mode == "far") && e.machineStream().PC() != 8 {
				t.Fatal("branch form kept its old size")
			}
			if mode == "harden" && len(e.machineStream().Instructions()) < 2 {
				t.Fatal("comparison was not blinded")
			}
		})
	}
}

func TestFragmentMeasurePreservesAuxiliaryFlagWriters(t *testing.T) {
	e := &physicalEmitter{size: func(physicalInsn) int { return 4 }, modifiedFlags: func(physicalInsn) machine.FlagMask { return machine.FlagOther }, flagFacts: func(physicalInsn) flagState { return flagState{} }}
	e.append(physicalInsn{Op: pJumpIf})
	p, err := e.bodyBare(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	measure := p.fragmentMeasure(0)
	if onlineAllocation {
		if measure != unmeasuredFragment {
			t.Fatal("expired Online source")
		}
		return
	}
	if measure == unmeasuredFragment || machine.FlagMask(measure&15) != machine.FlagOther {
		t.Fatal("auxiliary writer did not use measured append")
	}
	out := &physicalEmitter{size: func(physicalInsn) int { t.Fatal("measured append remeasured"); return 0 }}
	out.appendMeasured(physicalInsn{Op: pJumpIf}, measure)
	if !out.machineStream().FlagsClobbered() || out.machineStream().ModifiedFlagsAt(0) != machine.FlagOther {
		t.Fatal("measured writer disappeared")
	}
}

func TestFinishedUnitsDoNotRetainFragmentStreams(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: reads the SSA unit's fragment stream
	for _, arch := range []string{"386", "amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
		target, err := NewTarget(TargetSpec{Architecture: arch, Tier: TierOptimized})
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range []*ir.Program{codegenSum(t, 32, false), {Instructions: []ir.Instruction{{Op: ir.OpConst, Bits: 32, Imm: 7}}, Result: 0}} {
			u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
			if err != nil {
				t.Fatalf("%s: %v", arch, err)
			}
			if u.physical.fragmentStream != nil {
				t.Fatalf("%s: finished unit retains a fragment stream", arch)
			}
		}
	}
}

func TestFragmentMeasuresAreBudgetedAndReleased(t *testing.T) {
	var b controlBuffers
	b.fragmentMeasures = make([][]fragmentMeasure, 3)
	b.arenas.measures = make([]fragmentMeasure, 100)
	old := b.arenas.measures
	b.fragmentMeasures[0] = old[:10]
	want := bufferBytes(b.fragmentMeasures) + bufferBytes(old)
	if got, big := b.retained(scratchBufferLimit); got != want || big {
		t.Fatalf("retained %d, large %v; want %d", got, big, want)
	}
	b.release(true)
	if len(b.fragmentMeasures) != 0 || b.fragmentMeasures[:cap(b.fragmentMeasures)][0] != nil {
		t.Fatal("expired fragment measures retained their arena")
	}
	for _, m := range old {
		if m != unmeasuredFragment {
			t.Fatal("expired measurement was not poisoned")
		}
	}
	s := recurringScratch()
	s.control.arenas.measures = make([]fragmentMeasure, scratchTotalLimit/int(unsafe.Sizeof(fragmentMeasure(0)))+1)
	total, _ := s.control.retained(scratchTotalLimit)
	s.trimTotalBudget(total, 0)
	if s.control.arenas.measures != nil {
		t.Fatal("measurement arena escaped the total scratch budget")
	}
}

func TestPOWERFragmentsReuseAuxiliaryMaskMeasurements(t *testing.T) {
	for _, level := range []string{"power8", "power9", "power10"} {
		options := mustTarget(t, TargetSpec{Architecture: "ppc64le", CPU: abi.CPUProfile{Level: level}}).options(Func{})
		source := new(physicalEmitter)
		if !initPPC64MachineEmitter(source, options) {
			t.Fatal("POWER emitter")
		}
		source.append(physicalInsn{Op: machine.OpJumpIf, Condition: machine.BranchCarry})
		program, err := source.bodyBare(0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if onlineAllocation {
			continue
		}
		m := program.fragmentMeasure(0)
		if m == unmeasuredFragment || machine.FlagMask(m&15) != machine.FlagOther {
			t.Fatalf("%s: auxiliary writer did not cache", level)
		}
		out := new(physicalEmitter)
		if !initPPC64MachineEmitter(out, options) {
			t.Fatal("POWER emitter")
		}
		out.size = func(physicalInsn) int { t.Fatal("POWER measured append queried size"); return 0 }
		out.modifiedFlags = func(physicalInsn) machine.FlagMask { t.Fatal("POWER measured append queried flags"); return 0 }
		out.flagFacts = func(physicalInsn) flagState { t.Fatal("POWER measured append queried provenance"); return flagState{} }
		out.appendMeasured(program.code.at(0), m)
		if !out.flagsClobbered() || out.machineStream().ModifiedFlagsAt(0) != machine.FlagOther {
			t.Fatal("measured POWER writer disappeared")
		}
	}
}
