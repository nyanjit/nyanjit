package arm64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

type vectorConcrete struct {
	word uint32
	text string
}

// The longest NEON expansion is the fourteen-word two-source table shuffle.
// Keep the complete plan on the stack, including optional listing text.
type concretePlan struct {
	parts [14]vectorConcrete
	n     int
}

func vectorPlan(ins machine.Instruction, stack abi.StackPractice, homes int, text bool) (concretePlan, error) {
	clearUnused(&ins)
	if !validVectorOperands(&ins) || !validSlot(ins.Slot, homes) {
		return concretePlan{}, machine.ErrUnsupportedOperation
	}
	format := func(f string, args ...any) string {
		if !text {
			return ""
		}
		return fmt.Sprintf(f, args...)
	}
	var plan concretePlan
	emit := func(word uint32) { plan.parts[plan.n].word = word; plan.n++ }
	vr := func(r backend.Register) uint32 { return uint32(backend.VectorNumber(r)) }
	a, b, c := vr(ins.A), vr(ins.B), vr(ins.C)
	copyVector := func(dst, src uint32) {
		if dst != src {
			emit(0x4ea01c00 | src<<16 | src<<5 | dst)
			if text {
				plan.parts[plan.n-1].text = format("mov %s.16B, %s.16B", registerName(vq, uint32(dst), 0), registerName(vq, uint32(src), 0))
			}
		}
	}
	if ins.Op == machine.OpVectorMove {
		copyVector(a, b)
		return plan, nil
	}
	if ins.Op == machine.OpVectorSpill || ins.Op == machine.OpVectorReload {
		base, offset := uint32(8), ins.Slot*8
		if stack == abi.StackPlatform {
			base, offset = 31, (ins.Slot+1+homes)*8
		}
		if offset < 0 || offset%16 != 0 || offset/16 > 4095 {
			return concretePlan{}, machine.ErrUnsupportedOperation
		}
		word, mnemonic := uint32(0x3d800000), "str"
		if ins.Op == machine.OpVectorReload {
			word, mnemonic = 0x3dc00000, "ldr"
		}
		baseName := ""
		if text {
			baseName = registerName(xnOrSP, uint32(base), 64)
		}
		emit(word | uint32(offset/16)<<10 | base<<5 | a)
		if text {
			plan.parts[plan.n-1].text = format("%s %s, [%s, #%d]", mnemonic, registerName(vq, uint32(a), 128), baseName, offset)
		}
		return plan, nil
	}
	size, suffix, _ := vectorLanes(ins.Bits)
	switch ins.Arithmetic {
	case op.OpVLoad, op.OpVStore:
		// LDR/STR Q: base plus an unsigned offset (Disp, a multiple of
		// 16), or plus an unscaled index register (LSL #0).
		word, mnemonic, data, base := uint32(0x3dc00000), "ldr", a, uint32(ins.B)
		if ins.Arithmetic == op.OpVStore {
			word, mnemonic, data, base = 0x3d800000, "str", b, uint32(ins.A)
		}
		address := ""
		if text {
			address = registerName(xnOrSP, base, 64)
		}
		if ins.Indexed {
			word = word&^0x01000000 | 0x00206800 | uint32(ins.C)<<16
			if text {
				address += ", " + registerName(xnOrZR, uint32(ins.C), 64)
			}
		}
		emit(word | uint32(ins.Disp/16)<<10 | base<<5 | data)
		if text {
			if ins.Disp != 0 {
				address += format(", #%d", ins.Disp)
			}
			plan.parts[plan.n-1].text = format("%s %s, [%s]", mnemonic, registerName(vq, data, 128), address)
		}
	case op.OpVZero:
		emit(0x4f00e400 | a)
		if text {
			plan.parts[plan.n-1].text = format("movi %s.16B, #0", registerName(vq, uint32(a), 0))
		}
	case op.OpVSplat:
		gpr := "W"
		if ins.Bits == 64 {
			gpr = "X"
		}
		emit(0x4e000c00 | (1<<size)<<16 | uint32(ins.B)<<5 | a)
		if text {
			plan.parts[plan.n-1].text = format("dup %s.%s, %s", registerName(vq, uint32(a), 0), suffix, registerNameFor(gpr, uint32(ins.B)))
		}
	case op.OpVExtract:
		imm5 := (uint32(ins.Imm) << (size + 1)) | 1<<size
		word := uint32(0x0e003c00)
		gpr := "W"
		_, _, lane := vectorLanes(ins.Bits)
		if ins.Bits == 64 {
			word |= 1 << 30
			gpr = "X"
		}
		emit(word | imm5<<16 | b<<5 | uint32(ins.A))
		if text {
			plan.parts[plan.n-1].text = format("umov %s, %s.%s[%d]", registerNameFor(gpr, uint32(ins.A)), registerName(vq, uint32(b), 0), lane, ins.Imm)
		}
	case op.OpVInsert, op.OpVInsertZero:
		if ins.Bits == 64 && ins.Imm == 1 && ins.C == 31 && a != b {
			// Zeroing the upper half of a copy: MOV Va.8B, Vb.8B (ORR) does
			// both.
			emit(0x0ea01c00 | b<<16 | b<<5 | a)
			if text {
				plan.parts[plan.n-1].text = format("mov %s.8B, %s.8B", registerName(vq, uint32(a), 0), registerName(vq, uint32(b), 0))
			}
			break
		}
		copyVector(a, b)
		imm5 := (uint32(ins.Imm) << (size + 1)) | 1<<size
		gpr := "W"
		if ins.Bits == 64 {
			gpr = "X"
		}
		_, _, lane := vectorLanes(ins.Bits)
		emit(0x4e001c00 | imm5<<16 | uint32(ins.C)<<5 | a)
		if text {
			plan.parts[plan.n-1].text = format("ins %s.%s[%d], %s", registerName(vq, uint32(a), 0), lane, ins.Imm, registerNameFor(gpr, uint32(ins.C)))
		}
	case op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight:
		// SHL, USHR, SSHR, SLI and SRI take the lane width and count in
		// immh:immb: esize + count left, 2*esize - count right.
		esize := uint64(ins.Bits)
		count := ins.Imm
		rotate := ins.Arithmetic == op.OpRotateLeft || ins.Arithmetic == op.OpRotateRight
		arithmetic := ins.Arithmetic == op.OpShiftRightArithmetic
		if rotate {
			count %= esize
		}
		if arithmetic && count >= esize {
			// SSHR by the lane width fills every lane with its sign.
			count = esize
		}
		if !rotate && !arithmetic && count >= esize {
			emit(0x4f00e400 | a)
			if text {
				plan.parts[plan.n-1].text = format("movi %s.16B, #0", registerName(vq, uint32(a), 0))
			}
			break
		}
		if count == 0 {
			copyVector(a, b)
			break
		}
		left := ins.Arithmetic == op.OpShiftLeft || ins.Arithmetic == op.OpRotateLeft
		shift := func(dst, src uint32, left bool, count uint64) {
			base, immediate, mnemonic := uint32(0x6f000400), uint32(2*esize-count), "ushr"
			if arithmetic {
				base, mnemonic = 0x4f000400, "sshr"
			}
			if left {
				base, immediate, mnemonic = 0x4f005400, uint32(esize+count), "shl"
			}
			emit(base | immediate<<16 | src<<5 | dst)
			if text {
				plan.parts[plan.n-1].text = format("%s %s.%s, %s.%s, #%d", mnemonic, registerName(vq, uint32(dst), 0), suffix, registerName(vq, uint32(src), 0), suffix, count)
			}
		}
		if rotate && a != b {
			shift(a, b, left, count)
			// Insert the complementary bits while retaining the first half.
			base, immediate, mnemonic := uint32(0x6f005400), uint32(esize+esize-count), "sli"
			if left {
				base, immediate, mnemonic = 0x6f004400, uint32(2*esize-(esize-count)), "sri"
			}
			emit(base | immediate<<16 | b<<5 | a)
			if text {
				plan.parts[plan.n-1].text = format("%s %s.%s, %s.%s, #%d", mnemonic, registerName(vq, uint32(a), 0), suffix, registerName(vq, uint32(b), 0), suffix, esize-count)
			}
			break
		}
		// V30 is reserved for expansion. Computing this half first permits
		// destination/input aliasing without losing the original lanes.
		if rotate {
			shift(30, b, !left, esize-count)
		}
		shift(a, b, left, count)
		if rotate {
			emit(0x4ea01c00 | 30<<16 | a<<5 | a)
			if text {
				plan.parts[plan.n-1].text = format("orr %s.16B, %s.16B, V30.16B", registerName(vq, uint32(a), 0), registerName(vq, uint32(a), 0))
			}
		}
	case op.OpVCarrylessMul:
		// Imm bit 0 selects the doubleword of B and bit 1 that of C. PMULL
		// multiplies both low doublewords and PMULL2 both high ones; a mixed
		// selector first swaps the halves of one input into V31.
		swap := func(src uint32) uint32 {
			emit(0x6e004000 | src<<16 | src<<5 | 31)
			if text {
				plan.parts[plan.n-1].text = format("ext V31.16B, %s.16B, %s.16B, #8", registerName(vq, uint32(src), 0), registerName(vq, uint32(src), 0))
			}
			return 31
		}
		x, y := b, c
		switch ins.Imm {
		case 1:
			x = swap(b)
		case 2:
			y = swap(c)
		}
		word, mnemonic, arrangement := uint32(0x0ee0e000), "pmull", "1D"
		if ins.Imm == 3 {
			word, mnemonic, arrangement = 0x4ee0e000, "pmull2", "2D"
		}
		emit(word | y<<16 | x<<5 | a)
		if text {
			plan.parts[plan.n-1].text = format("%s %s.1Q, %s.%s, %s.%s", mnemonic, registerName(vq, uint32(a), 0), registerName(vq, uint32(x), 0), arrangement, registerName(vq, uint32(y), 0), arrangement)
		}
	case op.OpVCompare, op.OpVFCompare, op.OpSelect:
		if err := maskPlan(&plan, ins, text); err != nil {
			return concretePlan{}, err
		}
	case op.OpVMaskBits:
		// Wider lanes (Imm, the mask's lane width) narrow to bytes in V31
		// first.
		b = narrowMask(&plan, uint8(ins.Imm), b, text)
		// Periodic bit weights, constructed without an aligned literal pool.
		parts := immediatePlan(0x8040201008040201)
		for _, part := range parts.parts[:parts.n] {
			emit(part.word(16))
			if text {
				plan.parts[plan.n-1].text = format("%s X16, #%d, lsl #%d", part.op, part.imm, part.shift)
			}
		}
		emit(0x4e080c00 | 16<<5 | 30)
		if text {
			plan.parts[plan.n-1].text = "dup V30.2D, X16"
		}
		emit(0x4e201c00 | 30<<16 | b<<5 | 30)
		if text {
			plan.parts[plan.n-1].text = format("and V30.16B, %s.16B, V30.16B", registerName(vq, uint32(b), 0))
		}
		emit(0x6e004000 | 30<<16 | 30<<5 | 31)
		if text {
			plan.parts[plan.n-1].text = "ext V31.16B, V30.16B, V30.16B, #8"
		}
		emit(0x4e003800 | 31<<16 | 30<<5 | 30)
		if text {
			plan.parts[plan.n-1].text = "zip1 V30.16B, V30.16B, V31.16B"
		}
		emit(0x4e71b800 | 30<<5 | 30)
		if text {
			plan.parts[plan.n-1].text = "addv H30, V30.8H"
		}
		emit(0x0e023c00 | 30<<5 | uint32(ins.A))
		if text {
			plan.parts[plan.n-1].text = format("umov %s, V30.H[0]", registerName(xnOrZR, uint32(ins.A), 32))
		}
	case op.OpVShuffle, op.OpVExtendUnsigned, op.OpVExtendSigned:
		if err := lanePlan(&plan, ins, a, b, c, text); err != nil {
			return concretePlan{}, err
		}
	case op.OpVNarrowSigned, op.OpVNarrowUnsigned, op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned:
		if err := narrowMinMaxPlan(&plan, ins, text); err != nil {
			return concretePlan{}, err
		}
	case op.OpFAdd, op.OpFSub, op.OpFMul, op.OpFDiv, op.OpFMin, op.OpFMax, op.OpFSqrt,
		op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned:
		if err := floatLanePlan(&plan, ins, text); err != nil {
			return concretePlan{}, err
		}
	case op.OpAdd, op.OpSub, op.OpMul, op.OpAnd, op.OpOr, op.OpXor:
		base, mnemonic := uint32(0x4e208400), "add"
		switch ins.Arithmetic {
		case op.OpSub:
			base, mnemonic = 0x6e208400, "sub"
		case op.OpMul:
			if ins.Bits == 64 {
				return concretePlan{}, machine.ErrUnsupportedOperation
			}
			base, mnemonic = 0x4e209c00, "mul"
		case op.OpAnd:
			base, mnemonic = 0x4e201c00, "and"
			size = 0
			suffix = "16B"
		case op.OpOr:
			base, mnemonic = 0x4ea01c00, "orr"
			size = 0
			suffix = "16B"
		case op.OpXor:
			base, mnemonic = 0x6e201c00, "eor"
			size = 0
			suffix = "16B"
		}
		emit(base | size<<22 | c<<16 | b<<5 | a)
		if text {
			plan.parts[plan.n-1].text = format("%s %s.%s, %s.%s, %s.%s", mnemonic, registerName(vq, uint32(a), 0), suffix, registerName(vq, uint32(b), 0), suffix, registerName(vq, uint32(c), 0), suffix)
		}
	default:
		return concretePlan{}, machine.ErrUnsupportedOperation
	}
	return plan, nil
}

