package arm64

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

func profileLSE(p abi.ResolvedCPU) bool {
	if p.Architecture() != "" && p.Architecture() != "arm64" {
		panic("arm64: foreign CPU architecture")
	}
	return p.Has("lse")
}

func profileRCPC(p abi.ResolvedCPU) bool { return p.Has("lrcpc") }

// WithCPU selects an immutable arm64 contract, or the zero baseline.
// It panics before changing the assembler if profile belongs to another
// architecture. Reset retains the selected contract.
func (e *ByteAssembler) WithCPU(profile abi.ResolvedCPU) *ByteAssembler {
	e.lse = profileLSE(profile)
	e.rcpc = profileRCPC(profile)
	e.crypto.set(profile)
	return e
}

// WithCPU selects an immutable arm64 contract, or the zero baseline, for
// subsequent instructions and their validating byte encoder. It panics before
// changing either encoder if profile belongs to another architecture.
func (e *TextAssembler) WithCPU(profile abi.ResolvedCPU) *TextAssembler {
	lse := profileLSE(profile)
	e.lse, e.rcpc = lse, profileRCPC(profile)
	e.crypto.set(profile)
	if e.check != nil {
		e.check.WithCPU(profile)
	}
	return e
}

// PhysicalSizeWithCPU measures ins under the supplied arm64 contract. The
// zero profile uses the ARMv8.0 baseline. Operand validation is the same as
// PhysicalSize. A profile resolved for another architecture panics.
func PhysicalSizeWithCPU(ins machine.Instruction, stack abi.StackPractice, profile abi.ResolvedCPU, goHomes int) int {
	lse := profileLSE(profile)
	if cryptoEnabled && cryptoInstruction(ins) {
		if goHomes < 0 || goHomes > 4094 || stack != abi.StackNoUse && stack != abi.StackPlatform {
			return 0
		}
		return cryptoSize(ins, profile)
	}
	size := PhysicalSize(ins, stack, goHomes)
	if lse && ins.Op == machine.OpAtomic && size != 0 {
		return atomicSize(ins, true)
	}
	return size
}
