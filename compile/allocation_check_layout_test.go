package compile

import (
	"reflect"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/sequence"
	"github.com/nyanjit/nyanjit/ir"
)

func TestAllocationCheckerDisabledMoverLayout(t *testing.T) {
	if allocationCheckEnabled {
		t.Skip("enabled checker deliberately carries state")
	}
	type originalMover struct {
		values                   []machine.SelectedValue
		emitter                  machineEmitter
		registerBits             uint8
		written                  registerWrites
		reservedSlots, slotLimit int
		limit                    func(int) error
	}
	if unsafe.Sizeof(allocationMover{}) != unsafe.Sizeof(originalMover{}) {
		t.Fatalf("disabled checker mover size %d, original %d", unsafe.Sizeof(allocationMover{}), unsafe.Sizeof(originalMover{}))
	}
}

type originalPhysicalProgram struct {
	code      physicalCode // packed, except for a body built into a bodyBuffer
	codeBytes int
	// fragmentStream supplies cached measurements for a body until its
	// workspace is rewound. Finished programs never retain this stream.
	fragmentStream *machine.Stream
	// literalsPending defers the literal pool until a unit is listed or
	// encoded; reportBytes then already counts the finished pool.
	literalsPending bool
	stackBytes      int
	callAreaBytes   int
	exportSlots     []int
	exportHomes     []exportLocation
	resultPhysical  physReg
	resultWords     [2]physReg // low word first; resultWordCount is one or two
	resultWordCount uint8
	flags           flagState
	// barrierStubs are the body's OpStorePointer slow paths (store_pointer.go).
	barrierStubs [][]physicalInsn
}

type originalBaselineEngine struct {
	target     *resolvedTarget
	options    compileOptions
	f          Func
	arch       baselineArch
	folder     baselineAddressFolder
	deferFloat bool
	m          baselineModel

	recs        []bRec
	vblock      []uint32
	blocks      []bBlock
	args        []uint32
	cases       []int32 // switch cases and successors; see bBlock
	caseDest    []int32 // terminateSwitch: the edge label of each successor block
	ranges      []switchRange
	preds       []bPred
	vars        []bVar
	partVar     []int32
	scopes      []bScope
	scopeIndex  map[int]int32
	scopeStack  []int32
	labelBlock  []int32
	labelOver   labelOverflow[int32]
	symbols     []string
	vconsts     [][2]uint64
	vshuffles   [][2]uint64
	effects     []abi.CallEffect
	plans       [4]bCallPlan
	nextPlan    uint8
	signedCalls []bSignedCall
	params      []uint32 // OpParam IDs in order
	paramTypes  []reflect.Type
	finalizers  backend.Finalizers
	predMemo    map[*ir.PredicateExpr]int32
	predSmall   []predMemoEntry // predicate's memo while it is short
	predWork    []predFrame
	usedSymbols map[string]bool

	demand int

	returns         int
	partsReturns    int
	hasVector       bool
	hasGoCall       bool
	hasCall         bool
	hasSyscall      bool
	hasTable        bool // a pkTable was emitted
	frameRecord     bool
	memRead         bool
	memWrite        bool
	loads           bool
	stores          bool
	branches        bool // a conditional branch was emitted
	hasFunctionCall bool
	fpArith         bool
	literals        bool // the architecture loads FP constants from a literal pool
	vectorConsts    bool
	async           bool
	archID          uint8
	ptrBits         uint8

	alloc   baselineAllocState
	emit    baselineEmitState
	managed baselineGoTargets
	// vectors scalarizes the segments from the first vector on, unless
	// wholeProgram: lowerBaseline then scalarizes the program instead.
	vectors      *baselineVectors
	wholeProgram bool
	check        *streamChecker
	// Native widths (native.go).
	resolver *segmentResolver
	// stack holds the stack areas (baseline_stack.go).
	stack baselineStack
	// entry is the entry's Signature as the program lists it.
	entry abi.Signature
	// floatEntry is the entry's float passing, set by checkFloats.
	floatEntry baselineFloatEntry
	// Checkpoints (checkpoint.go).
	checkpoints, checkpointOps bool
	seqs                       []bSequence
	seqTarget                  sequence.Target
	seqReady                   bool
	// Frame values (frame_values.go).
	frameValues, frameAddress bool
	// OpStorePointer (store_pointer.go).
	storePointers bool
	// The area bridge (stack_bridge.go).
	areaBridges map[uint32]areaBridgeMasks
	wb          baselineWriteBarrier
	pointerLive bool

	resultWords int
	multiCalls  []bMultiCall

	// Faulting accesses (fault_access.go).
	fault baselineFaults
}

func TestAllocationCheckerDisabledProgramLayout(t *testing.T) {
	if allocationCheckEnabled {
		t.Skip("enabled checker deliberately carries state")
	}
	if unsafe.Sizeof(physicalProgram{}) != unsafe.Sizeof(originalPhysicalProgram{}) {
		t.Fatalf("disabled physicalProgram size%d original%d", unsafe.Sizeof(physicalProgram{}), unsafe.Sizeof(originalPhysicalProgram{}))
	}
	if unsafe.Sizeof(baselineEngine{}) != unsafe.Sizeof(originalBaselineEngine{}) {
		t.Fatalf("disabled baselineEngine size%d original%d", unsafe.Sizeof(baselineEngine{}), unsafe.Sizeof(originalBaselineEngine{}))
	}
}
