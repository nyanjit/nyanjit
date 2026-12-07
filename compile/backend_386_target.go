package compile

import (
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"

	target386 "github.com/moriyoshi/nyanjit/backend/target/i386"
)

type i386Target struct {
	target386.Policy
	managedCalls bool
	// target is the Target whose CPU the options carry, or nil.
	target *resolvedTarget
}

// onesCountNative reports POPCNT on one word, which needs "popcnt". Without
// the options' Target, it reports none: the inline count is always correct.
func (t *i386Target) onesCountNative(w uint8) bool {
	return w <= 32 && t.target != nil && t.target.cpu.Has("popcnt")
}

type i386ByteAdapter struct{ *target386.ByteAssembler }
type i386TextAdapter struct{ *target386.TextAssembler }

func (e *i386ByteAdapter) artifact() emissionArtifact {
	return emissionArtifact{code: e.Bytes(), relocations: e.Relocations()}
}
func (e *i386TextAdapter) artifact() emissionArtifact {
	return emissionArtifact{assembly: e.Text()}
}
func newI386MachineTarget(options compileOptions) machineTarget {
	t := &i386Target{Policy: target386.NewPolicy(options.ABI, options.Stack), managedCalls: options.ManagedCalls}
	if options.cpuBound {
		t.target = options.target
	}
	return t
}

// i386SizeFuncs avoids a sizing closure per emitter.
var i386SizeFuncs = [2]func(physicalInsn) int{
	func(ins physicalInsn) int { return target386.PhysicalSize(ins, abi.StackNoUse, 0) },
	func(ins physicalInsn) int { return target386.PhysicalSize(ins, abi.StackPlatform, 0) },
}

func i386SizeFunc(stack abi.StackPractice) func(physicalInsn) int {
	if stack <= abi.StackPlatform {
		return i386SizeFuncs[stack]
	}
	return func(ins physicalInsn) int { return target386.PhysicalSize(ins, stack, 0) }
}

// i386OnesCountSize is the size of POPCNT r32, r32 (F3 0F B8 /r), which
// target386.PhysicalSize, measuring with the zero CPU profile, reports as 0.
// Selection emits OpOnesCount only for a profile with "popcnt".
// TestI386OnesCountSize checks it against that assembler.
const i386OnesCountSize = 4

// i386PopcntSizeFuncs are i386SizeFuncs for a profile with "popcnt", which
// also size OpOnesCount; like them, they avoid a closure per emitter.
var i386PopcntSizeFuncs = [2]func(physicalInsn) int{
	func(ins physicalInsn) int { return i386PopcntSize(ins, abi.StackNoUse) },
	func(ins physicalInsn) int { return i386PopcntSize(ins, abi.StackPlatform) },
}

// i386PopcntSize sizes ins for stack practice stack and a profile with
// "popcnt".
func i386PopcntSize(ins physicalInsn, stack abi.StackPractice) int {
	if ins.Op == machine.OpOnesCount {
		if ins.Bits != 8 && ins.Bits != 16 && ins.Bits != 32 || ins.A > 7 || ins.B > 7 {
			return 0
		}
		return i386OnesCountSize
	}
	return target386.PhysicalSize(ins, stack, 0)
}

func initI386MachineEmitter(e *physicalEmitter, options compileOptions) {
	*e = physicalEmitter{
		size:          i386SizeFunc(options.Stack),
		flagFacts:     target386.FlagFacts,
		modifiedFlags: target386.ModifiedFlags,
		callBytes: func(calls bool) int {
			if calls {
				return 4
			}
			return 0
		},
		stack:     options.Stack,
		budget:    options.StackBytesAvailable,
		resultReg: 0,
	}
	e.frameBytes = func(slots int, calls bool) int {
		return target386.FrameBytesForCallArea(slots, calls, e.callAreaBytes)
	}
	e.zeroExtended = i386ZeroExtended
	if resolvedFeatures(options).Has("popcnt") {
		if stack := options.Stack; stack <= abi.StackPlatform {
			e.size = i386PopcntSizeFuncs[stack]
		} else {
			e.size = func(ins physicalInsn) int { return i386PopcntSize(ins, stack) }
		}
	}
}

