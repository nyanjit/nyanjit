// Package machine holds selected virtual operations and the physical
// instruction stream consumed by architecture-specific assemblers. Physical
// register numbers denote whole storage units; instruction width selects an
// alias view only after allocation. It also lays out the stream: branch
// relaxation, literal pools, relocations and Layout, which maps PCs back to
// instructions.
//
// Construct this package's exported structs with keyed fields. Field order is
// not part of the API: fields may be reordered or packed, though removing a
// field or changing its meaning is a breaking change.
package machine

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Opcode identifies one allocated operation.
type Opcode uint8

const (
	OpConst Opcode = iota
	OpSymbol
	OpMove
	OpBinary
	OpBinaryImmediate
	OpBinaryCarry
	OpInc
	OpDec
	OpNarrow
	OpSignExtend
	OpShift
	OpScaled
	OpMulAdd
	OpSelect
	OpSelectFlags
	// OpLoad32, OpLoad64, OpStore32, OpStore64 and the folded memory
	// operations at Bits 32 or 64 (0 counts as 64) accept FP-class data
	// registers. Addresses, bases and indexes remain general registers.
	// A 64-bit access moves the binary64 bit pattern. A 32-bit load gives
	// the target's FP representation: double format on ppc64le, NaN-boxed
	// on riscv64, and an unspecified upper word on loong64. A 32-bit store
	// stores the binary32 bits of a value held in that representation. FP
	// accesses use native byte order only; byte-swapped FP accesses are
	// rejected. Offset ranges and scales are those of integer forms unless
	// the target's FORMS.md lists narrower FP forms; each target rejects
	// what it cannot encode. Eight- and 16-bit accesses accept general data
	// registers only.
	OpLoad64
	OpStore64
	OpLoad8
	OpStore8
	// The folded memory operations use Bits as the access width: 0 or 64
	// means 64 bits; 8, 16 and 32 load zero-extended, or sign-extended to
	// the register when Arithmetic is op.OpSignExtend, and store low bits
	// for general registers. For 8, 16 and 32 bits, address scales are 1
	// or the access size in bytes. The FP contract is described at OpLoad64.
	// Each target's FORMS.md lists offsets, scales and byte orders.
	OpLoadAddress
	OpStoreAddress
	OpLoadOffset
	OpStoreOffset
	OpSyscall
	OpCallC
	OpCallGo
	OpSaveLink
	OpRestoreLink
	OpSpill
	OpReload
	OpLoadIncoming
	OpFrameEnter
	OpFrameLeave
	OpReturn
	OpCompareImmediate
	OpCompareRegister
	OpJump
	OpJumpIf
	OpBranchZero
	OpBranchBit
	OpLoop
	// OpMulWide multiplies the implicit accumulator by A into the target's
	// low and high product registers. Only 386 has one (EAX, into EDX:EAX);
	// Visit rejects it on other targets.
	OpMulWide
	// OpSaveCFloat and OpRestoreCFloat preserve the low 64 bits of an
	// arm64 C ABI callee-saved vector register across Go ABI calls.
	OpSaveCFloat
	OpRestoreCFloat
	// OpFloatBinary transfers integer bit patterns through volatile FP registers.
	OpSaveCVector
	OpRestoreCVector
	OpSaveCondition
	OpRestoreCondition
	OpFloatBinary
	OpFloatFMA
	OpFloatUnary
	// OpSetCount initializes the architecture's dedicated loop counter from A.
	OpSetCount
	// OpShiftBy writes A from B using unsigned count C. Arithmetic names the
	// corresponding immediate shift/rotate; Bits is the semantic value width.
	OpShiftBy
	// OpShiftByModulo writes A from B shifted by count C modulo Bits.
	// Arithmetic is op.OpShiftLeft, op.OpShiftRight or
	// op.OpShiftRightArithmetic.
	OpShiftByModulo
	// OpMulHigh writes the high Bits of unsigned B*C to A.
	OpMulHigh
	OpCarryBit
	OpWordCarry
	OpVector
	OpVectorMove
	OpVectorSpill
	OpVectorReload
	OpCountZeros
	OpAndNot
	OpFloatMove
	OpLiteralLoad
	OpLiteralData
	OpFloatSpill
	OpFloatReload
	OpFloatBits
	// Narrow memory: A/B are dst/address for loads and address/value for stores.
	// The opcode fixes the access width. General loads zero-extend and stores
	// truncate. For the FP-class data contract of OpLoad32 and OpStore32, see
	// OpLoad64.
	OpLoad16
	OpStore16
	OpLoad32
	OpStore32
	// OpBarrier emits the target's barrier for Instruction.Barrier. It reads
	// and writes no registers or flags; see Barrier for the guarantees.
	OpBarrier
	// OpDivide writes to A the quotient or remainder (Arithmetic: op.OpDiv,
	// OpDivSigned, OpRem or OpRemSigned) of dividend B by divisor C, Bits
	// wide, with the op.DivisionSemantics in Imm. B and C hold zero-extended
	// Bits-wide values, and so does the result.
	OpDivide
	// OpIntToFloat writes to FP register A the binary32 or binary64 (Bits)
	// conversion of the integer in GP register B (with HighB its high word
	// on a 32-bit target), signed or unsigned by Arithmetic (op.OpFFromSigned
	// or OpFFromUnsigned); Imm is the integer's width, 32 or 64.
	OpIntToFloat
	// OpFloatToInt writes to GP register A (with HighA the high word on a
	// 32-bit target) the conversion of the float in FP register B, truncated
	// toward zero to a Bits-wide integer, signed or unsigned by Arithmetic
	// (op.OpFToSigned or OpFToUnsigned), with the op.ConversionSemantics in
	// Imm; Disp is the float's width, 32 or 64.
	OpFloatToInt
	// OpMulHighSigned writes the high Bits of signed B*C to A.
	OpMulHighSigned
	// OpFloatCompare writes to GP register A 1 when the Bits-wide floats in
	// FP registers B and C satisfy the op.FloatCondition in Imm, else 0.
	OpFloatCompare
	// Fixed-size stack areas (item 5).
	//
	// OpSlotAddress writes to GP register A the address of spill Slot (frame or
	// workspace, as the stack policy places slots).
	OpSlotAddress
	// Float passing (proposal §4).
	// OpX87Result moves a binary32 or binary64 (Bits) result between XMM register
	// A and x87 ST(0) through spill Slot: Imm 0 loads ST(0) for a C return, Imm 1
	// stores ST(0) after a C call. 386 only; Visit rejects it elsewhere.
	OpX87Result
	// Prefetch (§10). OpPrefetch hints an access at the address in GP
	// register A, by the op.PrefetchKind in Imm. It never faults, writes no
	// register or flag, and has no architectural effect.
	OpPrefetch
	// Tail calls (§9). OpTailCall ends a function with a tail call: it
	// leaves a frame of Imm bytes, as OpFrameLeave does (none when Imm is
	// zero), and jumps to the target in the call-target register, with the
	// C arguments already in place. On 386, where they are stack words, it
	// first copies Disp words from the outgoing area to the incoming ones.
	OpTailCall
	// Bounded switch (jump tables).
	// OpJumpTable jumps to Table[A] when the zero-extended index in A is below
	// len(Table)-1, and to the last entry otherwise; B is a temporary. Table holds
	// absolute target PCs, resolved like a branch's Imm.
	OpJumpTable
	// w7 cmp: integer comparison as a value and byte reverse.
	//
	// OpCompareSet writes to GP register A 1 when the Bits-wide integers in GP
	// registers B and C satisfy Condition, else 0. B and C hold zero-extended
	// values. Bits is 8, 16, 32 or 64 (32 at most on 386).
	OpCompareSet
	// OpReverseBytes writes to GP register A the Bits-wide integer in GP
	// register B (16, 32 or 64 bits, zero-extended) with its byte order
	// reversed, zero-extended.
	OpReverseBytes
	// OpAtomic performs atomic Arithmetic, Bits wide, at the address in B: A
	// receives the old value, C holds the operand (the expected value for
	// compare-and-swap) and D the replacement. Imm holds the op.MemoryOrder. On
	// 386, Bits=64 uses the register pairs and fixed registers its FORMS.md lists.
	OpAtomic
	// OpLiteralAddress writes to GP register A the address of the literal
	// bytes in Data, which are placed in the literal pool like OpLiteralData's
	// and aligned to Imm bytes; Disp receives their final pool PC. 64-bit
	// targets compute the address PC-relatively. 386 loads it with MOV r32,
	// imm32 and a Reloc386Literal relocation, so the code then needs a code
	// base (LinkAt; Bytes returns ErrCodeBaseRequired). Some forms write
	// more than A: ppc64le also writes R12; each target's FORMS.md lists the
	// forms, their reach and their registers.
	OpLiteralAddress
	// OpOnesCount writes to general register A the number of set bits of the
	// Bits-wide value in general register B (Bits 8, 16, 32 or 64; B is
	// zero-extended from Bits). It writes the flags as the target documents.
	// Targets encode it only where the CPU profile has a population-count
	// instruction; compile lowers OnesCount inline elsewhere.
	OpOnesCount
	// Control operations. None of them reads or writes the flags, and the
	// targets without an encoding reject them; each target's FORMS.md lists
	// its forms. A is a general register other than the stack pointer and,
	// on arm64, register 31.
	//
	// OpStackPointer writes the stack pointer to A.
	OpStackPointer
	// OpSetStackPointer writes A to the stack pointer.
	OpSetStackPointer
	// OpLocalAddress writes to A the address of this instruction plus the
	// signed byte offset Imm (two's complement), computed PC-relatively, so
	// the code stays position-independent. The reach is the target's: arm64
	// accepts offsets within ±1 MiB, amd64 within the rel32 range.
	OpLocalAddress
	// OpJumpRegister continues execution at the address in A.
	OpJumpRegister
	// OpTrap stops execution with a fault: BRK #Imm on arm64 (Imm 0 to
	// 0xffff, SIGTRAP on Linux) and UD2 on amd64 (Imm 0, SIGILL).
	OpTrap
	// Split prologue operations. Each target's FORMS.md lists their forms,
	// and the targets encode them through Control as well. OpStackCheck's
	// branch target, the PC Label below, is in Disp.
	//
	// OpStackCheck is a Go split prologue's stack check. It branches to Label
	// when the goroutine stack cannot hold Imm more bytes below SP and leave Go's
	// 800-byte nosplit allowance: it compares SP-(Imm-128), or SP when Imm <= 128,
	// with g.stackguard0, unsigned, and for Imm > 4096 also branches when the
	// subtraction wraps. Imm is the frame's stack-pointer drop (amd64 and 386: not
	// counting the return address). It reads the g register (386: through GS),
	// writes the scratch registers its FORMS.md rows list and the flags, and runs
	// before the frame is entered.
	OpStackCheck
	// OpMoreStack calls runtime.morestack_noctxt, whose address is in A, with the
	// split-prologue link convention: amd64 and 386 CALL A; arm64 X3 = X30, BLR A;
	// riscv64 JALR X5, A; loong64 R31 = R1, JIRL R1, A; ppc64le R5 = LR, MTCTR A,
	// BCTRL. SP must be as at entry. The runtime resumes at the next instruction
	// with every register but SP, the frame pointer, the link register and g
	// clobbered.
	OpMoreStack
	// Hints. OpHint emits the target's instruction for the op.HintKind in
	// Imm. It reads and writes no register, flag or memory; each target's
	// FORMS.md lists its instructions.
	OpHint
	// OpCallSymbol emits a direct call to Symbol with a PC-relative relocation.
	OpCallSymbol
	// OpBitFieldInsert writes to A the Bits-wide value in B with its Imm
	// bits from bit Disp replaced by the low Imm bits of C, a bit-field
	// insert. Imm is 1..Bits and Disp+Imm at most Bits; Bits is 8, 16, 32
	// or 64. B holds a zero-extended Bits-wide value, and so does the
	// result; C's other bits are ignored. A may alias B or C. It reads and
	// writes no flags. Targets without an insert instruction reject it;
	// each target's FORMS.md lists the forms and their temporaries.
	OpBitFieldInsert
)

