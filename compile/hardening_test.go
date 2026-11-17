package compile

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestBlindSelectedPreservesBorrowedInput(t *testing.T) {
	const payload uint64 = 0x3141592653589793
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{}))
		words := uint8(64 / target.RegisterBits())
		p := machineProgram{Values: []machine.SelectedValue{{Bits: 64, Words: words, Constant: true, Imm: payload, Param: -1, EntrySlot: -1, EntryReg: -1}}, Instructions: []machineInstruction{{Op: mConst, Dst: 0, Imm: payload}}, Result: 0, Scopes: []machine.SelectedScope{{Start: 0, End: 1}}}
		got, err := blindSelected(p, target, bytes.NewReader(bytes.Repeat([]byte{0xa5}, 64)))
		if err != nil {
			t.Fatal(err)
		}
		if got.Values[0].Constant || got.Values[0].Imm != 0 || got.Instructions[len(got.Instructions)-1].Arithmetic != ir.OpXor {
			t.Fatalf("%s missing runtime decode: %+v", arch, got)
		}
		for _, i := range got.Instructions {
			if i.Op == mConst && i.Imm == payload {
				t.Fatal("original payload reappeared")
			}
		}
		if !p.Values[0].Constant || p.Values[0].Imm != payload || len(p.Instructions) != 1 || p.Scopes[0].End != 1 {
			t.Fatal("borrowed input was mutated")
		}
		if got.Scopes[0].End != len(got.Instructions) {
			t.Fatal("scope end not rebased")
		}
		if _, err := blindSelected(p, target, bytes.NewReader(nil)); !errors.Is(err, io.EOF) {
			t.Fatalf("random failure lost: %v", err)
		}
	}
}

func TestBlindVectorPoolWords(t *testing.T) {
	data := []byte{0x13, 0x37, 0x42, 0x24, 0x13, 0x37, 0x42, 0x24, 0x13, 0x37, 0x42, 0x24, 0x13, 0x37, 0x42, 0x24}
	p := machineProgram{Values: []machine.SelectedValue{{Class: backend.Vector, Words: 1}}, Instructions: []machineInstruction{{Op: mVector, Arithmetic: ir.OpVConst, Type: ir.Vec(4, 32), Bits: 32, Dst: 0, Data: data}}, Result: 0}
	got, err := blindSelected(p, newMachineTarget(mustTarget(t, TargetSpec{Architecture: "arm64"}).options(Func{})), bytes.NewReader(bytes.Repeat([]byte{0xa5}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Instructions) != 3 || got.Instructions[2].Arithmetic != ir.OpXor {
		t.Fatalf("missing vector decode: %+v", got.Instructions)
	}
	for _, i := range got.Instructions {
		if bytes.Equal(i.Data, data) {
			t.Fatal("unencoded vector payload retained")
		}
	}
	for n := range data {
		if got.Instructions[0].Data[n]^got.Instructions[1].Data[n] != data[n] {
			t.Fatal("vector bit pattern changed")
		}
	}
}

// Hardening borrows ordinary allocatable registers on every target, never a
// zero, link or stack register (security audit 2026-10-25, L24).
func TestHardenRegistersAreAllocatable(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, f := range []Func{{ABI: abi.C}, {ABI: abi.Go}, {ABI: abi.C, Stack: StackPolicy{Practice: abi.StackPlatform}}, {ABI: abi.Go, Context: ContextGoManaged, Stack: StackPolicy{Practice: abi.StackPlatform}}} {
			target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(f))
			registers := hardenRegisters(arch)
			for n, r := range registers {
				if !target.Registers().Contains(r) || slices.Contains(registers[:n], r) {
					t.Errorf("%s %+v: borrowed register %s (%d) is not a distinct allocatable register", arch, f, target.RegisterName(r), r)
				}
			}
		}
	}
}

// A folded displacement of +-1 decodes with an increment or decrement where
// selection would have used one, and a scale of 1 needs no multiply: neither
// carries an immediate, so neither needs a key.
func TestBlindAddressNeedsNoKeyForUnitSteps(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{}))
		w := target.RegisterBits()
		minus1 := ^uint64(0) >> (64 - w)
		for _, tc := range []struct {
			op          machine.SelectedOpcode
			scale, disp uint64
			want        machine.SelectedOpcode
		}{
			{mLoadOffset, 0, 1, mInc},
			{mLoadOffset, 0, minus1, mDec},
			{mLoadAddress, 1, 0, mBinary},
			{mLoadAddress, 1, minus1, mDec},
		} {
			if tc.want == mInc && arch != "amd64" && arch != "386" {
				tc.want = mConst
			}
			value := machine.SelectedValue{Bits: w, Words: 1, Param: -1, EntrySlot: -1, EntryReg: -1}
			p := machineProgram{
				Values:       []machine.SelectedValue{value, value, value},
				Instructions: []machineInstruction{{Op: tc.op, Bits: 8, Dst: 2, A: 0, B: 1, Imm: tc.scale, Disp: tc.disp}},
				Result:       2,
				Scopes:       []machine.SelectedScope{{Start: 0, End: 1}},
			}
			got, err := blindSelected(p, target, bytes.NewReader(bytes.Repeat([]byte{0xa5}, 64)))
			if err != nil {
				t.Fatal(err)
			}
			var ops []machine.SelectedOpcode
			for _, i := range got.Instructions {
				ops = append(ops, i.Op)
			}
			if !slices.Contains(ops, tc.want) || tc.want != mConst && slices.Contains(ops, mConst) {
				t.Errorf("%s %v scale %d disp %#x: got %v, want %v and no key", arch, tc.op, tc.scale, tc.disp, ops, tc.want)
			}
			if last := got.Instructions[len(got.Instructions)-1]; last.Op != mLoad8 || last.Disp != 0 {
				t.Errorf("%s %v: last %+v, want an unfolded 8-bit load", arch, tc.op, last)
			}
		}
	}
}
