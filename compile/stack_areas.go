package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// Stack areas (ir.StackArea) are reserved spill slots at the bottom of the
// slot space: the frame on a platform stack, the workspace otherwise. Both
// tiers place area i at the slots after those of areas 0 to i-1, zero them
// all when the function is entered, and address them with
// machine.OpSlotAddress. Slot addresses are word-aligned (4 bytes on 386,
// whose stacks ABI0 and cdecl align to 4, 8 elsewhere, since a Go-ABI stack
// is only 8-byte aligned on most targets): an area aligned above that takes
// the extra slots its alignment needs and rounds its address up at run
// time. Alignments up to stackMoveGuarantee keep that rounding when a
// goroutine stack moves.

// stackSlotBytes is the size of one spill slot on architecture: its
// pointer's, which on WebAssembly is that of a shadow stack word.
func stackSlotBytes(architecture string) int {
	if architecture == "386" || architecture == "wasm" {
		return 4
	}
	return 8
}

// stackAreaSlots returns the slots area takes with slotBytes-wide slots
// whose addresses are frameAlign-aligned, and the alignment its address is
// rounded up to at run time, 0 for none: an area aligned above frameAlign
// takes the slots that cover its alignment's slack.
func stackAreaSlots(area ir.StackArea, slotBytes, frameAlign int) (int, int) {
	words := (area.Bytes + slotBytes - 1) / slotBytes
	if area.Align > frameAlign {
		return words + (area.Align-frameAlign+slotBytes-1)/slotBytes, area.Align
	}
	return words, 0
}

// stackAreaWords returns the slots all of areas take with slotBytes-wide
// slots, which are slotBytes-aligned (the SSA pipeline's slots).
func stackAreaWords(areas []ir.StackArea, slotBytes int) int {
	total := 0
	for _, area := range areas {
		words, _ := stackAreaSlots(area, slotBytes, slotBytes)
		total += words
	}
	return total
}

// stackRegionAlign is the alignment the area bridge's copy of areas keeps
// (stack_bridge.go): their largest, and at least 16, so that an address a
// front end rounds up to 16 at run time rounds the same way in the copy.
func stackRegionAlign(areas []ir.StackArea) int {
	align := 16
	for _, area := range areas {
		align = max(align, area.Align)
	}
	return align
}

// checkStackAreas applies the target rules for stack areas that Lower
// checks in both tiers: alignment, address width and the slot budget. The
// uses of their addresses are checkStackAddresses' (stack_addresses.go).
func checkStackAreas(areas []ir.StackArea, code []ir.Instruction, options compileOptions) error {
	if len(areas) == 0 {
		return nil
	}
	arch := targetArchitecture(options)
	slotBytes := stackSlotBytes(arch)
	for i, area := range areas {
		if area.Align > stackMoveGuarantee {
			return fmt.Errorf("stack area %d: alignment %d exceeds %d, the alignment a goroutine stack move keeps: %w", i, area.Align, stackMoveGuarantee, ErrBackendLimit)
		}
	}
	if words := stackAreaWords(areas, slotBytes); words > maxSpillSlots {
		return &LimitError{Kind: LimitSpillWords, Needed: words, Limit: maxSpillSlots, Arch: arch, Detail: "stack areas"}
	}
	for id := range code {
		ins := &code[id]
		switch ins.Op {
		case ir.OpStackAddress:
			if int(instructionBits(*ins)) != 8*slotBytes {
				return fmt.Errorf("stack address at value %d has %d bits; %s addresses have %d: %w", id, instructionBits(*ins), arch, 8*slotBytes, ErrBackendLimit)
			}
		}
	}
	return nil
}

// stackLegalization is the slot layout the legalizer gives a program's
// stack areas: area i starts at slots[i], and its address is rounded up to
// align[i] bytes, unless that is 0.
type stackLegalization struct {
	slots []int
	align []int
	words int
	// zeroAt is the first instruction after the entry parameters, where
	// the zeroing code goes; -1 for none.
	zeroAt int
}

// prepareStack lays out the source's stack areas. The legalized program has
// one word-sized area per slot, so OpStackAddress names its first slot.
func (l *vectorLegalizer) prepareStack() {
	areas := l.source.StackAreas
	slotBytes := int(l.bits / 8)
	s := &stackLegalization{slots: make([]int, len(areas)), align: make([]int, len(areas))}
	for i, area := range areas {
		words, align := stackAreaSlots(area, slotBytes, slotBytes)
		s.slots[i], s.align[i] = s.words, align
		s.words += words
	}
	for s.zeroAt < len(l.source.Instructions) && l.source.Instructions[s.zeroAt].Op == ir.OpParam {
		s.zeroAt++
	}
	l.out.StackAreas = make([]ir.StackArea, s.words)
	for i := range l.out.StackAreas {
		l.out.StackAreas[i] = ir.StackArea{Bytes: slotBytes, Align: slotBytes}
	}
	l.stack = s
}

