package compile

import (
	"encoding/binary"
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	targetarm64 "github.com/moriyoshi/nyanjit/backend/target/arm64"
)

type arm64ByteAdapter struct{ *targetarm64.ByteAssembler }

// emitInstruction keeps word MADD and sign-extension encodings private to
// compile; the public machine operations retain their 64-bit behavior.
func (e *arm64ByteAdapter) emitInstruction(ins machine.Instruction) error {
	if arm64WordForm(ins) {
		var data [4]byte
		binary.LittleEndian.PutUint32(data[:], arm64WordEncoding(ins))
		return e.ByteAssembler.Literal(machine.Instruction{Op: machine.OpLiteralData, Data: data[:]})
	}
	return machine.Visit(ins, e.ByteAssembler)
}

func arm64WordForm(ins machine.Instruction) bool {
	return ins.Bits == 32 && (ins.Op == machine.OpMulAdd || ins.Op == machine.OpSignExtend)
}

func arm64WordEncoding(ins machine.Instruction) uint32 {
	if ins.Op == machine.OpSignExtend {
		return 0x13000000 | uint32(ins.Imm-1)<<10 | uint32(ins.B)<<5 | uint32(ins.A)
	}
	return 0x1b000000 | uint32(ins.D)<<16 | uint32(ins.B)<<10 | uint32(ins.C)<<5 | uint32(ins.A)
}

func (e *arm64ByteAdapter) artifact() emissionArtifact {
	return emissionArtifact{code: e.Bytes(), relocations: e.Relocations()}
}

type arm64Target struct {
	targetarm64.Policy
	profile abi.ResolvedCPU
	stack   abi.StackPractice
	homes   int
}

func (t *arm64Target) SupportsFloatFMA() bool { return t.profile.Has("fp") }

// onesCountNative reports the AdvSIMD count, which every profile has.
func (*arm64Target) onesCountNative(uint8) bool { return true }

func newARM64MachineTarget(options compileOptions) machineTarget {
	homes := 0
	if options.Stack == abi.StackPlatform && (options.ABI == abi.Go || options.ManagedCalls) {
		homes = 9
	}
	return &arm64Target{Policy: targetarm64.NewPolicy(options.ABI, options.Stack), profile: resolvedFeatures(options), stack: options.Stack, homes: homes}
}

// arm64SizeFuncs holds the sizing functions for every stack practice and Go
// home count, so emitters, built per control fragment, need no closure.
var arm64SizeFuncs = [2][2]func(physicalInsn) int{
	{
		func(ins physicalInsn) int { return targetarm64.PhysicalSize(ins, abi.StackNoUse, 0) },
		func(ins physicalInsn) int { return targetarm64.PhysicalSize(ins, abi.StackNoUse, 9) },
	},
	{
		func(ins physicalInsn) int { return targetarm64.PhysicalSize(ins, abi.StackPlatform, 0) },
		func(ins physicalInsn) int { return targetarm64.PhysicalSize(ins, abi.StackPlatform, 9) },
	},
}

func arm64SizeFunc(stack abi.StackPractice, homes int) func(physicalInsn) int {
	if stack <= abi.StackPlatform && (homes == 0 || homes == 9) {
		return arm64SizeFuncs[stack][homes/9]
	}
	return func(ins physicalInsn) int { return targetarm64.PhysicalSize(ins, stack, homes) }
}

var arm64LSEProfile = func() abi.ResolvedCPU {
	p, err := (abi.CPUProfile{Extensions: []string{"lse"}}).Resolved("arm64")
	if err != nil {
		panic(err)
	}
	return p
}()

// Keep profile checks off non-atomic size queries, and avoid a closure per
// fragment for the ordinary stack/home configurations.
var arm64LSESizeFuncs = [2][2]func(physicalInsn) int{
	{
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackNoUse, arm64LSEProfile, 0)
			}
			return targetarm64.PhysicalSize(ins, abi.StackNoUse, 0)
		},
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackNoUse, arm64LSEProfile, 9)
			}
			return targetarm64.PhysicalSize(ins, abi.StackNoUse, 9)
		},
	},
	{
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackPlatform, arm64LSEProfile, 0)
			}
			return targetarm64.PhysicalSize(ins, abi.StackPlatform, 0)
		},
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackPlatform, arm64LSEProfile, 9)
			}
			return targetarm64.PhysicalSize(ins, abi.StackPlatform, 9)
		},
	},
}

