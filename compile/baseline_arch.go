package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

// The baseline engine is architecture-independent except for this file's
// interface. Registers use the engine's numbering: 0-31 are general registers
// and 32-63 floating-point registers, so one uint64 mask covers both banks.

const (
	bankGP uint8 = 0
	bankFP uint8 = 1
	fpBase       = 32
	noReg  int8  = -1
)

func regBank(r int8) uint8 {
	if r >= fpBase {
		return bankFP
	}
	return bankGP
}

func regBit(r int8) uint64 { return 1 << (uint8(r) & 63) }

// baselineModel is a target's register model for one Func.
type baselineModel struct {
	// allocatable registers, both banks.
	allocatable uint64
	// calleeSaved are the allocatable registers a C callee preserves, in the
	// order Vars are pinned to them (general registers first).
	calleeSavedGP, calleeSavedFP []int8
	// params are the entry argument registers in order; results the
	// result registers (low, high).
	params  []int8
	results [2]int8
	// scratch registers the engine never allocates: transit for
	// memory-to-memory moves, cycle breaking, and the floating-point
	// scratch.
	transit, cycle, scratchFP int8
	// callTarget receives an outbound call's address.
	callTarget int8
	// callPush is the stack an outbound call pushes (amd64's return
	// address).
	callPush int
	// saved is the mask of calleeSavedGP and calleeSavedFP.
	saved uint64
	// vectorLock are the floating-point registers a 128-bit vector never
	// occupies: ppc64le keeps vectors in VMX registers, of which v20-v31
	// are callee-saved in full, while the bank saves only the FPRs.
	vectorLock uint64
	// pinAvoid are allocatable caller-saved registers that never hold a
	// pinned Var, such as those fixed-register operations vacate.
	pinAvoid uint64
	// goHomes is the number of Go argument home words below spill slots.
	goHomes int
	// spillLimit bounds frame or workspace words for spills and homes.
	spillLimit int
	// banks, when set, adjusts the banks of floating-point record r: its
	// operand banks in r.fpu and its result bank in rfDefFP. A target sets
	// it when its FP registers hold some values in a format other than
	// their bits, so those values live in general registers.
	banks func(e *baselineEngine, r *bRec)
	// wide keeps every 64-bit value in the floating-point bank, on a target
	// whose general registers hold 32 bits (386: XMM registers).
	wide bool
	// transitGP and cycleGP, on a wide target, are the general registers
	// that a branch comparison of narrower operands reads them in instead
	// of transit and cycle (narrowScratch).
	transitGP, cycleGP int8
	// singleABI marks a target whose FP registers pass binary32 in another
	// format than its bits (ppc64le: double format), so float passing
	// converts it (mvConv); singleTemp is a general register free at a
	// call's argument moves that such a conversion may use.
	singleABI  bool
	singleTemp int8
	// fpMemory marks a target whose 32- and 64-bit loads and stores in
	// native byte order take an FP data register: a load whose first use
	// reads the FP bank loads into it, and a value already in an FP
	// register is stored from there.
	fpMemory bool
	// strictAlign marks a target that loads 16 and 32 bits byte by byte
	// unless the access is marked aligned (riscv64).
	strictAlign bool
}

// baselineArch is the architecture-specific part of the baseline engine:
// the register model, per-operation lowering with directly encoded sizes,
// and the encoding of the engine's physical records, including branches with
// their fixups and the frame.
type baselineArch interface {
	// model returns the register model for options.
	model(options compileOptions) baselineModel
	// lower appends the physical records for record r, whose operands are
	// in src (or folded immediates) and whose result goes to dst.
	lower(e *baselineEngine, r *bRec, dst int8, src [3]int8) error
	// foldable reports whether operand k of r may be the constant imm,
	// folded into the instruction instead of materialized.
	foldable(r *bRec, k int, imm uint64) bool
	// size returns the encoded size of p in bytes.
	size(e *baselineEngine, p *bPhys) int
	// longBranch reports whether conditional branch p at pc must use its
	// long form to reach target.
	longBranch(p *bPhys, pc, target int) bool
	// frame returns the frame size in bytes for slots spill words, or
	// an error when the frame exceeds the Func's stack budget.
	frame(e *baselineEngine, slots int, hasCall bool) (int, error)
	// encoder returns a fresh or reset encoder for native bytes or text.
	encoder(e *baselineEngine, text bool) baselineEncoder
	// encode emits ps from pc; labels maps label IDs to PCs. It returns the
	// PC after the last record.
	encode(e *baselineEngine, enc baselineEncoder, ps []bPhys, pc int, labels []int32) (int, error)
	// registerName names engine register r for reports.
	registerName(r int8) string
	// register maps an ABI register name to an engine register.
	register(name string) (int8, bool)
}

// baselineRelaxer is implemented by an architecture whose unconditional
// jumps or long conditional branches have more than one form. relax may
// grow p, a pkJump or pkJumpIfLong at pc, to reach target; it updates p.sz
// and reports whether it changed p. Forms only grow, so layout converges.
type baselineRelaxer interface {
	relax(e *baselineEngine, p *bPhys, pc, target int) bool
}