// Valid reports whether op identifies a recognized allocated operation.
func (op Opcode) Valid() bool { return op < opcodeEnd }

// CarryMode selects a word carry input. CarryOperands computes carry/borrow
// from low operands D/E. CarryFlags consumes a proven incoming XER fact.
type CarryMode uint8

const (
	CarryValue CarryMode = iota
	CarryBitValue
	CarryOperands
	CarryFlags
)

// Instruction is an allocated operation awaiting architecture assembly.
// A, B, C, D, and E hold physical registers according to Op; Imm and Disp are
// scalar operands, and Slot names an allocator spill slot.
type Instruction struct {
	Data   []byte // immutable literal bytes; Disp receives the final pool PC
	Symbol string
	// Table holds OpJumpTable's target PCs; the last entry is the default.
	Table         []int
	Imm, Disp     uint64
	CallAreaBytes int // OpFrameEnter: outgoing argument/result area below spill slots.
	Slot          int
	VectorType    abi.ValueType
	Op            Opcode
	Bits          uint8
	// FlagRequest asks the physical emitter to establish useful result facts.
	// Only Sign/Zero/Carry may be requested; FlagOther is writer-only. Targets
	// reject it in forms that consume this field and ignore unused fields.
	// It is a hint; the emitter reports the flags its expansion actually writes.
	FlagRequest   FlagMask
	PreserveFlags bool // Select a flag-neutral arithmetic form after flag liveness analysis.
	Arithmetic    op.Opcode
	Condition     op.BranchCondition
	Comparison    ComparisonMode
	ByteOrder     op.ByteOrder
	Barrier       Barrier // OpBarrier: the guarantee required
	A, B, C, D, E backend.Register
	// HighA/HighB/HighC hold second GP words for 32-bit-target FP transfers,
	// paired shifts and wide symbol loads.
	// Binary32 and FP-register operands ignore their corresponding high word.
	HighA, HighB, HighC backend.Register
	CarryMode           CarryMode
	SignedIndex         bool // OpScaled or OpLoadAddress on arm64: sign-extend C from 32 bits before scaling.
	Indexed             bool // OpVector memory: C is an unscaled GP index.
	Long                bool // long, flag-preserving expansion for limited-range branches
	Far                 bool // far branch form, shortened before assembly when a nearer form fits
}

