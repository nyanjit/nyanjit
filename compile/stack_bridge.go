package compile

import (
	"fmt"
	"math/bits"

	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// The area bridge: C calls with stack-derived arguments in a Go-managed
// function (docs/ir.md §4.5).
//
// A C callee must never see an address of the goroutine stack: a Go
// callback, or the gateway's own prologue, may move the stack while the
// address is in flight, and the runtime does not adjust a uintptr. So a C
// call that passes a stack-derived argument (stack_addresses.go) does not
// take the word gateway cCallBridgeN. The generated code writes a call
// record into the frame, after the stack areas, and calls the Go function
// cCallAreaBridge (cdeclCallAreaBridge on 386) with two arguments: a
// typed pointer to the areas, the region, and the layout word. The runtime
// adjusts the region pointer whenever it moves the stack, in the bridge's
// prologue or during a callback. The bridge (c_area_bridge.go)
//
//  1. takes a buffer that agrees with the region modulo the areas' largest
//     alignment, and at least 16 (stackRegionAlign), so that an area
//     rounded up at run time, by lowering or by the front end, rounds the
//     same way;
//  2. copies the region into it;
//  3. translates each masked argument into the buffer: a stack one
//     always, a maybe one when it lies within the region (a Select may
//     have picked a heap pointer);
//  4. calls the C callee through execution.CallForeign or
//     CallForeignPair, as the gateway does, float adapters included;
//  5. copies the buffer back through the region pointer, which is up to
//     date after any move, and releases the buffer.
//
// The record holds 8-byte words on every target: the region's address as
// the generated code computed it (the base of the arguments it stored,
// which the runtime does not adjust), the callee, the header and the C
// arguments. A 386 argument of 64 bits takes its word whole, the header
// marks it, and the bridge splits it into two cdecl words.
//
// A call whose arguments are all clean keeps the gateway unchanged.

const (
	// Record words.
	areaRecordRaw = iota
	areaRecordCallee
	areaRecordHeader
	areaRecordArguments
)

// The header word: the C argument count in the low byte, then the masks.
const (
	areaHeaderStackShift = 16
	areaHeaderMaybeShift = 32
	areaHeaderWideShift  = 48
)

// The layout word: the region's bytes, the record's offset from the region,
// the base-2 logarithm of the region's alignment when it is above 16 (0
// means 16), and whether the function is hardened, which takes a fresh
// buffer.
const (
	areaLayoutBits        = 24
	areaLayoutMask        = 1<<areaLayoutBits - 1
	areaLayoutRecordShift = areaLayoutBits
	areaLayoutAlignShift  = 2 * areaLayoutBits
	areaLayoutAlignMask   = 0xff
	areaLayoutHardened    = 1 << 62
)

// areaBridgeMasks are a bridged call's masks over its C arguments, the
// adapter's included (bridgeMasks).
type areaBridgeMasks struct {
	stack, maybe uint16
}

// areaRecordWords is the number of record words for a C call of count
// arguments.
func areaRecordWords(count int) int { return areaRecordArguments + count }

func areaHeader(count int, m areaBridgeMasks, wide uint16) uint64 {
	return uint64(count) | uint64(m.stack)<<areaHeaderStackShift | uint64(m.maybe)<<areaHeaderMaybeShift | uint64(wide)<<areaHeaderWideShift
}

func areaLayout(regionBytes, recordOffset, align int, hardened bool) uint64 {
	layout := uint64(regionBytes) | uint64(recordOffset)<<areaLayoutRecordShift
	if align > 16 {
		layout |= uint64(bits.TrailingZeros(uint(align))) << areaLayoutAlignShift
	}
	if hardened {
		layout |= areaLayoutHardened
	}
	return layout
}

// areaBridgeSymbol names the area bridge in a listing and the engine's
// links.
func areaBridgeSymbol(architecture string) string {
	if architecture == "386" {
		return "nyanjit.cdeclCallAreaBridge"
	}
	return "nyanjit.cCallAreaBridge"
}

// areaBridgeLink returns the bridge's address for symbol, or ok false when
// symbol names no area bridge.
func areaBridgeLink(architecture, symbol string) (uint64, bool) {
	if symbol != areaBridgeSymbol(architecture) {
		return 0, false
	}
	if architecture == "386" {
		return uint64(cdeclCallAreaBridgeAddress()), true
	}
	return uint64(cCallAreaBridgeAddress()), true
}

// stackBridgePlan is the SSA pipeline's view of a legalized program's area
// bridge: the provenance of its values and where the record is. Stack
// areas are legalized to one slot each (stack_areas.go); the record is one
// last area of its own bytes, which reserveStackBridge adds.
type stackBridgePlan struct {
	check        *stackAddressCheck
	recordSlot   int
	regionBytes  int
	recordOffset int
	// regionAlign is the source areas' stackRegionAlign.
	regionAlign int
}

// stackBridgeProvenance returns the provenance of a legalized program in a
// Go-managed function with C calls and stack areas, or nil.
func stackBridgeProvenance(p *ir.Program, options compileOptions) *stackAddressCheck {
	if !options.ManagedCalls || len(p.StackAreas) == 0 {
		return nil
	}
	calls := false
	for i := range p.Instructions {
		calls = calls || p.Instructions[i].Op == ir.OpCallC
	}
	if !calls {
		return nil
	}
	c := newStackAddressCheck(newIRStackSource(p))
	if c == nil {
		return nil
	}
	c.provenance()
	return c
}

// legalizedBridgeMasks returns the masks of C call ins of a legalized
// program, the adapter's shift included, and its C argument count.
func legalizedBridgeMasks(c *stackAddressCheck, ins *ir.Instruction, id int) (areaBridgeMasks, int) {
	stack, maybe := c.bridgeMasks(id)
	count := len(ins.Args) - 1
	if callFloats(ins) != 0 {
		stack, maybe, count = stack<<1, maybe<<1, count+1
	}
	return areaBridgeMasks{stack: stack, maybe: maybe}, count
}

// reserveStackBridge adds the call record to the stack areas of p, a
// legalized program the caller owns, when one of its C calls goes through
// the area bridge.
func reserveStackBridge(p *ir.Program, options compileOptions) {
	c := stackBridgeProvenance(p, options)
	if c == nil {
		return
	}
	count := -1
	for id := range p.Instructions {
		ins := &p.Instructions[id]
		if ins.Op != ir.OpCallC {
			continue
		}
		if m, n := legalizedBridgeMasks(c, ins, id); m.stack|m.maybe != 0 {
			count = max(count, n)
		}
	}
	if count < 0 {
		return
	}
	slot := stackSlotBytes(targetArchitecture(options))
	p.StackAreas = append(p.StackAreas[:len(p.StackAreas):len(p.StackAreas)], ir.StackArea{Bytes: 8 * areaRecordWords(count), Align: slot})
}

// planStackBridges returns the area bridge plan of p, a legalized program
// whose source declared areas, or nil when no C call of p goes through the
// bridge.
func planStackBridges(p *ir.Program, areas []ir.StackArea, options compileOptions) *stackBridgePlan {
	slot := stackSlotBytes(targetArchitecture(options))
	if len(p.StackAreas) < 2 || p.StackAreas[len(p.StackAreas)-1].Bytes == slot {
		// No record: every legalized area is one slot.
		return nil
	}
	c := stackBridgeProvenance(p, options)
	if c == nil {
		return nil
	}
	region := len(p.StackAreas) - 1
	return &stackBridgePlan{check: c, recordSlot: region, regionBytes: region * slot, recordOffset: region * slot, regionAlign: stackRegionAlign(areas)}
}

// stackBridgeView is a plan seen from a selected program whose value IDs
// are the plan's from start.
type stackBridgeView struct {
	plan  *stackBridgePlan
	start int
}

// masks returns the masks of selected C call ins, whose arguments are the
// IR's, and its C argument count with the adapter.
func (v stackBridgeView) masks(program *machineProgram, ins *machineInstruction) areaBridgeMasks {
	var m areaBridgeMasks
	if v.plan == nil {
		return m
	}
	c := v.plan.check
	for k, id := range ins.Args[1:] {
		x := v.start + id
		if id < 0 || x >= c.n || stackBits(program.Values[id].Bits) != c.pointerBits {
			continue
		}
		switch c.state[x] {
		case stackFrame:
			m.stack |= 1 << k
		case stackMaybe:
			m.maybe |= 1 << k
		}
	}
	return m
}

// lowerAreaBridge rewrites selected C call ins, whose Args are the callee
// and the C arguments (the adapter and the target with float passing), as
// the area bridge's call: stores of the record, then a Go call of the
// bridge with the region and the layout. wide holds the 386 mask of
// two-word arguments.
func lowerAreaBridge(program *machineProgram, ins *machineInstruction, plan *stackBridgePlan, m areaBridgeMasks, wide uint16, options compileOptions, kind emissionKind) error {
	architecture := targetArchitecture(options)
	i386 := architecture == "386"
	value := func(v machine.SelectedValue) int {
		v.Param, v.EntrySlot, v.EntryReg = -1, -1, -1
		program.Values = append(program.Values, v)
		return len(program.Values) - 1
	}
	address := machine.SelectedValue{Bits: 64, Words: 1}
	if i386 {
		address.Bits = 32
	}
	// Each record word is a whole 8-byte store; on 386 of a two-word
	// value, zero-extended.
	stored := func(id int) int {
		if !i386 || program.Values[id].Words == 2 {
			return id
		}
		if v := program.Values[id]; v.Constant && v.Symbol == "" {
			return value(machine.SelectedValue{Bits: 64, Words: 2, Constant: true, Imm: uint64(uint32(v.Imm))})
		}
		dst := value(machine.SelectedValue{Bits: 64, Words: 2})
		program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mMove, Bits: 64, Dst: dst, A: id})
		return dst
	}
	constant := func(imm uint64) int {
		if i386 {
			return value(machine.SelectedValue{Bits: 64, Words: 2, Constant: true, Imm: imm})
		}
		return value(machine.SelectedValue{Words: 1, Constant: true, Imm: imm})
	}
	count := len(ins.Args) - 1
	region := value(address)
	program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mSlotAddress, Dst: region, Imm: 0})
	record := -1
	if !i386 {
		record = value(address)
		program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mSlotAddress, Dst: record, Imm: uint64(plan.recordSlot)})
	}
	raw := stored(region)
	words := make([]int, 0, areaRecordWords(count))
	words = append(words, raw, stored(ins.Args[0]), constant(areaHeader(count, m, wide)))
	for _, id := range ins.Args[1:] {
		words = append(words, stored(id))
	}
	// The optimized tier sizes the frame from the highest slot an
	// instruction names, so the last word's store goes through the
	// address of its own last slot.
	slots := 1
	if i386 {
		slots = 2
	}
	last := value(address)
	program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mSlotAddress, Dst: last, Imm: uint64(plan.recordSlot + slots*len(words) - 1)})
	for k, id := range words {
		switch {
		case i386:
			// 386 stores a pair through a plain address: each word
			// has a slot address of its own (4-byte slots).
			at := value(address)
			if k == len(words)-1 {
				program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mBinaryImmediate, Arithmetic: ir.OpSub, Bits: 32, Dst: at, A: last, Imm: 4})
			} else {
				program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mSlotAddress, Dst: at, Imm: uint64(plan.recordSlot + 2*k)})
			}
			program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: mStore64, Dst: -1, A: at, B: id})
		case k == len(words)-1:
			program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: machine.SelectedStoreOffset, Dst: -1, A: last, B: id})
		default:
			program.Instructions = append(program.Instructions, machine.SelectedInstruction{Op: machine.SelectedStoreOffset, Dst: -1, A: record, B: id, Disp: uint64(8 * k)})
		}
	}
	var linked uint64
	symbol := areaBridgeSymbol(architecture)
	if kind != emitText && kind != emitLayoutText {
		// The bridge's address belongs to the target process; a listing
		// names it, as it does the gateways.
		linked, _ = areaBridgeLink(architecture, symbol)
		if linked == 0 && cBridgeUnavailable != nil {
			return cBridgeUnavailable
		}
		if linked == 0 {
			return fmt.Errorf("Go-managed C call with stack-derived arguments on %s: %w", architecture, ErrBackendLimit)
		}
		symbol = ""
	}
	bridge := value(machine.SelectedValue{Words: 1, Constant: true, Imm: linked, Symbol: symbol})
	layout := constant(areaLayout(plan.regionBytes, plan.recordOffset, plan.regionAlign, options.Harden))
	ins.Op = mCallGo
	ins.Args = []int{bridge, raw, layout}
	ins.Imm = 0
	ins.Effect = nil
	return nil
}
