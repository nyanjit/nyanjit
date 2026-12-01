package ppc64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// Vectors live in the VMX registers v0-v31 (VSR32-63), which are
// backend.VectorRegister(32+n); v0 and v1 are expansion temporaries and
// never allocation homes, as are r11 and r12. A register holds a vector in
// natural little-endian order: after a load, the doubleword the ISA numbers
// 1 holds memory bytes 0-7 and doubleword 0 bytes 8-15, so each, moved to a
// general register, is the little-endian integer at its memory offset. A
// lane is then the bits at (lane × width) mod 64 of the doubleword lane ×
// width / 64 counts from the low end: element-numbered instructions (splat,
// shifts by vector) see big-endian numbers, which the expansions translate.

// The vector forms are seven concrete opcodes, each with its extended
// opcode in Imm (vdq: in Shift, with the displacement in Imm):
//   - vx: VX form, VRT A, VRA B, VRB C (vsplt*: UIM in Shift, vspltis*:
//     SIM in Shift);
//   - va: VA form, VRT A, VRA B, VRB C, VRC D;
//   - vc: VC form, VRT A, VRA B, VRB C, record bit clear;
//   - vsxx: VSX X form, XT/XS A (VSR 0-63), RA B, RB C; also the moves
//     between VSRs and GPRs (mtvsrd: XT A, RA B; mfvsrd, mfvsrld: RA A,
//     XS B);
//   - xx3: XX3 form, XT A, XA B, XB C (VSR 0-63); xxpermdi: DM in Shift;
//   - xx2: XX2 form, XT A, XB C; xxspltw: UIM in Shift;
//   - vdq: DQ form (POWER9 lxv and stxv), XT/XS A, RA B, DQ×16 in Imm.
const (
	vx Opcode = 230 + iota
	va
	vc
	vsxx
	xx3
	xx2
	vdq
)

// The mnemonics of the vector forms' extended opcodes, "" for none.
func vxName(xo int64) string {
	switch xo {
	case 0:
		return "vaddubm"
	case 64:
		return "vadduhm"
	case 128:
		return "vadduwm"
	case 192:
		return "vaddudm"
	case 1024:
		return "vsububm"
	case 1088:
		return "vsubuhm"
	case 1152:
		return "vsubuwm"
	case 1216:
		return "vsubudm"
	case 1028:
		return "vand"
	case 1156:
		return "vor"
	case 1220:
		return "vxor"
	case 1284:
		return "vnor"
	case 137:
		return "vmuluwm"
	case 457:
		return "vmulld"
	case 260:
		return "vslb"
	case 324:
		return "vslh"
	case 388:
		return "vslw"
	case 1476:
		return "vsld"
	case 516:
		return "vsrb"
	case 580:
		return "vsrh"
	case 644:
		return "vsrw"
	case 1732:
		return "vsrd"
	case 772:
		return "vsrab"
	case 836:
		return "vsrah"
	case 900:
		return "vsraw"
	case 964:
		return "vsrad"
	case 4:
		return "vrlb"
	case 68:
		return "vrlh"
	case 132:
		return "vrlw"
	case 196:
		return "vrld"
	case 524:
		return "vspltb"
	case 588:
		return "vsplth"
	case 780:
		return "vspltisb"
	case 844:
		return "vspltish"
	case 908:
		return "vspltisw"
	}
	return ""
}

func vaName(xo int64) string {
	switch xo {
	case 34:
		return "vmladduhm"
	}
	return ""
}

func vcName(xo int64) string {
	switch xo {
	case 6:
		return "vcmpequb"
	case 70:
		return "vcmpequh"
	case 134:
		return "vcmpequw"
	case 199:
		return "vcmpequd"
	case 774:
		return "vcmpgtsb"
	case 838:
		return "vcmpgtsh"
	case 902:
		return "vcmpgtsw"
	case 967:
		return "vcmpgtsd"
	case 518:
		return "vcmpgtub"
	case 582:
		return "vcmpgtuh"
	case 646:
		return "vcmpgtuw"
	case 711:
		return "vcmpgtud"
	case 7:
		return "vcmpneb"
	case 71:
		return "vcmpneh"
	case 135:
		return "vcmpnew"
	}
	return ""
}