// RelocationEncoding selects the fixed-size symbol or local-address load to patch.
type RelocationEncoding uint8

const (
	RelocAMD64Immediate RelocationEncoding = iota
	RelocARM64WideMoves
	Reloc386Immediate
	RelocRISCV64ByteSequence
	RelocPPC64LittleEndian
	// Reloc386WideImmediate patches consecutive low/high MOV imm32 loads.
	Reloc386WideImmediate
	// Reloc386Literal patches an absolute SSE2 pool load, or the MOV r32, imm32
	// of an OpJumpTable's table address or an OpLiteralAddress, with code base
	// + TargetOffset.
	Reloc386Literal
	// RelocLoong64Constant patches lu12i.w/ori/lu32i.d/lu52i.d.
	RelocLoong64Constant
	// RelocARM64Branch26 patches the imm26 of a BL or B at Offset to reach Symbol.
	RelocARM64Branch26
	// RelocAMD64PCRel32 patches the rel32 of a CALL or JMP. Offset is the
	// first byte of the 4-byte field, relative to Offset+4.
	RelocAMD64PCRel32
	// Reloc386PCRel32 patches the rel32 of a CALL or JMP with the same convention.
	Reloc386PCRel32
	// RelocEBPFCall patches the imm of an eBPF call to a function of the
	// program (src 1) at Offset, the instruction's first byte, with the
	// distance to Symbol in instructions from the next instruction.
	RelocEBPFCall
	// RelocEBPFImm64 patches the two imm fields of an eBPF lddw at Offset with
	// Symbol's 64-bit value, the low word in the first.
	RelocEBPFImm64

	// The WebAssembly relocations, after the WebAssembly tool conventions'
	// relocation types. Offset is the first byte of a padded 5-byte LEB128
	// field. They name module index spaces, which only the module writer of
	// backend/target/wasm resolves: LinkRelocations refuses them.
	RelocWasmFunctionIndex // call: a function index, padded LEB
	RelocWasmTableIndex    // i32.const: a function's table index, padded SLEB
	RelocWasmTypeIndex     // call_indirect: a type index, padded LEB
	RelocWasmGlobalIndex   // global.get/set: a global index, padded LEB
	RelocWasmMemoryAddress // i32.const: a data symbol's address, padded SLEB
)

// wasmRelocation reports whether e is one of the WebAssembly relocations.
func wasmRelocation(e RelocationEncoding) bool {
	return e >= RelocWasmFunctionIndex && e <= RelocWasmMemoryAddress
}

// Relocation marks a symbol or code-local address load in an assembled byte stream.
type Relocation struct {
	TargetOffset uint64 // local byte offset for code-base relocations; ignored for symbols
	Symbol       string
	Offset       int
	Encoding     RelocationEncoding
}

// NeedsCodeBase reports whether the relocation refers to this code object's
// final mapping rather than an externally bound symbol.
func (r Relocation) NeedsCodeBase() bool { return r.Encoding == Reloc386Literal }

// Ordered amd64 AVX register clears have no value or operands.
const (
	OpVZeroUpper Opcode = OpIntrinsic + 1 + iota
	OpVZeroAll
)
const opcodeEnd = OpVZeroAll + 1
