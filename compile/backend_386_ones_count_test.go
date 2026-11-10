package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	target386 "github.com/moriyoshi/nyanjit/backend/target/i386"
)

// TestI386OnesCountSize checks the constant size compile gives OpOnesCount
// against a popcnt-profiled assembler, for every width and register pair,
// and that both stack practices' size functions report it.
func TestI386OnesCountSize(t *testing.T) {
	profile, err := (abi.CPUProfile{Level: "i686", Extensions: []string{"popcnt"}}).Resolved("386")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []uint8{8, 16, 32} {
		for d := backend.Register(0); d < 8; d++ {
			for s := backend.Register(0); s < 8; s++ {
				a := target386.NewByteAssembler(abi.StackNoUse).WithCPU(profile)
				a.OnesCount(w, d, s)
				if a.Err() != nil || a.AssembledSize() != i386OnesCountSize {
					t.Fatalf("OnesCount(%d, %d, %d): %d bytes, %v; want %d", w, d, s, a.AssembledSize(), a.Err(), i386OnesCountSize)
				}
				ins := machine.Instruction{Op: machine.OpOnesCount, Bits: w, A: d, B: s}
				for stack, size := range i386PopcntSizeFuncs {
					if got := size(ins); got != i386OnesCountSize {
						t.Fatalf("stack %d: size %d", stack, got)
					}
				}
			}
		}
	}
	if got := i386PopcntSizeFuncs[0](machine.Instruction{Op: machine.OpOnesCount, Bits: 64, A: 0, B: 1}); got != 0 {
		t.Fatalf("64-bit OnesCount sized %d", got)
	}
}