func arm64LSESizeFunc(stack abi.StackPractice, homes int) func(physicalInsn) int {
	if stack <= abi.StackPlatform && (homes == 0 || homes == 9) {
		return arm64LSESizeFuncs[stack][homes/9]
	}
	return func(ins physicalInsn) int {
		return targetarm64.PhysicalSizeWithCPU(ins, stack, arm64LSEProfile, homes)
	}
}

func arm64LSEFlagFacts(ins physicalInsn) flagState {
	if ins.Op == machine.OpAtomic {
		return flagState{}
	}
	return targetarm64.FlagFacts(ins)
}

func initARM64MachineEmitter(e *physicalEmitter, options compileOptions) {
	frameBytes := arm64FrameBytes
	if (options.ABI == abi.Go || options.ManagedCalls) && options.Stack == abi.StackPlatform {
		frameBytes = func(slots int, hasCall bool) int {
			if slots == 0 && !hasCall {
				return 0
			}
			// A Go callee may spill all register arguments into the caller's
			// frame before morestack. Keep those words below JIT spill slots.
			return arm64FrameBytes(slots+8+1, hasCall)
		}
	}
	homes := 0
	if (options.ABI == abi.Go || options.ManagedCalls) && options.Stack == abi.StackPlatform {
		homes = 9
	}
	limit := maxSpillSlots
	if options.Stack == abi.StackPlatform {
		limit -= 1 + homes
	}
	*e = physicalEmitter{arm64ScalarLiterals: true, vectorHomes: homes, spillLimit: limit,
		size:          arm64SizeFunc(options.Stack, homes),
		modifiedFlags: targetarm64.ModifiedFlags,
		flagFacts:     targetarm64.FlagFacts,
		frameBytes:    frameBytes,
		callBytes:     func(bool) int { return 0 },
		stack:         options.Stack,
		budget:        options.StackBytesAvailable,
		resultReg:     0,
		linkInFrame:   true,
		entrySaves: func() []physReg {
			if options.ManagedCalls && options.ABI == abi.C {
				return []physReg{19, 20, 21, 22, 23, 24, 25, 26, 27}
			}
			return nil
		}(),
		entryFloatSaves: func() []physReg {
			if options.ManagedCalls && options.ABI == abi.C {
				return []physReg{8, 9, 10, 11, 12, 13, 14, 15}
			}
			return nil
		}(),
	}
	if resolvedFeatures(options).Has("lse") {
		e.atomicKeepsFlags = true
		e.size = arm64LSESizeFunc(options.Stack, homes)
		e.flagFacts = arm64LSEFlagFacts
		e.modifiedFlags = func(ins physicalInsn) machine.FlagMask {
			if ins.Op == machine.OpAtomic {
				return 0
			}
			return targetarm64.ModifiedFlags(ins)
		}
	}
	e.zeroExtended = arm64ZeroExtended
}

func newARM64MachineAssembler(options compileOptions, kind emissionKind) machineAssembler {
	goHomes := 0
	if (options.ABI == abi.Go || options.ManagedCalls) && options.Stack == abi.StackPlatform {
		goHomes = 8 + 1
	}
	if kind == emitText {
		return &arm64TextAdapter{TextAssembler: targetarm64.NewTextAssembler(options.Stack, goHomes).WithCPU(resolvedFeatures(options))}
	}
	if kind == emitNative {
		return &arm64ByteAdapter{ByteAssembler: targetarm64.NewByteAssembler(options.Stack, goHomes).WithCPU(resolvedFeatures(options))}
	}
	return nil
}

func (*arm64Target) CanReuse(ins machineInstruction, _ int) bool {
	return ins.Op != mConst && ins.Op != mAtomic
}

func (t *arm64Target) ImplicitWrites(ins machine.Instruction) []backend.Register {
	if ins.Op == machine.OpAtomic && t.profile.Has("lse") {
		if ins.Arithmetic == op.OpAtomicAnd {
			return []backend.Register{16}
		}
		return nil
	}
	if ins.Op == machine.OpFloatSpill || ins.Op == machine.OpFloatReload {
		offset := ins.Slot * 8
		if t.stack == abi.StackPlatform {
			offset += (1 + t.homes) * 8
		}
		if offset > 32760 {
			return []backend.Register{16}
		}
		return nil
	}
	return targetarm64.ImplicitWrites(ins)
}
