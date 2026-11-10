package ppc64

import (
	"slices"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func TestReverseBytesPOWER10Encoding(t *testing.T) {
	if Brd != 127 || Brw != 128 || Brh != 129 {
		t.Fatal("opcode values differ from the approved declarations")
	}
	// LLVM 19 llvm-mc -triple=powerpc64le -mcpu=pwr10 -show-encoding.
	for _, test := range []struct {
		ins  Instruction
		word uint32
		text string
	}{
		{Instruction{Op: Brd, A: 3, B: 4}, 0x7c830176, "brd r3, r4"},
		{Instruction{Op: Brw, A: 5, B: 6}, 0x7cc50136, "brw r5, r6"},
		{Instruction{Op: Brh, A: 7, B: 8}, 0x7d0701b6, "brh r7, r8"},
	} {
		word, err := Encode(test.ins)
		if err != nil || word != test.word {
			t.Fatalf("%+v: %#x, %v; want %#x", test.ins, word, err, test.word)
		}
		text := NewTextAssembler()
		if err := text.Visit(test.ins); err != nil || !strings.Contains(text.Text(), test.text) || text.AssembledSize() != 4 {
			t.Fatalf("text: %q, %v", text.Text(), err)
		}
		for _, invalid := range []Instruction{
			{Op: test.ins.Op, A: 32}, {Op: test.ins.Op, B: 32}, {Op: test.ins.Op, Record: true},
		} {
			bytes := NewByteAssembler()
			if err := bytes.Visit(invalid); err == nil || bytes.AssembledSize() != 0 {
				t.Fatalf("accepted invalid: %+v", invalid)
			}
		}
	}
}

func TestReverseBytesCPUExpansion(t *testing.T) {
	for _, cpu := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		e := testFlagEmitter(t, cpu)
		for _, w := range []uint8{16, 32, 64} {
			for _, source := range []backend.Register{3, 4} {
				ins := machine.Instruction{Op: machine.OpReverseBytes, Bits: w, A: 3, B: source}
				seq, err := e.Expand(ins, 100)
				if err != nil || e.Size(ins) != 4*len(seq) {
					t.Fatalf("%s %+v: %+v, %v", cpu, ins, seq, err)
				}
				if e.ModifiedFlags(ins) != 0 || e.FlagFacts(ins).Modified != 0 || len(e.SpecialWrites(ins)) != 0 {
					t.Fatal("byte reversal must preserve CR and XER")
				}
				if cpu == abi.PPC64Power10 {
					want := Brd
					count := 1
					if w < 64 {
						count = 2
						want = Brw
						if w == 16 {
							want = Brh
						}
					}
					if len(seq) != count || seq[0].Op != want || !slices.Equal(e.ImplicitWrites(ins), []backend.Register{3}) {
						t.Fatalf("POWER10 %+v: %+v writes %v", ins, seq, e.ImplicitWrites(ins))
					}
				} else {
					for _, native := range seq {
						if native.Op == Brd || native.Op == Brw || native.Op == Brh {
							t.Fatal("POWER10 opcode on an older CPU")
						}
					}
				}
				for i, native := range seq {
					if native.PC != 100+4*i {
						t.Fatal("incorrect PC")
					}
					if _, err := Encode(native); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		for _, bad := range []machine.Instruction{
			{Op: machine.OpReverseBytes, Bits: 8, A: 3, B: 4},
			{Op: machine.OpReverseBytes, Bits: 64, A: 11, B: 4},
			{Op: machine.OpReverseBytes, Bits: 64, A: 3, B: 12},
			{Op: machine.OpReverseBytes, Bits: 64, A: 32, B: 4},
		} {
			if _, err := e.Expand(bad, 0); err == nil || e.Size(bad) != 0 {
				t.Fatalf("accepted %+v", bad)
			}
		}
	}
}