// placeStackZero assigns the leading zero stores to a block. With no
// parameters the original entry may also be a loop target. Give the
// stores their own entry in that case, keeping every original label
// (including aliases) on the first source instruction.
func placeStackZero(c *ir.Control) {
	first := 0
	for c.Steps[first].IsLabel {
		first++
	}
	entry := make([]bool, len(c.Labels))
	for _, label := range c.Steps[:first] {
		entry[label.Label] = true
	}
	for i := first; i < len(c.Steps); i++ {
		step := &c.Steps[i]
		if step.IsLabel {
			continue
		}
		hit := false
		switch step.Term {
		case ir.TermJump:
			hit = entry[step.To]
		case ir.TermBranch, ir.TermAccess:
			hit = entry[step.To] || entry[step.Other]
		case ir.TermSwitch:
			hit = entry[step.To]
			for _, label := range step.Cases {
				hit = hit || entry[label]
			}
		}
		if hit {
			label := resultLabel(c, nil)
			c.Steps = append([]ir.ControlStep{
				{IsLabel: true, Label: label},
				{Term: ir.TermJump, To: c.Steps[0].Label, End: c.Steps[first].Start},
			}, c.Steps...)
			return
		}
	}
	c.Steps[first].Start = 0
}

// zeroStack stores zero to every stack slot, or with skipZero to the last
// one only. Each base address covers 256 slots, so every store's
// displacement folds on every target. The last slot gets an address of its
// own: the optimized tier sizes the frame from the highest slot an
// instruction names.
func (l *vectorLegalizer) zeroStack() {
	s := l.stack
	slotBytes := int(l.bits / 8)
	zero := l.constant(l.bits, 0)
	if l.skipZero {
		// Func.SkipStackAreaZeroing: only the last slot is stored, so that
		// the optimized tier's frame, sized from the highest slot an
		// instruction names, still holds every area. A dead address alone
		// would not survive selection.
		last := l.emit(ir.Instruction{Op: ir.OpStackAddress, Bits: l.bits, Imm: uint64(s.words - 1)})
		if l.bits == 64 {
			l.emit(ir.Instruction{Op: ir.OpStore64, A: last, B: zero})
		} else {
			l.emit(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: last, B: zero, Aligned: true})
		}
		return
	}
	for first := 0; first < s.words; first += 256 {
		base := l.emit(ir.Instruction{Op: ir.OpStackAddress, Bits: l.bits, Imm: uint64(first)})
		for k := first; k < min(first+256, s.words); k++ {
			address := base
			if k == s.words-1 && k != first {
				address = l.emit(ir.Instruction{Op: ir.OpStackAddress, Bits: l.bits, Imm: uint64(k)})
			} else if k != first {
				address = l.binary(ir.OpAdd, l.bits, base, l.constant(l.bits, uint64((k-first)*slotBytes)))
			}
			if l.bits == 64 {
				l.emit(ir.Instruction{Op: ir.OpStore64, A: address, B: zero})
			} else {
				l.emit(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: address, B: zero, Aligned: true})
			}
		}
	}
}

// stackAddress legalizes OpStackAddress id of area ins.Imm.
func (l *vectorLegalizer) stackAddress(id int, ins ir.Instruction) {
	s := l.stack
	area := int(ins.Imm)
	result := l.emit(ir.Instruction{Op: ir.OpStackAddress, Bits: ins.Bits, Imm: uint64(s.slots[area])})
	bits := selectedInstructionBits(ins)
	slotBytes := int(l.bits / 8)
	switch align := s.align[area]; {
	case align == 16 && slotBytes == 8:
		// Slots are 8-byte aligned: adding the address's bit 3 rounds
		// it up to 16 within the area's extra word.
		low := l.binary(ir.OpAnd, bits, result, l.constant(bits, 8))
		result = l.binary(ir.OpAdd, bits, result, low)
	case align != 0:
		// Round up within the area's extra slots: the address is
		// slotBytes-aligned, so adding align - slotBytes reaches the
		// next multiple of align.
		mask := ^uint64(align - 1)
		if bits < 64 {
			mask &= 1<<bits - 1
		}
		up := l.binary(ir.OpAdd, bits, result, l.constant(bits, uint64(align-slotBytes)))
		result = l.binary(ir.OpAnd, bits, up, l.constant(bits, mask))
	}
	l.values[id] = legalizedValue{lanes: l.lane(result)}
}