// Vector visits an allocated NEON integer operation.
func (e *ByteAssembler) Vector(ins machine.Instruction) error {
	if cryptoEnabled && cryptoInstruction(ins) {
		return e.emitCrypto(ins)
	}
	if !e.require((validInstructionRegisters(&ins))) {
		return machine.ErrUnsupportedOperation
	}

	plan, err := vectorPlan(ins, e.stack, e.goHomes, false)
	if err != nil {
		return err
	}
	for _, n := range plan.parts[:plan.n] {
		e.words = append(e.words, n.word)
	}
	return nil
}

// Vector renders the identical NEON expansion as text.
func (e *TextAssembler) Vector(ins machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.Vector(ins) }); err != nil {
		return err
	}
	if cryptoEnabled && cryptoInstruction(ins) {
		return e.emitCrypto(ins)
	}
	plan, err := vectorPlan(ins, e.stack, e.goHomes, true)
	if err != nil {
		return err
	}
	for _, n := range plan.parts[:plan.n] {
		e.line("%s", n.text)
	}
	return nil
}

// VectorSize measures the expansion before physical PC assignment.
func VectorSize(ins machine.Instruction, stack abi.StackPractice, homes int) int {
	clearUnused(&ins)
	if !validVectorOperands(&ins) || !validSlot(ins.Slot, homes) {
		return 0
	}
	// Sizing only needs word counts, not concrete words or listing strings.
	// Keep the encoding-plan constraints here; the parity test covers every
	// operation, width, lane and destination/input alias arrangement.
	switch ins.Op {
	case machine.OpVectorMove:
		if ins.A == ins.B {
			return 0
		}
		return 4
	case machine.OpVectorSpill, machine.OpVectorReload:
		offset := ins.Slot * 8
		if stack == abi.StackPlatform {
			offset = (ins.Slot + 1 + homes) * 8
		}
		if offset%16 != 0 || offset/16 > 4095 {
			return 0
		}
		return 4
	}
	switch ins.Arithmetic {
	case op.OpVLoad, op.OpVStore, op.OpVZero, op.OpVSplat, op.OpVExtract,
		op.OpAdd, op.OpSub, op.OpAnd, op.OpOr, op.OpXor:
		return 4
	case op.OpFAdd, op.OpFSub, op.OpFMul, op.OpFDiv, op.OpFMin, op.OpFMax, op.OpFSqrt,
		op.OpFFromSigned, op.OpFFromUnsigned, op.OpFToSigned, op.OpFToUnsigned:
		return 4
	case op.OpVInsert, op.OpVInsertZero:
		if ins.A == ins.B || ins.Bits == 64 && ins.Imm == 1 && ins.C == 31 {
			return 4
		}
		return 8
	case op.OpMul:
		if ins.Bits == 64 {
			return 0
		}
		return 4
	case op.OpVCarrylessMul:
		if ins.Imm == 1 || ins.Imm == 2 {
			return 8
		}
		return 4
	case op.OpVCompare, op.OpVFCompare, op.OpSelect:
		plan, err := vectorPlan(ins, stack, homes, false)
		if err != nil {
			return 0
		}
		return plan.n * 4
	case op.OpVMaskBits:
		narrow := 0
		for bits := ins.Imm; bits > 8; bits /= 2 {
			narrow++
		}
		return (immediatePlan(0x8040201008040201).n + 6 + narrow) * 4
	case op.OpVShuffle, op.OpVExtendUnsigned, op.OpVExtendSigned:
		plan, err := vectorPlan(ins, stack, homes, false)
		if err != nil {
			return 0
		}
		return plan.n * 4
	case op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight,
		op.OpVNarrowSigned, op.OpVNarrowUnsigned, op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned:
		plan, err := vectorPlan(ins, stack, homes, false)
		if err != nil {
			return 0
		}
		return plan.n * 4
	default:
		return 0
	}
}

// vectorLanes is the size field, the arrangement of a full 128-bit vector
// and the element name of a lane width.
func vectorLanes(bits uint8) (uint32, string, string) {
	switch bits {
	case 8:
		return 0, "16B", "B"
	case 16:
		return 1, "8H", "H"
	case 32:
		return 2, "4S", "S"
	case 64:
		return 3, "2D", "D"
	}
	return 0, "", ""
}