// i386ZeroExtended reports the width an instruction leaves A zero-extended
// from: an 8- or 16-bit OpBinary or OpShift other than SAR ends with the AND
// mask (MOVZX without flags) that a narrowing to that width would repeat, and
// so does such a narrowing.
func i386ZeroExtended(ins physicalInsn) uint8 {
	width := ins.Bits
	switch ins.Op {
	case pBinary:
	case pShift:
		if ins.Arithmetic == opShiftRightArithmetic {
			return 0
		}
	case pNarrow:
		width = uint8(ins.Imm)
	default:
		return 0
	}
	if width == 8 || width == 16 {
		return width
	}
	return 0
}

func newI386MachineAssembler(options compileOptions, kind emissionKind) machineAssembler {
	if kind == emitText {
		return &i386TextAdapter{TextAssembler: target386.NewTextAssembler(options.Stack).WithCPU(resolvedFeatures(options))}
	}
	if kind == emitNative {
		return &i386ByteAdapter{ByteAssembler: target386.NewByteAssembler(options.Stack).WithCPU(resolvedFeatures(options))}
	}
	return nil
}

func (*i386Target) FixedClobbers(ins machineInstruction) []physReg {
	if ins.Op == mAtomic && ins.Bits <= 32 {
		return atomicFixedRegisters("386", ins.Arithmetic, ins.Bits)
	}
	if ins.Op == mMulHigh || ins.Op == mMulHighSigned {
		return []physReg{0, 2}
	}
	if ins.Op == mCarryBit || ins.Op == mWordCarry {
		return []physReg{3}
	}
	// The pair forms (64 bits) take their own paths with fixed registers.
	if ins.Op == mDivide && ins.Bits <= 32 {
		return []physReg{0, 2}
	}
	if ins.Op == mIntToFloat && ins.Arithmetic == ir.OpFFromUnsigned && ins.Imm == 32 {
		return []physReg{0}
	}
	if ins.Op == mFloatToInt && ins.Bits == 32 && ins.Arithmetic == ir.OpFToUnsigned {
		return []physReg{0, 1, 2}
	}
	return nil
}
func (*i386Target) ImplicitWrites(ins machine.Instruction) []physReg {
	if ins.Op == machine.OpAtomic {
		return atomicFixedRegisters("386", ins.Arithmetic, ins.Bits)
	}
	if ins.Op == machine.OpBinary && ins.Arithmetic == opMul && ins.Bits == 64 {
		return []physReg{0, 1, 2, 3}
	}
	if ins.Op == machine.OpSelect && ins.Bits == 64 {
		return []physReg{0, 1, 2, 3, 6}
	}
	if ins.Op == machine.OpMulHigh || ins.Op == machine.OpMulHighSigned {
		return []physReg{0, 2}
	}
	if ins.Op == machine.OpShiftBy {
		return []physReg{0, 1, 2, 3}
	}
	if ins.Op == machine.OpCarryBit || ins.Op == machine.OpWordCarry && ins.CarryMode != machine.CarryFlags {
		return []physReg{3}
	}
	if ins.Op == machine.OpDivide {
		if ins.Bits == 64 {
			return []physReg{0, 1, 2, 3, 6, 7}
		}
		return []physReg{0, 2}
	}
	if ins.Op == machine.OpIntToFloat && ins.Arithmetic == ir.OpFFromUnsigned && ins.Imm == 32 {
		return []physReg{0}
	}
	if ins.Op == machine.OpFloatToInt && (ins.Bits == 64 || ins.Arithmetic == ir.OpFToUnsigned) {
		return []physReg{0, 1, 2}
	}
	return nil
}

func (*i386Target) managedFrames() bool { return true }
