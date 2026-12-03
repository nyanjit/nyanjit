package arm64

import (
	"fmt"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"golang.org/x/arch/arm64/arm64asm"
)

// TestSpillPair checks STP and LDP against the decoder and the text form,
// as the two single spills or reloads address the slots, up to STP's reach
// of 63 words, and the rejected operands.
func TestSpillPair(t *testing.T) {
	for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
		for _, homes := range []int{0, 3} {
			for _, slot := range []int{-1, 0, 1, 58, 59, 60, 61, 62, 63, 64} {
				words := slot
				base, baseText := "x8", "X8"
				if stack == abi.StackPlatform {
					words += 1 + homes
					base, baseText = "sp", "SP"
				}
				for _, load := range []bool{false, true} {
					name, gnu := "stp", "stp"
					if load {
						name, gnu = "ldp", "ldp"
					}
					t.Run(fmt.Sprint(name, "/", stack, "/", homes, "/", slot), func(t *testing.T) {
						e, x := NewByteAssembler(stack, homes), NewTextAssembler(stack, homes)
						if load {
							e.ReloadPair(19, 20, slot)
							x.ReloadPair(19, 20, slot)
						} else {
							e.SpillPair(19, 20, slot)
							x.SpillPair(19, 20, slot)
						}
						raw := e.Bytes()
						if slot < 0 || words > 63 {
							if e.Err() == nil || len(raw) != 0 || x.Err() == nil {
								t.Fatalf("out of reach: %x, %v, %v", raw, e.Err(), x.Err())
							}
							return
						}
						if e.Err() != nil || len(raw) != 4 || x.Err() != nil {
							t.Fatalf("pair: %x, %v, %v", raw, e.Err(), x.Err())
						}
						ins, err := arm64asm.Decode(raw)
						if err != nil {
							t.Fatal(err)
						}
						want := fmt.Sprintf("%s x19, x20, [%s,#%d]", gnu, base, words*8)
						if words == 0 {
							want = fmt.Sprintf("%s x19, x20, [%s]", gnu, base)
						}
						if got := arm64asm.GNUSyntax(ins); got != want {
							t.Errorf("decoded %q, want %q", got, want)
						}
						if got, want := x.Text(), fmt.Sprintf("0000  %s X19, X20, [%s, #%d]\n", name, baseText, words*8); got != want {
							t.Errorf("text %q, want %q", got, want)
						}
						// The singles address the same slots.
						s := NewByteAssembler(stack, homes)
						if load {
							s.Reload(19, slot)
							s.Reload(20, slot+1)
						} else {
							s.Spill(19, slot)
							s.Spill(20, slot+1)
						}
						first, _ := arm64asm.Decode(s.Bytes()[:4])
						second, _ := arm64asm.Decode(s.Bytes()[4:])
						if a, b := fmt.Sprint(first.Args[1]), fmt.Sprint(ins.Args[2]); a != b {
							t.Errorf("first slot %s, pair %s", a, b)
						}
						if second.Args[1] == nil {
							t.Errorf("second single: %v", second)
						}
					})
				}
			}
		}
	}
	for _, c := range []struct {
		name          string
		first, second backend.Register
		load, ok      bool
	}{
		{"stp one register", 3, 3, false, true},
		{"ldp one register", 3, 3, true, false},
		{"stp zero register", 31, 0, false, true},
		{"stp vector register", 32, 0, false, false},
		{"ldp vector register", 0, 32, true, false},
	} {
		e := NewByteAssembler(abi.StackPlatform, 0)
		if c.load {
			e.ReloadPair(c.first, c.second, 0)
		} else {
			e.SpillPair(c.first, c.second, 0)
		}
		if ok := e.Err() == nil && len(e.Bytes()) == 4; ok != c.ok {
			t.Errorf("%s: accepted %v, want %v (%v)", c.name, ok, c.ok, e.Err())
		}
	}
}
