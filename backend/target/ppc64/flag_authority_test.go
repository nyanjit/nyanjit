package ppc64

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// legacyWritesFlags is the independent pre-consolidation boolean oracle.
func (e *Emitter) legacyWritesFlags(ins machine.Instruction) bool {
	for _, resource := range e.SpecialWrites(ins) {
		if resource.Class == machine.ResourceConditionField || resource.Class == machine.ResourceIntegerStatus {
			return true
		}
	}
	return false
}
func TestModifiedMaskMatchesTargetFactsAndLegacyWriters(t *testing.T) {
	mismatches := map[machine.Opcode]int{}
	for _, cpu := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		e := testFlagEmitter(t, cpu)

		for code := machine.Opcode(0); code < 128; code++ {
			for arithmetic := op.Opcode(0); arithmetic < 180; arithmetic++ {
				for _, width := range []uint8{0, 8, 16, 32, 64} {
					for _, preserved := range []bool{false, true} {
						for _, imm := range []uint64{0, 1, 2, 7, 8, 15, 16, 31, 32, 63, 64, 0x80, ^uint64(0)} {
							ins := machine.Instruction{Op: code, Arithmetic: arithmetic, Bits: width, PreserveFlags: preserved, Imm: imm, A: 3, B: 4, C: 5, D: 6, E: 7, CarryMode: machine.CarryMode(imm % 4)}
							if (ins.Op == machine.OpNarrow || ins.Op == machine.OpSignExtend) && !preserved {
								ins.FlagRequest = machine.FlagZero
							}
							got := e.ModifiedFlags(ins)
							if got & ^(machine.FlagSign|machine.FlagZero|machine.FlagCarry|machine.FlagOther) != 0 {
								t.Fatalf("unknown writer bit: %v", got)
							}
							if want := e.FlagFacts(ins).Modified; got & ^machine.FlagOther != want {
								t.Fatalf("%+v: mask %v, precise facts %v", ins, got, want)
							}
							// The former boolean missed some writers and overclaimed some flag-free
							// forms. Preserve its behavior where it was accurate, and explicitly
							// bound the corrections instead of hiding them in a broad exemption.
							if (got != 0) != e.legacyWritesFlags(ins) {
								if !(ins.Op == machine.OpCallC || ins.Op == machine.OpCallGo || ins.Op == machine.OpSyscall) {
									t.Fatalf("unexplained legacy difference: %+v mask %v", ins, got)
								}
								mismatches[code]++
							}
						}
					}
				}
			}
		}
	}

	t.Logf("legacy boolean corrections by opcode: %v", mismatches)
}

func TestAuxiliaryFlagMaskPreservesLiveArithmeticFlags(t *testing.T) {
	for _, cpu := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		e := testFlagEmitter(t, cpu)
		auxiliary := machine.Instruction{Op: machine.OpJumpIf, Condition: machine.BranchCarry}
		if mask := e.ModifiedFlags(auxiliary); mask != machine.FlagOther {
			t.Fatalf("auxiliary writer: %v", mask)
		}
		makeStream := func(code []machine.Instruction) *machine.Stream {
			s := machine.NewStream(machine.StreamOptions{Size: e.Size, ModifiedFlags: e.ModifiedFlags, FlagFacts: e.FlagFacts})
			for _, i := range code {
				s.AppendMeasured(i, e.Size(i), e.ModifiedFlags(i))
			}
			return s
		}
		add := machine.Instruction{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 64, A: 3, B: 3, C: 4}
		s := makeStream([]machine.Instruction{add, auxiliary, {Op: machine.OpReturn}})
		if !s.FlagsClobbered() || s.ModifiedFlagsAt(1) != machine.FlagOther || !s.ChangesFlags(auxiliary) {
			t.Fatal("measured auxiliary writer disappeared")
		}
		if err := elideDeadFlags(s, []int{s.PC() - 4}, []bool{true}); err != nil {
			t.Fatal(err)
		}
		if s.Instructions()[0].PreserveFlags {
			t.Fatal("auxiliary carry reader lost its producer")
		}
		// The loop exit reads DEC's carry via an auxiliary CR field. CTR fusion
		// must retain the DEC/branch and may not treat FlagOther as a carry kill.
		auxiliary.Imm = 1
		s = makeStream([]machine.Instruction{{Op: machine.OpDec, Bits: 64, A: 3, B: 3}, {Op: machine.OpJumpIf, Condition: op.BranchNotEqual}, auxiliary, {Op: machine.OpReturn}})
		if _, _, err := fuseLoops(s, []int{0, s.PC() - 4}, []bool{true, true}); err != nil {
			t.Fatal(err)
		}
		for _, i := range s.Instructions() {
			if i.Op == machine.OpLoop || i.Op == machine.OpSetCount {
				t.Fatal("fused loop with live carry across an auxiliary writer")
			}
		}
	}
}

func TestOtherFlagRequestIsRejected(t *testing.T) {
	e := testFlagEmitter(t, abi.PPC64Power10)
	for _, code := range []machine.Opcode{machine.OpNarrow, machine.OpSignExtend} {
		ins := machine.Instruction{Op: code, A: 3, B: 4, Imm: 16, FlagRequest: machine.FlagOther}
		if _, err := e.Expand(ins, 0); err == nil || e.Size(ins) != 0 {
			t.Fatal("writer-only bit accepted as arithmetic request")
		}
	}
	// A field the operation does not consume retains its established contract.
	ins := machine.Instruction{Op: machine.OpMove, A: 3, B: 4, FlagRequest: machine.FlagOther}
	if _, err := e.Expand(ins, 0); err != nil {
		t.Fatal("unused request field was validated")
	}
}
