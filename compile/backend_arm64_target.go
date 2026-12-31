package compile

import (
	"encoding/binary"
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
	targetarm64 "github.com/nyanjit/nyanjit/backend/target/arm64"
)

type arm64ByteAdapter struct {
	*targetarm64.ByteAssembler
	record bool // frames take the AAPCS64 frame record (arm64FrameRecord)
}

// emitInstruction keeps the word MADD encoding private to compile; the
// public machine operation retains its 64-bit behavior.
func (e *arm64ByteAdapter) emitInstruction(ins machine.Instruction) error {
	if e.record {
		if handled, err := arm64RecordFrame(e.ByteAssembler, ins); handled {
			return err
		}
	}
	if arm64WordForm(ins) {
		var data [4]byte
		binary.LittleEndian.PutUint32(data[:], arm64WordEncoding(ins))
		return e.ByteAssembler.Literal(machine.Instruction{Op: machine.OpLiteralData, Data: data[:]})
	}
	return machine.Visit(ins, e.ByteAssembler)
}

// arm64FrameRecord reports whether the SSA pipeline's frames for options
// take the AAPCS64 frame record, as the baseline engine's do (frameRecord):
// a C frame on the platform stack that is not Go-managed. Go's layout saves
// FP below SP, where a native callee's frame or a signal frame overwrites
// it; Go-ABI and Go-managed frames keep that layout, which the Go runtime
// unwinds. The record (FP, then LR) is at the frame's bottom, so X29 points
// at it; LR takes the address of spill slot 0 in Go's layout, so the
// assemblers address slots one word higher, as with one Go home (the
// baseline engine reserves its slot 0 instead).
func arm64FrameRecord(options compileOptions) bool {
	return options.ABI == abi.C && options.Stack == abi.StackPlatform && !options.ManagedCalls
}

// arm64RecordHomes is the slot offset, in words above LR's, of a
// frame-record function's spill slots.
const arm64RecordHomes = 1

// arm64RecordAssembler is the part of the arm64 assemblers that encodes
// frame records.
type arm64RecordAssembler interface {
	FrameRecordEnter(int)
	FrameRecordLeave(int)
	TailCallRecord(int)
	TailCall(machine.Instruction) error
	Err() error
}

// arm64RecordFrame encodes ins in its frame-record form when it opens or
// leaves a frame, and reports whether it did. The forms take no outgoing
// area, which arm64 frames never have.
func arm64RecordFrame(a arm64RecordAssembler, ins machine.Instruction) (bool, error) {
	switch ins.Op {
	case machine.OpFrameEnter:
		if ins.CallAreaBytes != 0 {
			return true, machine.ErrUnsupportedOperation
		}
		a.FrameRecordEnter(int(ins.Imm))
	case machine.OpFrameLeave:
		a.FrameRecordLeave(int(ins.Imm))
	case machine.OpTailCall:
		if ins.Imm == 0 {
			return false, nil // no frame: BR X16 or B alone
		}
		if ins.Symbol != "" {
			// A direct tail call (PCRelativeSymbols): B to the symbol.
			a.FrameRecordLeave(int(ins.Imm))
			if err := a.TailCall(machine.Instruction{Op: machine.OpTailCall, Symbol: ins.Symbol}); err != nil {
				return true, err
			}
			break
		}
		a.TailCallRecord(int(ins.Imm))
	default:
		return false, nil
	}
	return true, a.Err()
}

// arm64RecordSize sizes ins as arm64RecordFrame encodes it, and every other
// instruction by size.
func arm64RecordSize(ins physicalInsn, size func(physicalInsn) int) int {
	switch ins.Op {
	case machine.OpFrameEnter:
		if ins.CallAreaBytes != 0 {
			return 0
		}
		return targetarm64.FrameRecordEnterSize(int(ins.Imm))
	case machine.OpFrameLeave:
		return targetarm64.FrameRecordLeaveSize(int(ins.Imm))
	case machine.OpTailCall:
		if ins.Imm != 0 {
			if n := targetarm64.FrameRecordLeaveSize(int(ins.Imm)); n != 0 {
				return n + 4
			}
			return 0
		}
	}
	return size(ins)
}

// The sizing functions of frame-record functions, without and with LSE.
var arm64RecordSizeFuncs = [2]func(physicalInsn) int{
	func(ins physicalInsn) int {
		return arm64RecordSize(ins, arm64RecordPhysicalSize)
	},
	func(ins physicalInsn) int {
		return arm64RecordSize(ins, arm64RecordLSEPhysicalSize)
	},
}

// arm64StreamSize sizes unresolved control flow. Imm is a label number
// until layout assigns PCs. Check the other operands with an aligned
// placeholder, leaving the original instruction for layout to resolve.
func arm64StreamSize(ins physicalInsn, stack abi.StackPractice, homes int) int {
	if ins.Op == machine.OpBranchZero || ins.Op == machine.OpBranchBit {
		ins.Imm = 0
	}
	return targetarm64.PhysicalSize(ins, stack, homes)
}

func arm64RecordPhysicalSize(ins physicalInsn) int {
	return arm64StreamSize(ins, abi.StackPlatform, arm64RecordHomes)
}

func arm64RecordLSEPhysicalSize(ins physicalInsn) int {
	if ins.Op == machine.OpAtomic {
		return targetarm64.PhysicalSizeWithCPU(ins, abi.StackPlatform, arm64LSEProfile, arm64RecordHomes)
	}
	return arm64StreamSize(ins, abi.StackPlatform, arm64RecordHomes)
}

