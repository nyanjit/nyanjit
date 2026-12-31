package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// baselineStack lays out a function's stack areas in the baseline engine.
// Engine slots are 8 bytes on every target, so area i takes the engine
// slots from base[i], at the bottom of the frame or workspace; an area
// aligned above the slots' own alignment (stackSlotBytes: 4 on 386, 8
// elsewhere) takes the slots its alignment's slack needs and rounds its
// address up at run time.
// The prologue zeroes every area slot once the frame is final, unless
// Func.SkipStackAreaZeroing leaves them as it finds them.
type baselineStack struct {
	areas []ir.StackArea
	// block is one more than the block whose segment declared areas last,
	// so a segment the engine records again does not declare them twice.
	block int
	base  []int32
	// align is each area's run-time alignment, 0 for none.
	align []int
	slots int32
	// End of the entry prefix that can only write zero into fresh areas.
	zeroEnd uint32
	// first is the number of slots reserved below the areas: one on arm64
	// for an AAPCS64 frame record's LR (frameRecord).
	first int32
	// record is the number of slots above the areas that hold the area
	// bridge's call record (stack_bridge.go); the prologue leaves them.
	record int32
}

func (s *baselineStack) reset() {
	s.areas, s.base, s.align = s.areas[:0], s.base[:0], s.align[:0]
	s.zeroEnd = 0
	s.block, s.slots, s.first, s.record = 0, 0, 0, 0
}

// reserveRecord reserves words slots above the areas for the area bridge's
// call record, in place of any reserved before.
func (s *baselineStack) reserveRecord(words int32) {
	s.slots += words - s.record
	s.record = words
}

// recordSlot is the first slot of the call record, which follows the
// areas.
func (s *baselineStack) recordSlot() int32 { return s.slots - s.record }

// reserve keeps the first n slots out of the areas and the spills.
func (s *baselineStack) reserve(n int32) {
	s.first, s.slots = n, n
}

// declare adds the areas of the segment that starts block block; slots
// addresses are frameAlign-aligned.
func (s *baselineStack) declare(block int, areas []ir.StackArea, frameAlign int) {
	if s.block == block+1 {
		return
	}
	s.block = block + 1
	for _, area := range areas {
		words, align := stackAreaSlots(area, 8, frameAlign)
		s.areas = append(s.areas, area)
		s.base = append(s.base, s.slots)
		s.align = append(s.align, align)
		s.slots += int32(words)
	}
}

// address checks OpStackAddress id, which ins is.
func (s *baselineStack) address(e *baselineEngine, id int, ins *ir.Instruction) error {
	if ins.Imm >= uint64(len(s.areas)) {
		return baselineInvalid(id, ins.Op, "stack area %d is not declared", ins.Imm)
	}
	if bits := int(e.recs[id].bits); bits != 8*stackSlotBytes(e.target.architecture) {
		return fmt.Errorf("stack address at value %d has %d bits on %s: %w", id, bits, e.target.architecture, ErrBackendLimit)
	}
	return nil
}

// check applies Lower's stack area rules once the function is recorded.
func (s *baselineStack) check(e *baselineEngine) error {
	if len(s.areas) == 0 {
		return nil
	}
	return checkStackAreas(s.areas, nil, e.options)
}

// zeroPairs counts the prefix reachable with SP-relative STP. The
// platform frame header also consumes part of its signed offset range.
func (s *baselineStack) zeroPairs(e *baselineEngine) int {
	if !e.optimizeARM64() {
		return 0
	}
	n := 0
	for slot := s.first; slot+1 < s.slots-s.record && arm64PairFits(e, uint64(slot)); slot += 2 {
		n++
	}
	return n
}

// zeroRecords is the number of prologue records that zero the areas.
func (s *baselineStack) zeroRecords(e *baselineEngine) int {
	if s.slots-s.record == s.first || e.skipAreaZero {
		return 0
	}
	n := int(s.slots-s.record-s.first) - s.zeroPairs(e)
	if e.archID != archARM64 {
		n++ // the transit register's zero
	}
	return n
}

// zero appends the records that zero every area slot through the transit
// register, which holds no entry argument on any target, or on arm64
// from XZR (arm64ZR).
func (s *baselineStack) zero(e *baselineEngine, add func(bPhys)) {
	if s.slots-s.record == s.first || e.skipAreaZero {
		return
	}
	r := arm64ZR
	if e.archID != archARM64 {
		r = e.m.transit
		add(bPhys{k: pkConst, a: r, w: 64})
	}
	slot := s.first
	for range s.zeroPairs(e) {
		add(bPhys{k: pkSpillPair, a: r, b: r, w: 64, imm: uint64(slot)})
		slot += 2
	}
	for ; slot < s.slots-s.record; slot++ {
		add(bPhys{k: pkSpill, a: r, w: 64, imm: uint64(slot)})
	}
}

// lowerStackAddress lowers OpStackAddress record i: the address of its
// area's first slot, rounded up at run time through the transit register
// for an area aligned above the slots: to 16 bytes on 8-byte aligned slots
// by adding the address's bit 3, otherwise by adding the slack and masking.
func (e *baselineEngine) lowerStackAddress(i uint32, r *bRec) {
	a := &e.alloc
	if e.stackAddressUnused(i) {
		// Its accesses address the frame's base (displaceAddresses).
		return
	}
	dst := e.def(i, bankGP, 0)
	e.put(bPhys{k: pkSlotAddress, a: dst, w: r.bits, imm: uint64(e.stack.base[r.imm])})
	frameAlign := stackSlotBytes(e.target.architecture)
	switch align := e.stack.align[r.imm]; {
	case align == 16 && frameAlign == 8:
		t := e.m.transit
		e.put(bPhys{k: pkConst, a: t, imm: 8})
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpAnd), w: 64, a: t, b: t, c: dst})
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpAdd), w: 64, a: dst, b: dst, c: t})
		a.flags = true
		a.used |= regBit(t)
	case align != 0:
		mask := ^uint64(align - 1)
		if r.bits < 64 {
			mask &= 1<<r.bits - 1
		}
		if e.target.architecture == "386" {
			// The transit register is an XMM register; x86 adds and
			// masks a 32-bit immediate in place.
			e.put(bPhys{k: pkOpImm, sub: uint8(ir.OpAdd), w: r.bits, a: dst, b: dst, c: noReg, imm: uint64(align - frameAlign)})
			e.put(bPhys{k: pkOpImm, sub: uint8(ir.OpAnd), w: r.bits, a: dst, b: dst, c: noReg, imm: mask})
			a.flags = true
			break
		}
		t := e.m.transit
		e.put(bPhys{k: pkConst, a: t, imm: uint64(align - frameAlign)})
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpAdd), w: r.bits, a: dst, b: dst, c: t})
		e.put(bPhys{k: pkConst, a: t, imm: mask})
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpAnd), w: r.bits, a: dst, b: dst, c: t})
		a.flags = true
		a.used |= regBit(t)
	}
	e.defined(i)
}