func vsxxName(xo int64) string {
	switch xo {
	case 844:
		return "lxvd2x"
	case 972:
		return "stxvd2x"
	case 268:
		return "lxvx"
	case 396:
		return "stxvx"
	case 179:
		return "mtvsrd"
	case 51:
		return "mfvsrd"
	case 307:
		return "mfvsrld"
	}
	return ""
}

func xx3Name(xo int64) string {
	switch xo {
	case 10:
		return "xxpermdi"
	}
	return ""
}

func xx2Name(xo int64) string {
	switch xo {
	case 164:
		return "xxspltw"
	}
	return ""
}

// vsxxToGPR marks the VSX X forms whose first register field is a
// destination GPR.
func vsxxToGPR(xo int64) bool {
	switch xo {
	case 51, 307:
		return true
	}
	return false
}

// vxImmediate marks the VX forms whose VRA field holds an immediate.
func vxImmediate(xo int64) bool {
	switch xo {
	case 524, 588, 780, 844, 908:
		return true
	}
	return false
}

// encodeVector encodes a vector form; ok is false for other instructions.
func encodeVector(ins Instruction) (word uint32, ok bool, err error) {
	bad := func() (uint32, bool, error) { return 0, true, invalidInstruction(ins) }
	five := func(r backend.Register) bool { return r < 32 }
	six := func(r backend.Register) bool { return r < 64 }
	a, b, c, d := uint32(ins.A), uint32(ins.B), uint32(ins.C), uint32(ins.D)
	xo := ins.Imm
	switch ins.Op {
	case vx:
		if vxName(xo) == "" || !five(ins.A) || !five(ins.C) || !vxImmediate(xo) && !five(ins.B) {
			return bad()
		}
		field := b
		if vxImmediate(xo) {
			// UIM (vsplt*) or the 5-bit SIM (vspltis*).
			if ins.Shift > 31 {
				return bad()
			}
			field = uint32(ins.Shift)
		}
		return 4<<26 | a<<21 | field<<16 | c<<11 | uint32(xo), true, nil
	case va:
		if vaName(xo) == "" || !five(ins.A) || !five(ins.B) || !five(ins.C) || !five(ins.D) {
			return bad()
		}
		return 4<<26 | a<<21 | b<<16 | c<<11 | d<<6 | uint32(xo), true, nil
	case vc:
		if vcName(xo) == "" || !five(ins.A) || !five(ins.B) || !five(ins.C) {
			return bad()
		}
		return 4<<26 | a<<21 | b<<16 | c<<11 | uint32(xo), true, nil
	case vsxx:
		if vsxxName(xo) == "" {
			return bad()
		}
		if vsxxToGPR(xo) {
			// mfvsrd and mfvsrld: RA A, XS B.
			if !five(ins.A) || !six(ins.B) {
				return bad()
			}
			return 31<<26 | (b&31)<<21 | a<<16 | uint32(xo)<<1 | b>>5, true, nil
		}
		if !six(ins.A) || !five(ins.B) || !five(ins.C) {
			return bad()
		}
		return 31<<26 | (a&31)<<21 | b<<16 | c<<11 | uint32(xo)<<1 | a>>5, true, nil
	case xx3:
		if xx3Name(xo) == "" || !six(ins.A) || !six(ins.B) || !six(ins.C) || ins.Shift > 3 {
			return bad()
		}
		return 60<<26 | (a&31)<<21 | (b&31)<<16 | (c&31)<<11 | uint32(ins.Shift)<<8 | 10<<3 | (b>>5)<<2 | (c>>5)<<1 | a>>5, true, nil
	case xx2:
		if xx2Name(xo) == "" || !six(ins.A) || !six(ins.C) || ins.Shift > 3 {
			return bad()
		}
		return 60<<26 | (a&31)<<21 | uint32(ins.Shift)<<16 | (c&31)<<11 | uint32(xo)<<2 | (c>>5)<<1 | a>>5, true, nil
	case vdq:
		if ins.Shift != 1 && ins.Shift != 5 || !six(ins.A) || !five(ins.B) || ins.Imm%16 != 0 || ins.Imm < -32768 || ins.Imm > 32752 {
			return bad()
		}
		return 61<<26 | (a&31)<<21 | b<<16 | (uint32(ins.Imm) & 0xfff0) | (a>>5)<<3 | uint32(ins.Shift), true, nil
	}
	return 0, false, nil
}