// arm64Homes is the number of words between LR's and spill slot 0's in a
// frame for options: Go's argument homes and the top word, or the frame
// record's LR.
func arm64Homes(options compileOptions) int {
	if options.Stack != abi.StackPlatform {
		return 0
	}
	if options.ABI == abi.Go || options.ManagedCalls {
		return 8 + 1
	}
	if arm64FrameRecord(options) {
		return arm64RecordHomes
	}
	return 0
}

func arm64WordForm(ins machine.Instruction) bool {
	return ins.Bits == 32 && ins.Op == machine.OpMulAdd
}

func arm64WordEncoding(ins machine.Instruction) uint32 {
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
	// async withholds X27, which asyncPreempt clobbers, from allocation
	// (compileOptions.asyncSafe).
	async bool
}

func (t *arm64Target) asyncWithheld() bool { return t.async }

func (t *arm64Target) SupportsFloatFMA() bool { return t.profile.Has("fp") }

// CanAndNot selects BIC for an AND of an XOR with all ones.
func (t *arm64Target) CanAndNot(w uint8) bool { return w == 32 || w == 64 }

// onesCountNative reports the AdvSIMD count, which every profile has.
func (*arm64Target) onesCountNative(uint8) bool { return true }

func newARM64MachineTarget(options compileOptions) machineTarget {
	homes := arm64Homes(options)
	return &arm64Target{Policy: targetarm64.NewPolicy(options.ABI, options.Stack), profile: resolvedFeatures(options), stack: options.Stack, homes: homes, async: options.asyncSafe}
}

// arm64SizeFuncs holds the sizing functions for every stack practice and Go
// home count, so emitters, built per control fragment, need no closure.
var arm64SizeFuncs = [2][2]func(physicalInsn) int{
	{
		func(ins physicalInsn) int { return arm64StreamSize(ins, abi.StackNoUse, 0) },
		func(ins physicalInsn) int { return arm64StreamSize(ins, abi.StackNoUse, 9) },
	},
	{
		func(ins physicalInsn) int { return arm64StreamSize(ins, abi.StackPlatform, 0) },
		func(ins physicalInsn) int { return arm64StreamSize(ins, abi.StackPlatform, 9) },
	},
}

func arm64SizeFunc(stack abi.StackPractice, homes int) func(physicalInsn) int {
	if stack <= abi.StackPlatform && (homes == 0 || homes == 9) {
		return arm64SizeFuncs[stack][homes/9]
	}
	return func(ins physicalInsn) int { return arm64StreamSize(ins, stack, homes) }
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
			return arm64StreamSize(ins, abi.StackNoUse, 0)
		},
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackNoUse, arm64LSEProfile, 9)
			}
			return arm64StreamSize(ins, abi.StackNoUse, 9)
		},
	},
	{
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackPlatform, arm64LSEProfile, 0)
			}
			return arm64StreamSize(ins, abi.StackPlatform, 0)
		},
		func(ins physicalInsn) int {
			if ins.Op == machine.OpAtomic {
				return targetarm64.PhysicalSizeWithCPU(ins, abi.StackPlatform, arm64LSEProfile, 9)
			}
			return arm64StreamSize(ins, abi.StackPlatform, 9)
		},
	},
}

func arm64LSESizeFunc(stack abi.StackPractice, homes int) func(physicalInsn) int {
	if stack <= abi.StackPlatform && (homes == 0 || homes == 9) {
		return arm64LSESizeFuncs[stack][homes/9]
	}
	return func(ins physicalInsn) int {
		if ins.Op == machine.OpAtomic {
			return targetarm64.PhysicalSizeWithCPU(ins, stack, arm64LSEProfile, homes)
		}
		return arm64StreamSize(ins, stack, homes)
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
	homes := arm64Homes(options)
	record := arm64FrameRecord(options)
	switch {
	case homes == 9:
		frameBytes = func(slots int, hasCall bool) int {
			if slots == 0 && !hasCall {
				return 0
			}
			// A Go callee may spill all register arguments into the caller's
			// frame before morestack. Keep those words below JIT spill slots.
			return arm64FrameBytes(slots+8+1, hasCall)
		}
	case record:
		frameBytes = arm64RecordFrameBytes
	}
	limit := maxSpillSlots
	if options.Stack == abi.StackPlatform {
		limit -= 1 + homes
	}
	lse := resolvedFeatures(options).Has("lse")
	var size func(physicalInsn) int
	switch {
	case record && lse:
		size = arm64RecordSizeFuncs[1]
	case record:
		size = arm64RecordSizeFuncs[0]
	case lse:
		size = arm64LSESizeFunc(options.Stack, homes)
	default:
		size = arm64SizeFunc(options.Stack, homes)
	}
	*e = physicalEmitter{arm64ScalarLiterals: true, vectorHomes: homes, spillLimit: limit,
		size:          size,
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
	if lse {
		e.atomicKeepsFlags = true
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

// arm64RecordFrameBytes is the frame of a frame-record function: the
// record's two words, then the slots from 16(SP), and the top word, as
// arm64FrameBytes lays out one more slot.
func arm64RecordFrameBytes(slots int, hasCall bool) int {
	if slots == 0 && !hasCall {
		return 0
	}
	return arm64FrameBytes(slots+arm64RecordHomes, hasCall)
}

func newARM64MachineAssembler(options compileOptions, kind emissionKind) machineAssembler {
	goHomes, record := arm64Homes(options), arm64FrameRecord(options)
	if kind == emitText {
		return &arm64TextAdapter{TextAssembler: targetarm64.NewTextAssembler(options.Stack, goHomes).WithCPU(resolvedFeatures(options)), record: record}
	}
	if kind == emitNative {
		return &arm64ByteAdapter{ByteAssembler: targetarm64.NewByteAssembler(options.Stack, goHomes).WithCPU(resolvedFeatures(options)), record: record}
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

func (*arm64Target) managedFrames() bool { return true }
