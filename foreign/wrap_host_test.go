//go:build (linux && (386 || amd64 || arm64 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package foreign

import (
	"errors"
	"runtime"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// wrapSaved returns the registers a wrapper's instructions save and whether
// they open a frame.
func wrapSaved(ins []machine.Instruction) (saved []machine.Instruction, framed bool) {
	for _, i := range ins {
		switch i.Op {
		case machine.OpSpill, machine.OpSaveCFloat, machine.OpSaveCVector, machine.OpSaveCondition:
			saved = append(saved, machine.Instruction{Op: i.Op, A: i.A})
		case machine.OpFrameEnter:
			framed = true
		}
	}
	return saved, framed
}

// TestWrapSavesDeclared checks that a wrapper saves exactly the registers
// fn's effect declares clobbered that the C convention preserves, one of
// each kind per target, and that an fn declaring only registers a C call
// clobbers anyway, or no effect, gets the jump.
func TestWrapSavesDeclared(t *testing.T) {
	sig := abi.Signature{Params: []abi.Word{{Bits: 64}}, Results: []abi.Word{{Bits: 64}}}
	if runtime.GOARCH == "386" {
		sig = abi.Signature{Params: []abi.Word{{Bits: 32}}, Results: []abi.Word{{Bits: 32}}}
	}
	type declared struct {
		general, float, special []string
		want                    []machine.Instruction
		pushed                  []backend.Register // 386
		framed                  bool
	}
	spill := func(r backend.Register) machine.Instruction { return machine.Instruction{Op: machine.OpSpill, A: r} }
	float := func(r backend.Register) machine.Instruction {
		return machine.Instruction{Op: machine.OpSaveCFloat, A: r}
	}
	cases := map[string][]declared{
		"arm64": {
			{general: []string{"X28", "X21"}, float: []string{"V9"}, want: []machine.Instruction{spill(28), spill(21), float(9)}, framed: true},
			{general: []string{"X29"}, framed: true},
			{general: []string{"X3", "X17", "X30"}, float: []string{"V0", "V16"}},
		},
		"amd64": {
			{general: []string{"RBP", "R14"}, want: []machine.Instruction{spill(5), spill(14)}, framed: true},
			{general: []string{"R10", "R11"}, float: []string{"XMM15"}},
		},
		"386": {
			{general: []string{"EBP"}, pushed: []backend.Register{5}, framed: true},
			{general: []string{"EDI", "EBX", "EDI"}, pushed: []backend.Register{3, 7}, framed: true},
			{general: []string{"ECX", "EDX"}},
		},
		"riscv64": {
			{general: []string{"X8", "X9", "X27"}, float: []string{"F27"}, want: []machine.Instruction{spill(8), spill(9), spill(27), float(27)}, framed: true},
			{general: []string{"X5", "X31"}, float: []string{"F0"}},
		},
		"loong64": {
			{general: []string{"R22", "R23", "R30"}, float: []string{"F31"}, want: []machine.Instruction{spill(22), spill(23), spill(30), float(31)}, framed: true},
			{general: []string{"R12", "R19"}, float: []string{"F0"}},
		},
		"ppc64le": {
			{general: []string{"R29", "R31"}, float: []string{"F14", "V20"}, special: []string{"CR3"},
				want: []machine.Instruction{spill(29), spill(31), float(14), {Op: machine.OpSaveCondition}, {Op: machine.OpSaveCVector, A: 20}}, framed: true},
			{general: []string{"R11", "R12"}, float: []string{"F0", "V0"}, special: []string{"CR0"}},
		},
	}[runtime.GOARCH]
	for _, c := range cases {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: sig})
		if err != nil {
			t.Fatal(err)
		}
		effect.ClobberedRegisters = append(effect.ClobberedRegisters, c.general...)
		effect.ClobberedFPRegisters = append(effect.ClobberedFPRegisters, c.float...)
		effect.ClobberedSpecialRegisters = append(effect.ClobberedSpecialRegisters, c.special...)
		fn, err := New(0x1000, sig, &effect)
		if err != nil {
			t.Fatal(err)
		}
		ins, pushed, _, err := wrapInstructions(hostWrapTarget(), fn)
		if err != nil {
			t.Fatal(err)
		}
		saved, framed := wrapSaved(ins)
		same := slices.EqualFunc(saved, c.want, func(x, y machine.Instruction) bool { return x.Op == y.Op && x.A == y.A })
		if !same || framed != c.framed || !slices.Equal(slices.Sorted(pushed.All()), c.pushed) {
			t.Errorf("%v %v %v: saves %v, pushes %v, framed %v; want %v, %v, %v", c.general, c.float, c.special, saved, pushed, framed, c.want, c.pushed, c.framed)
		}
		if !framed && (len(ins) != 2 || ins[1].Op != machine.OpJumpRegister) {
			t.Errorf("%v: %v, want the jump to fn", c.general, ins)
		}
		if _, _, err := wrapCode(fn); err != nil {
			t.Errorf("%v: %v", c.general, err)
		}
	}
	fn, err := New(0x1000, sig, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ins, _, _, err := wrapInstructions(hostWrapTarget(), fn); err != nil || len(ins) != 2 || ins[1].Op != machine.OpJumpRegister {
		t.Errorf("no effect: %v, %v; want the jump to fn", ins, err)
	}
}

// TestWrapRefusesUnrestorable checks the registers no wrapper restores.
func TestWrapRefusesUnrestorable(t *testing.T) {
	sig := abi.Signature{Params: []abi.Word{{Bits: 32}}, Results: []abi.Word{{Bits: 32}}}
	for _, name := range hostWrapTarget().unrestorable {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: sig})
		if err != nil {
			t.Fatal(err)
		}
		effect.ClobberedRegisters = append(effect.ClobberedRegisters, name)
		fn, err := New(0x1000, sig, &effect)
		if err != nil {
			t.Fatal(err)
		}
		if _, code, err := Wrap(fn); !errors.Is(err, backend.ErrInvalidFunction) || code != nil {
			t.Errorf("%s: %v, %v; want ErrInvalidFunction", name, code, err)
		}
	}
}