// vectorText formats a vector form; ok is false for other instructions.
func vectorText(ins Instruction) (string, bool) {
	v := func(r backend.Register) string { return registerName(vr, uint32(r)) }
	vs := func(r backend.Register) string { return registerName(vsr, uint32(r)) }
	g := func(r backend.Register) string { return registerName(gpr, uint32(r)) }
	switch ins.Op {
	case vx:
		name := vxName(ins.Imm)
		switch {
		case ins.Imm == 780 || ins.Imm == 844 || ins.Imm == 908:
			return fmt.Sprintf("%s %s, %d", name, v(ins.A), int8(ins.Shift<<3)>>3), true
		case vxImmediate(ins.Imm):
			return fmt.Sprintf("%s %s, %s, %d", name, v(ins.A), v(ins.C), ins.Shift), true
		}
		return fmt.Sprintf("%s %s, %s, %s", name, v(ins.A), v(ins.B), v(ins.C)), true
	case va:
		return fmt.Sprintf("%s %s, %s, %s, %s", vaName(ins.Imm), v(ins.A), v(ins.B), v(ins.C), v(ins.D)), true
	case vc:
		return fmt.Sprintf("%s %s, %s, %s", vcName(ins.Imm), v(ins.A), v(ins.B), v(ins.C)), true
	case vsxx:
		name := vsxxName(ins.Imm)
		switch ins.Imm {
		case 51, 307:
			return fmt.Sprintf("%s %s, %s", name, g(ins.A), vs(ins.B)), true
		case 179:
			return fmt.Sprintf("%s %s, %s", name, vs(ins.A), g(ins.B)), true
		}
		base := g(ins.B)
		if ins.B == 0 {
			base = "0"
		}
		return fmt.Sprintf("%s %s, %s, %s", name, vs(ins.A), base, g(ins.C)), true
	case xx3:
		return fmt.Sprintf("xxpermdi %s, %s, %s, %d", vs(ins.A), vs(ins.B), vs(ins.C), ins.Shift), true
	case xx2:
		return fmt.Sprintf("%s %s, %s, %d", xx2Name(ins.Imm), vs(ins.A), vs(ins.C), ins.Shift), true
	case vdq:
		name := "lxv"
		if ins.Shift == 5 {
			name = "stxv"
		}
		return fmt.Sprintf("%s %s, %d(%s)", name, vs(ins.A), ins.Imm, g(ins.B)), true
	}
	return "", false
}

// vectorWritesGeneral reports whether a vector form writes GPR A.
func vectorWritesGeneral(ins Instruction) bool {
	return ins.Op == vsxx && vsxxToGPR(ins.Imm)
}

// isVectorForm reports whether ins is one of the vector forms.
func isVectorForm(ins Instruction) bool { return ins.Op >= vx && ins.Op <= vdq }

// The expansion temporaries.
const (
	vTemp0 backend.Register = 0 // v0 (VSR32)
	vTemp1 backend.Register = 1 // v1 (VSR33)
)

// vmxNumber returns the VMX number of vector operand r: v2-v31, which are
// VectorRegister(34..63). The temporaries v0 and v1 are not operands.
func vmxNumber(r backend.Register) (backend.Register, bool) {
	if !backend.IsVectorRegister(r) || backend.VectorNumber(r) < 34 {
		return 0, false
	}
	return backend.Register(backend.VectorNumber(r) - 32), true
}

// gprOperand reports whether r is a GPR a vector form may name: not r0,
// which reads as zero as a base, and not the temporaries r11 and r12.
func gprOperand(r backend.Register) bool {
	return r < 32 && r != 0 && r != 11 && r != 12
}

// vectorLaneXO picks the extended opcode of a per-lane-width VMX form: xo
// holds the 8-, 16-, 32- and 64-bit variants, 0 where there is none.
func vectorLaneXO(bits uint8, xo [4]int64) (int64, bool) {
	i := 0
	switch bits {
	case 8:
	case 16:
		i = 1
	case 32:
		i = 2
	case 64:
		i = 3
	default:
		return 0, false
	}
	return xo[i], xo[i] >= 0
}

