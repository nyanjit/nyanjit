//go:build !nyanjit_crypto

package arm64

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

func cryptoInstruction(machine.Instruction) bool              { return false }
func (e *ByteAssembler) emitCrypto(machine.Instruction) error { return machine.ErrUnsupportedOperation }
func (e *TextAssembler) emitCrypto(machine.Instruction) error { return machine.ErrUnsupportedOperation }
func cryptoSize(machine.Instruction, abi.ResolvedCPU) int     { return 0 }

type cryptoCPU struct{}

func (*cryptoCPU) set(abi.ResolvedCPU) {}
