package compile

import "github.com/moriyoshi/nyanjit/ir"

// lowerOnesCount lowers OpOnesCount of the w-bit value in register s into d
// on a target with 64-bit general registers. It writes the SWAR population
// count, as the optimized tier's selection does, in records of operations
// every such target encodes: shifts, and, sub and add. One temporary holds
// the shifted operand; a second holds the masks that are no immediate of
// AND. Both come from the allocator, so the expansion writes no register an
// encoder keeps for itself, and d may be s: s is read only by the first two
// records, before d is written.
//
// The value is zero-extended, and no step sets a bit at or above w, so the
// records run at 64 bits, or at 32 on amd64 and arm64, whose 32-bit forms
// are shorter and zero-extend, without narrowing. A mask may keep only w
// bits or all of the record's width: the one an AND takes as an immediate
// is used, and otherwise the w-bit one, the cheaper constant.
func (e *baselineEngine) lowerOnesCount(w uint8, d, s int8) {
	bits := uint8(64)
	if w <= 32 && (e.archID == archAMD64 || e.archID == archARM64) {
		bits = 32
	}
	full, limit := ^uint64(0)>>(64-bits), ^uint64(0)>>(64-w)
	patterns := [...]uint64{0x5555555555555555, 0x3333333333333333, 0x0f0f0f0f0f0f0f0f, 0x7f}
	and := bRec{op: ir.OpAnd, bits: bits}
	var masks [len(patterns)]uint64
	var folded [len(patterns)]bool
	needed := false
	for k, pattern := range patterns {
		masks[k] = pattern & limit
		for _, m := range [...]uint64{pattern & limit, pattern & full} {
			if e.foldable(&and, 1, m) {
				masks[k], folded[k] = m, true
				break
			}
		}
		needed = needed || !folded[k]
	}
	lock := regBit(d) | regBit(s)
	t := e.allocReg(bankGP, lock, -1, false)
	lock |= regBit(t)
	e.alloc.used |= regBit(t)
	m := noReg
	if needed {
		m = e.allocReg(bankGP, lock, -1, false)
		e.alloc.used |= regBit(m)
	}
	op := func(o ir.Opcode, dst, a, b int8) {
		e.put(bPhys{k: pkOp, sub: uint8(o), w: bits, a: dst, b: a, c: b})
	}
	shift := func(dst, a int8, count uint8) {
		e.put(bPhys{k: pkOp, sub: uint8(ir.OpShiftRight), w: bits, a: dst, b: a, imm: uint64(count)})
	}
	loaded := -1
	mask := func(dst, a int8, k int) {
		if folded[k] {
			e.put(bPhys{k: pkOpImm, sub: uint8(ir.OpAnd), w: bits, a: dst, b: a, c: noReg, imm: masks[k]})
			return
		}
		if loaded != k {
			e.put(bPhys{k: pkConst, a: m, imm: masks[k]})
			loaded = k
		}
		op(ir.OpAnd, dst, a, m)
	}
	// Each 2-bit field: x - (x>>1 & 0b01).
	shift(t, s, 1)
	mask(t, t, 0)
	op(ir.OpSub, d, s, t)
	// Each 4-bit field: the sum of its two 2-bit fields.
	shift(t, d, 2)
	mask(t, t, 1)
	mask(d, d, 1)
	op(ir.OpAdd, d, d, t)
	// Each byte: the sum of its two nibbles.
	shift(t, d, 4)
	op(ir.OpAdd, d, d, t)
	mask(d, d, 2)
	if w > 8 {
		// The low byte accumulates every byte; the count needs 7 bits.
		for step := uint8(8); step < w; step *= 2 {
			shift(t, d, step)
			op(ir.OpAdd, d, d, t)
		}
		mask(d, d, 3)
	}
}