// vector expands a vector machine instruction.
func (p *expansion) vector(ins machine.Instruction) error {
	cpu := p.emitter.cpu
	vxOp := func(xo int64, t, a, b backend.Register) { p.emit(Instruction{Op: vx, Imm: xo, A: t, B: a, C: b}) }
	move := func(t, a backend.Register) {
		if t != a {
			vxOp(1156, t, a, a) // vor
		}
	}
	vsr := func(n backend.Register) backend.Register { return n + 32 }
	switch ins.Op {
	case machine.OpVectorMove:
		t, ok1 := vmxNumber(ins.A)
		a, ok2 := vmxNumber(ins.B)
		if !ok1 || !ok2 {
			return machine.ErrUnsupportedOperation
		}
		move(t, a)
		return nil
	case machine.OpVectorSpill, machine.OpVectorReload:
		t, ok := vmxNumber(ins.A)
		if !ok || ins.Slot < 0 {
			return machine.ErrUnsupportedOperation
		}
		base, offset := backend.Register(29), ins.Slot*8
		if p.emitter.stack == abi.StackPlatform {
			base, offset = 1, p.emitter.SpillOffset()+offset
		}
		// The slot round-trips through the same instruction pair, so
		// lxvd2x and stxvd2x need no doubleword swap here.
		if cpu >= abi.PPC64Power9 && offset%16 == 0 && offset <= 32752 {
			xo := uint8(1)
			if ins.Op == machine.OpVectorSpill {
				xo = 5
			}
			p.emit(Instruction{Op: vdq, A: vsr(t), B: base, Imm: int64(offset), Shift: xo})
			return nil
		}
		p.constant(11, uint64(offset), false)
		xo := int64(844)
		if ins.Op == machine.OpVectorSpill {
			xo = 972
		}
		p.emit(Instruction{Op: vsxx, Imm: xo, A: vsr(t), B: base, C: 11})
		return nil
	case machine.OpVector:
	default:
		return machine.ErrUnsupportedOperation
	}
	// Every form names its lane width, as on the other targets.
	w := ins.Bits
	if w != 8 && w != 16 && w != 32 && w != 64 {
		return machine.ErrUnsupportedOperation
	}
	switch ins.Arithmetic {
	case op.OpVLoad, op.OpVStore:
		data, address := ins.A, ins.B
		if ins.Arithmetic == op.OpVStore {
			data, address = ins.B, ins.A
		}
		t, ok := vmxNumber(data)
		if !ok || !gprOperand(address) || ins.Indexed && !gprOperand(ins.C) {
			return machine.ErrUnsupportedOperation
		}
		ra, rb := backend.Register(0), address
		switch {
		case ins.Indexed && ins.Disp == 0:
			ra, rb = address, ins.C
		case ins.Indexed:
			return machine.ErrUnsupportedOperation
		case ins.Disp != 0:
			if ins.Disp > 1<<31-1 {
				return machine.ErrUnsupportedOperation
			}
			p.constant(11, ins.Disp, false)
			ra, rb = address, 11
		}
		if cpu >= abi.PPC64Power9 {
			xo := int64(268)
			if ins.Arithmetic == op.OpVStore {
				xo = 396
			}
			p.emit(Instruction{Op: vsxx, Imm: xo, A: vsr(t), B: ra, C: rb})
			return nil
		}
		// POWER8 little-endian lxvd2x and stxvd2x swap the doublewords.
		if ins.Arithmetic == op.OpVLoad {
			p.emit(Instruction{Op: vsxx, Imm: 844, A: vsr(t), B: ra, C: rb})
			p.emit(Instruction{Op: xx3, Imm: 10, A: vsr(t), B: vsr(t), C: vsr(t), Shift: 2})
			return nil
		}
		p.emit(Instruction{Op: xx3, Imm: 10, A: vsr(vTemp0), B: vsr(t), C: vsr(t), Shift: 2})
		p.emit(Instruction{Op: vsxx, Imm: 972, A: vsr(vTemp0), B: ra, C: rb})
		return nil
	case op.OpVZero:
		t, ok := vmxNumber(ins.A)
		if !ok {
			return machine.ErrUnsupportedOperation
		}
		vxOp(1220, t, t, t)
		return nil
	case op.OpVSplat:
		t, ok := vmxNumber(ins.A)
		if !ok || !gprOperand(ins.B) {
			return machine.ErrUnsupportedOperation
		}
		// mtvsrd puts the scalar in doubleword 0, its low bits in big-endian
		// byte 7: halfword 3, word 1.
		p.emit(Instruction{Op: vsxx, Imm: 179, A: vsr(t), B: ins.B})
		switch w {
		case 8:
			p.emit(Instruction{Op: vx, Imm: 524, A: t, C: t, Shift: 7})
		case 16:
			p.emit(Instruction{Op: vx, Imm: 588, A: t, C: t, Shift: 3})
		case 32:
			p.emit(Instruction{Op: xx2, Imm: 164, A: vsr(t), C: vsr(t), Shift: 1})
		case 64:
			p.emit(Instruction{Op: xx3, Imm: 10, A: vsr(t), B: vsr(t), C: vsr(t), Shift: 0})
		}
		return nil
	case op.OpVExtract:
		b, ok := vmxNumber(ins.B)
		lanes := uint64(128 / uint16(w))
		if !ok || !gprOperand(ins.A) || ins.Imm >= lanes {
			return machine.ErrUnsupportedOperation
		}
		bit := ins.Imm * uint64(w)
		dw, pos := bit/64, bit%64
		p.doubleword(ins.A, b, dw)
		if w < 64 {
			// rldicl A, A, 64-pos, 64-w: the lane, zero-extended.
			p.emit(Instruction{Op: Rldicl, A: ins.A, B: ins.A, Shift: uint8((64 - pos) % 64), Mask: 64 - w})
		}
		return nil
	case op.OpVInsert, op.OpVInsertZero:
		t, ok1 := vmxNumber(ins.A)
		b, ok2 := vmxNumber(ins.B)
		lanes := uint64(128 / uint16(w))
		if !ok1 || !ok2 || !gprOperand(ins.C) || ins.Imm >= lanes {
			return machine.ErrUnsupportedOperation
		}
		bit := ins.Imm * uint64(w)
		dw, pos := bit/64, bit%64
		value := ins.C
		if w < 64 {
			// r11 = the doubleword with the lane's bits replaced:
			// rldimi r11, C, pos, 64-pos-w.
			p.doubleword(11, b, dw)
			p.emit(Instruction{Op: rldimi, A: 11, B: ins.C, Shift: uint8(pos), Mask: uint8(64 - pos - uint64(w))})
			value = 11
		}
		p.emit(Instruction{Op: vsxx, Imm: 179, A: vsr(vTemp0), B: value})
		// The new doubleword is v0's doubleword 0. Lane doubleword 0 is
		// the ISA's doubleword 1, the low half of memory.
		if dw == 0 {
			p.emit(Instruction{Op: xx3, Imm: 10, A: vsr(t), B: vsr(b), C: vsr(vTemp0), Shift: 0})
		} else {
			p.emit(Instruction{Op: xx3, Imm: 10, A: vsr(t), B: vsr(vTemp0), C: vsr(b), Shift: 1})
		}
		return nil
	case op.OpAdd, op.OpSub, op.OpAnd, op.OpOr, op.OpXor, op.OpMul:
		t, ok1 := vmxNumber(ins.A)
		a, ok2 := vmxNumber(ins.B)
		b, ok3 := vmxNumber(ins.C)
		if !ok1 || !ok2 || !ok3 {
			return machine.ErrUnsupportedOperation
		}
		switch ins.Arithmetic {
		case op.OpAnd:
			vxOp(1028, t, a, b)
		case op.OpOr:
			vxOp(1156, t, a, b)
		case op.OpXor:
			vxOp(1220, t, a, b)
		case op.OpAdd, op.OpSub:
			xo := [4]int64{0, 64, 128, 192}
			if ins.Arithmetic == op.OpSub {
				xo = [4]int64{1024, 1088, 1152, 1216}
			}
			x, _ := vectorLaneXO(w, xo)
			vxOp(x, t, a, b)
		case op.OpMul:
			switch {
			case w == 16:
				// vmladduhm t, a, b, zero.
				vxOp(1220, vTemp0, vTemp0, vTemp0)
				p.emit(Instruction{Op: va, Imm: 34, A: t, B: a, C: b, D: vTemp0})
			case w == 32:
				vxOp(137, t, a, b)
			case w == 64 && cpu >= abi.PPC64Power10:
				vxOp(457, t, a, b)
			default:
				return machine.ErrUnsupportedOperation
			}
		}
		return nil
	case op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight:
		t, ok1 := vmxNumber(ins.A)
		a, ok2 := vmxNumber(ins.B)
		if !ok1 || !ok2 {
			return machine.ErrUnsupportedOperation
		}
		count := ins.Imm
		switch ins.Arithmetic {
		case op.OpRotateLeft:
			count %= uint64(w)
		case op.OpRotateRight:
			count = (uint64(w) - count%uint64(w)) % uint64(w)
		case op.OpShiftRightArithmetic:
			count = min(count, uint64(w)-1)
		default:
			if count >= uint64(w) {
				vxOp(1220, t, t, t)
				return nil
			}
		}
		if count == 0 {
			move(t, a)
			return nil
		}
		// The per-lane count vector in v0: VMX shifts read each element's
		// low log2(w) bits.
		if w == 64 {
			p.constant(11, count, false)
			p.emit(Instruction{Op: vsxx, Imm: 179, A: vsr(vTemp0), B: 11})
			p.emit(Instruction{Op: xx3, Imm: 10, A: vsr(vTemp0), B: vsr(vTemp0), C: vsr(vTemp0), Shift: 0})
		} else {
			sim := int64(count)
			if sim > 15 {
				sim -= 32 // the low 5 bits are the count
			}
			xo, _ := vectorLaneXO(w, [4]int64{780, 844, 908, -1})
			p.emit(Instruction{Op: vx, Imm: xo, A: vTemp0, Shift: uint8(sim) & 31})
		}
		var table [4]int64
		switch ins.Arithmetic {
		case op.OpShiftLeft:
			table = [4]int64{260, 324, 388, 1476}
		case op.OpShiftRight:
			table = [4]int64{516, 580, 644, 1732}
		case op.OpShiftRightArithmetic:
			table = [4]int64{772, 836, 900, 964}
		default:
			table = [4]int64{4, 68, 132, 196}
		}
		x, _ := vectorLaneXO(w, table)
		vxOp(x, t, a, vTemp0)
		return nil
	case op.OpVCompare:
		t, ok1 := vmxNumber(ins.A)
		a, ok2 := vmxNumber(ins.B)
		b, ok3 := vmxNumber(ins.C)
		if !ok1 || !ok2 || !ok3 {
			return machine.ErrUnsupportedOperation
		}
		eq, _ := vectorLaneXO(w, [4]int64{6, 70, 134, 199})
		gts, _ := vectorLaneXO(w, [4]int64{774, 838, 902, 967})
		gtu, _ := vectorLaneXO(w, [4]int64{518, 582, 646, 711})
		cmp := func(xo int64, x, y backend.Register) { p.emit(Instruction{Op: vc, Imm: xo, A: t, B: x, C: y}) }
		not := func() { vxOp(1284, t, t, t) } // vnor t, t, t
		switch op.BranchCondition(ins.Imm) {
		case op.BranchEqual:
			cmp(eq, a, b)
		case op.BranchNotEqual:
			if ne, ok := vectorLaneXO(w, [4]int64{7, 71, 135, -1}); ok && cpu >= abi.PPC64Power9 {
				cmp(ne, a, b)
				break
			}
			cmp(eq, a, b)
			not()
		case op.BranchGreater:
			cmp(gts, a, b)
		case op.BranchLess:
			cmp(gts, b, a)
		case op.BranchLessEqual:
			cmp(gts, a, b)
			not()
		case op.BranchGreaterEqual:
			cmp(gts, b, a)
			not()
		case op.BranchAbove:
			cmp(gtu, a, b)
		case op.BranchBelow:
			cmp(gtu, b, a)
		case op.BranchBelowEqual:
			cmp(gtu, a, b)
			not()
		case op.BranchAboveEqual:
			cmp(gtu, b, a)
			not()
		default:
			return machine.ErrUnsupportedOperation
		}
		return nil
	}
	return machine.ErrUnsupportedOperation
}

// doubleword moves lane doubleword dw (0: memory bytes 0-7) of v to GPR
// dst: the ISA's doubleword 1 for dw 0, doubleword 0 for dw 1.
func (p *expansion) doubleword(dst, v backend.Register, dw uint64) {
	vsr := v + 32
	if dw == 1 {
		p.emit(Instruction{Op: vsxx, Imm: 51, A: dst, B: vsr})
		return
	}
	if p.emitter.cpu >= abi.PPC64Power9 {
		p.emit(Instruction{Op: vsxx, Imm: 307, A: dst, B: vsr}) // mfvsrld
		return
	}
	p.emit(Instruction{Op: xx3, Imm: 10, A: vTemp1 + 32, B: vsr, C: vsr, Shift: 2})
	p.emit(Instruction{Op: vsxx, Imm: 51, A: dst, B: vTemp1 + 32})
}
