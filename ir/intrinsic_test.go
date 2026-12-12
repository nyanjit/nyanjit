//go:build nyanjit_crypto

package ir

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
)

func TestIntrinsicValidation(t *testing.T) {
	good := Instruction{Op: OpIntrinsic, Bits: 32, Type: Scalar(32), Imm: uint64(intrinsic.CRC32C), Args: []int{0, 1}}
	p := Program{Instructions: []Instruction{{Op: OpConst, Bits: 32}, {Op: OpConst, Bits: 64}, good}, Result: 2}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Instruction){
		"zero":        func(i *Instruction) { i.Imm = 0 },
		"high bits":   func(i *Instruction) { i.Imm |= 1 << 63 },
		"vector":      func(i *Instruction) { i.Imm = uint64(intrinsic.SHA1Msg1) },
		"arity":       func(i *Instruction) { i.Args = []int{0} },
		"extra":       func(i *Instruction) { i.Args = []int{0, 1, 1, 1} },
		"accumulator": func(i *Instruction) { i.Args = []int{1, 0} },
		"forward":     func(i *Instruction) { i.Args = []int{0, 2} },
		"width":       func(i *Instruction) { i.Bits = 64 },
		"result":      func(i *Instruction) { i.Type = Scalar(64) },
		"unused":      func(i *Instruction) { i.B = 1 },
	} {
		p.Instructions[2] = good
		change(&p.Instructions[2])
		if err := p.Validate(); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
