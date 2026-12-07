package ppc64

import "github.com/moriyoshi/nyanjit/backend/machine"

// ModifiedFlags reports writes to CR0 sign/zero, XER carry, and FlagOther for
// auxiliary condition fields. FlagOther has no arithmetic result provenance.
func (e *Emitter) ModifiedFlags(ins machine.Instruction) machine.FlagMask {
	var modified machine.FlagMask
	expanded := e.inspect(ins, func(sequence []Instruction) {
		for _, native := range sequence {
			if native.writesCR0() {
				modified |= machine.FlagSign | machine.FlagZero
			}
			if native.writesCarry() {
				modified |= machine.FlagCarry
			}
			if native.Op == Mtcrf && native.Imm&0x7f != 0 || native.Op == Mcrxrx && native.Imm != 0 || native.crLogical() && native.A >= 4 {
				modified |= machine.FlagOther
			}
		}
	})
	if ins.Op == machine.OpCallC || ins.Op == machine.OpCallGo || ins.Op == machine.OpMoreStack || ins.Op == machine.OpSyscall {
		modified |= machine.FlagSign | machine.FlagZero | machine.FlagCarry
		if expanded {
			modified |= machine.FlagOther
		}
	}
	return modified
}
