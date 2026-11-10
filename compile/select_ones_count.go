package compile

import (
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/regalloc"
	"github.com/moriyoshi/nyanjit/ir"
)

// appendOnesCount defines dst as the number of set bits of the width-bit
// value source. With native, the target counts a register in one
// SelectedCountZeros with Arithmetic OpOnesCount (physically machine.
// OpOnesCount); a 64-bit value in a register pair is counted word by word and
// the counts added. Otherwise it is the SWAR population count: sums of 2-, 4- and
// 8-bit fields, then of the bytes. The source is zero-extended, as every
// narrow value is, and no step sets a bit at or above width, because each
// field holds a count no larger than its own width. The steps therefore run
// at register width without narrowing. A 64-bit value in a register pair is
// counted half by half up to the bytes, which are then added. A mask may
// keep only width bits or all of the register: the one canImmediate accepts
// as an AND immediate is used, and otherwise the width-bit constant.
func appendOnesCount(p *machine.SelectedProgram, dst, source int, width, registerBits uint8, native bool, canImmediate func(ir.Opcode, uint8, uint64) bool) {
	bits := registerBits
	value := func(last bool, words uint8) int {
		if last {
			return dst
		}
		id := len(p.Values)
		p.Values = append(p.Values, machine.SelectedValue{Words: words, Param: -1, EntrySlot: -1, EntryReg: -1})
		return id
	}
	// The two ANDs of the 4-bit step share their constant.
	shared, sharedID := uint64(0), -1
	constant := func(v uint64) int {
		if sharedID >= 0 && v == shared {
			return sharedID
		}
		id := value(false, 1)
		p.Values[id].Constant = true
		p.Values[id].Imm = v
		p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedConst, Dst: id, Imm: v})
		shared, sharedID = v, id
		return id
	}
	binary := func(op ir.Opcode, a, b int, last bool) int {
		id := value(last, 1)
		p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedBinary, Arithmetic: op, Bits: bits, Dst: id, A: a, B: b})
		return id
	}
	and := func(a int, pattern uint64, w uint8, last bool) int {
		for _, m := range [...]uint64{pattern & (^uint64(0) >> (64 - w)), pattern & (^uint64(0) >> (64 - bits))} {
			if canImmediate(ir.OpAnd, bits, m) {
				id := value(last, 1)
				p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedBinaryImmediate, Arithmetic: ir.OpAnd, Bits: bits, Dst: id, A: a, B: -1, Imm: m})
				return id
			}
		}
		return binary(ir.OpAnd, a, constant(pattern&(^uint64(0)>>(64-w))), last)
	}
	shift := func(a int, count uint8) int {
		id := value(false, 1)
		p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedShift, Arithmetic: ir.OpShiftRight, Bits: bits, Dst: id, A: a, Imm: uint64(count)})
		return id
	}
	// bytes leaves in each byte of the w-bit x the count of its set bits;
	// when last, the final step defines dst.
	bytes := func(x int, w uint8, last bool) int {
		if w == 1 {
			return x
		}
		// Each 2-bit field: x - (x>>1 & 0b01).
		x = binary(ir.OpSub, x, and(shift(x, 1), 0x5555555555555555, w, false), last && w <= 2)
		if w > 2 {
			// Each 4-bit field: the sum of its two 2-bit fields.
			x = binary(ir.OpAdd, and(x, 0x3333333333333333, w, false), and(shift(x, 2), 0x3333333333333333, w, false), last && w <= 4)
		}
		if w > 4 {
			// Each byte: the sum of its two nibbles.
			x = and(binary(ir.OpAdd, x, shift(x, 4), false), 0x0f0f0f0f0f0f0f0f, w, last && w <= 8)
		}
		return x
	}
	// sum adds the byte counts of the w-bit x into its low byte; the count
	// needs 7 bits.
	sum := func(x int, w uint8, last bool) int {
		for step := uint8(8); step < w; step *= 2 {
			x = binary(ir.OpAdd, x, shift(x, step), false)
		}
		return and(x, 0x7f, w, last)
	}
	count := func(x int, w uint8, last bool) int {
		id := value(last, 1)
		p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedCountZeros, Arithmetic: ir.OpOnesCount, Bits: w, Dst: id, A: x})
		return id
	}
	if native && width <= registerBits {
		count(source, width, true)
		return
	}
	if width <= registerBits {
		x := bytes(source, width, true)
		switch {
		case width == 1:
			p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedMove, Dst: dst, A: x})
		case width > 8:
			sum(x, width, true)
		}
		return
	}
	// A register pair: the low word, and the high word shifted down.
	pair, _ := regalloc.IntegerRegisterWords(width, registerBits)
	shifted, low, high := value(false, pair), value(false, 1), value(false, 1)
	p.Instructions = append(p.Instructions,
		machine.SelectedInstruction{Op: machine.SelectedNarrow, Dst: low, A: source, Imm: uint64(registerBits)},
		machine.SelectedInstruction{Op: machine.SelectedShift, Arithmetic: ir.OpShiftRight, Bits: width, Dst: shifted, A: source, Imm: uint64(registerBits)},
		machine.SelectedInstruction{Op: machine.SelectedNarrow, Dst: high, A: shifted, Imm: uint64(registerBits)})
	var x int
	if native {
		x = binary(ir.OpAdd, count(low, registerBits, false), count(high, width-registerBits, false), false)
	} else {
		x = binary(ir.OpAdd, bytes(low, registerBits, false), bytes(high, width-registerBits, false), false)
		x = sum(x, registerBits, false)
	}
	p.Instructions = append(p.Instructions, machine.SelectedInstruction{Op: machine.SelectedMove, Dst: dst, A: x})
}