// fixCallArguments lets an architecture adjust an outbound call's arguments
// once they are in their registers dsts (dsts[0] is the target or system
// call number), just before the call. The calls are static, not through an
// interface, so that r and dsts stay on the caller's stack: an architecture
// that adjusts its arguments adds a case.
func (e *baselineEngine) fixCallArguments(r *bRec, args []uint32, dsts []int8) {
	switch arch := e.arch.(type) {
	case riscv64BaselineArch:
		arch.fixCallArguments(e, r, args, dsts)
	case loong64BaselineArch:
		arch.fixCallArguments(e, r, args, dsts)
	}
}

// baselineReporter is implemented by an architecture whose report differs
// from the one the engine builds; adjustReport corrects r in place. Without
// it, register 8 is the workspace pointer that a StackNoUse report omits.
type baselineReporter interface {
	adjustReport(u *baselineUnit, r *abi.EmissionReport)
}

// baselineStackArch is implemented by an architecture that passes entry
// arguments, results and outbound call arguments in memory (386). The engine
// then leaves those three steps to it.
type baselineStackArch interface {
	// enterParams gives the entry block's live parameters their locations.
	enterParams(e *baselineEngine)
	// returnValue moves block blk's result to the result location.
	returnValue(e *baselineEngine, blk *bBlock) error
	// call lowers call record r, whose value is i.
	call(e *baselineEngine, i uint32, r *bRec) error
}

// baselineLiteralArch is implemented by an architecture that loads
// floating-point constants from a literal pool after the code instead of
// building them in a general register. The pool holds 64-bit entries from
// a 16-byte-aligned base.
type baselineLiteralArch interface {
	// literalsLong reports whether loads must use their long form in code
	// of at most size bytes, pool included.
	literalsLong(size int) bool
	// encodePool emits the pool's padding from pc to base, then its
	// entries.
	encodePool(e *baselineEngine, enc baselineEncoder, pc, base int, pool []uint64) error
}

// baselineTableArch places a table after the code and literal pool and
// loads its address (pkTable). Every architecture implements it.
type baselineTableArch interface {
	// tableLong reports whether pkTable must use its long form in code of
	// at most size bytes, table included.
	tableLong(size int) bool
	// encodeTable emits zero padding from pc to base, then data.
	encodeTable(e *baselineEngine, enc baselineEncoder, pc, base int, data []byte) error
}

// baselineFloatBrancher is implemented by an architecture whose
// floating-point compare leaves flags that decide the comparison. For
// OpFCompare record r, it returns the integer branch condition that holds
// after r's code exactly when r's result is 1. between are the records
// emitted since r, which must not change the flags.
type baselineFloatBrancher interface {
	floatBranch(e *baselineEngine, r *bRec, between []bPhys) (op.BranchCondition, bool)
}

// baselineDeferredCompare is implemented by an architecture that can emit
// an FP compare at the branch leaf that tests it, keeping only the flags.
// deferrable reports whether compare r's condition decides a branch from
// one flags test; flagsCompare emits r on FP registers x and y and returns
// the condition that holds when r does.
type baselineDeferredCompare interface {
	deferrable(r *bRec) bool
	flagsCompare(e *baselineEngine, r *bRec, x, y int8) op.BranchCondition
}

// baselineJumpTabler is implemented by every architecture: it chooses the
// registers of a dense switch's machine.OpJumpTable (switchTable). sel is
// the selector's general register, or noReg when it is elsewhere. It
// returns the index, which holds the selector during the table's code (sel
// itself, or a register switchTable loads it into), and the temporary, or
// ok false to keep the compare tree. Both must be free of any value a
// successor reads unless the index is sel and the expansion leaves it
// unchanged; the expansion's own temporaries are no candidates.
type baselineJumpTabler interface {
	jumpTableRegisters(e *baselineEngine, sel int8) (index, temporary int8, ok bool)
}

// baselineEncoder is the output of an encoding pass: bytes or a listing.
type baselineEncoder interface {
	AssembledSize() int
	Err() error
}

func baselineArchFor(architecture string) baselineArch {
	switch architecture {
	case "arm64":
		return arm64BaselineArch{}
	case "riscv64":
		return riscv64BaselineArch{}
	case "ppc64le":
		return ppc64BaselineArch{}
	case "loong64":
		return loong64BaselineArch{}
	case "amd64":
		return amd64BaselineArch{}
	case "386":
		return i386BaselineArch{}
	case "ebpf":
		return ebpfBaselineArch{}
	}
	return nil
}

// baselineGoHomes is the number of Go argument home words below the spill
// slots of a Go-ABI entry with a platform stack, as the optimized tier
// reserves them.
func baselineGoHomes(options compileOptions) int {
	if options.Stack == abi.StackPlatform && options.ABI == abi.Go {
		return 9
	}
	return 0
}
