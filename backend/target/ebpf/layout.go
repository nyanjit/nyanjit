package ebpf

import (
	"sync"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// PhysicalSize returns the encoded size of ins, or 0 when the assembler
// rejects it. A branch's target is a label or a PC whose reach depends on
// layout, so it is sized with a near target in its place.
func PhysicalSize(ins machine.Instruction, stack abi.StackPractice, goHomes int) int {
	switch ins.Op {
	case machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
		ins.Imm = 64
	}
	a := sizing(stack, goHomes)
	defer sizers.Put(a)
	if machine.Visit(ins, a) != nil || a.Err() != nil {
		return 0
	}
	return a.AssembledSize()
}

// sizers keeps the assemblers PhysicalSize and ImplicitWrites encode with,
// so that sizing does not allocate.
var sizers = sync.Pool{New: func() any { return new(ByteAssembler) }}

func sizing(stack abi.StackPractice, goHomes int) *ByteAssembler {
	a := sizers.Get().(*ByteAssembler)
	*a = ByteAssembler{stack: stack, goHomes: goHomes, code: a.code[:0], relocations: a.relocations[:0]}
	a.require(goHomes == 0 && (stack == abi.StackNoUse || stack == abi.StackPlatform))
	return a
}

// ImplicitWrites returns the registers ins writes beyond its operands: the
// scratch register, for the expansions that use it, and an atomic's
// temporaries (r0, and r4 and r5 for the 8- and 16-bit loops).
func ImplicitWrites(ins machine.Instruction, stack abi.StackPractice, goHomes int) []backend.Register {
	if ins.Op == machine.OpJump || ins.Op == machine.OpJumpIf {
		return nil
	}
	a := sizing(stack, goHomes)
	defer sizers.Put(a)
	if machine.Visit(ins, a) != nil || a.Err() != nil {
		return nil
	}
	if ins.Op == machine.OpAtomic {
		writes := atomicTemporaries(ins)
		if ins.Bits < 32 && ins.Arithmetic != op.OpAtomicLoad && ins.Arithmetic != op.OpAtomicStore {
			writes = append(writes, scratch)
		}
		return writes
	}
	for pc := 0; pc+8 <= len(a.code); pc += 8 {
		i := decodeInsn(a.code[pc:])
		if i.op == classLD|0x18 {
			if i.dst == uint8(scratch) {
				return []backend.Register{scratch}
			}
			pc += 8
			continue
		}
		class := i.op & 7
		if (class == classALU || class == classALU64 || class == classLDX) && i.dst == uint8(scratch) {
			return []backend.Register{scratch}
		}
	}
	return nil
}

// ModifiedFlags returns no flags: eBPF has none.
func ModifiedFlags(machine.Instruction) machine.FlagMask { return 0 }

// FrameBytes is the frame below r10 that slots need, or 0 beyond the 512
// bytes an eBPF function may use. call does not change it: the VM saves
// what a call needs.
func FrameBytes(slots int, call bool) int {
	if slots < 0 || slots*8 > maxFrame {
		return 0
	}
	return slots * 8
}

// BarrierSize is 0 for every kind: without the atomics extension the
// target is single-threaded, and compiler barriers emit nothing.
func BarrierSize(kind machine.Barrier) int { return 0 }
