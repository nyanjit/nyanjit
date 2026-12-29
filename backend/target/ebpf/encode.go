package ebpf

import "encoding/binary"

// Instruction classes, operation codes and fields of RFC 9669.
const (
	classLD    = 0x00
	classLDX   = 0x01
	classST    = 0x02
	classSTX   = 0x03
	classALU   = 0x04
	classJMP   = 0x05
	classJMP32 = 0x06
	classALU64 = 0x07

	sourceK = 0x00 // the immediate
	sourceX = 0x08 // the source register

	aluAdd  = 0x00
	aluSub  = 0x10
	aluMul  = 0x20
	aluDiv  = 0x30
	aluOr   = 0x40
	aluAnd  = 0x50
	aluLsh  = 0x60
	aluRsh  = 0x70
	aluNeg  = 0x80
	aluMod  = 0x90
	aluXor  = 0xa0
	aluMov  = 0xb0
	aluArsh = 0xc0
	aluEnd  = 0xd0

	jmpJA   = 0x00
	jmpJEQ  = 0x10
	jmpJGT  = 0x20
	jmpJGE  = 0x30
	jmpJSET = 0x40
	jmpJNE  = 0x50
	jmpJSGT = 0x60
	jmpJSGE = 0x70
	jmpCall = 0x80
	jmpExit = 0x90
	jmpJLT  = 0xa0
	jmpJLE  = 0xb0
	jmpJSLT = 0xc0
	jmpJSLE = 0xd0

	sizeW  = 0x00
	sizeH  = 0x08
	sizeB  = 0x10
	sizeDW = 0x18

	modeIMM    = 0x00
	modeMEM    = 0x60
	modeMEMSX  = 0x80
	modeATOMIC = 0xc0

	// An atomic STX's imm: an ALU operation, with atomicFetch to return the
	// old value in src, or an exchange.
	atomicFetch   = 0x01
	atomicXchg    = 0xe0 | atomicFetch
	atomicCmpxchg = 0xf0 | atomicFetch

	// offSigned in a DIV or MOD's off field divides signed (cpu v4).
	offSigned = 1

	// endBE is END's source bit: to big-endian.
	endBE = 0x08

	// pseudoCall in a call's source field calls a function of the program.
	pseudoCall = 1
)

// insn is one 8-byte instruction slot.
type insn struct {
	op       uint8
	dst, src uint8
	off      int16
	imm      int32
}

func (i insn) append(code []byte) []byte {
	code = append(code, i.op, i.dst&0xf|i.src<<4)
	code = binary.LittleEndian.AppendUint16(code, uint16(i.off))
	return binary.LittleEndian.AppendUint32(code, uint32(i.imm))
}

func decodeInsn(code []byte) insn {
	return insn{
		op:  code[0],
		dst: code[1] & 0xf,
		src: code[1] >> 4,
		off: int16(binary.LittleEndian.Uint16(code[2:])),
		imm: int32(binary.LittleEndian.Uint32(code[4:])),
	}
}

// fitsInt32 reports whether v is the sign extension of its low 32 bits, the
// immediates ALU64 and JMP take.
func fitsInt32(v uint64) bool { return uint64(int64(int32(v))) == v }

// fitsInt16 reports whether v fits a signed 16-bit offset.
func fitsInt16(v int64) bool { return v >= -1<<15 && v < 1<<15 }
