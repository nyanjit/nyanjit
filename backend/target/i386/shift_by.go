package i386

import (
	"fmt"
	"strings"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

type shiftByInstruction struct {
	code   []byte
	text   string
	target string
}

// Fixed inputs: EAX:EDX = value, EBX:ECX = unsigned count. Outputs EAX:EDX.
// Private local branches implement >=width saturation and the 32-bit crossing.
// OpShiftByModulo masks ECX to the width instead of saturating; SHL, SHR,
// SAR, SHLD and SHRD take CL modulo 32 themselves.
func shiftByPlan(ins machine.Instruction, text bool) []shiftByInstruction {
	width, operation := ins.Bits, ins.Arithmetic
	modulo := ins.Op == machine.OpShiftByModulo
	var out []shiftByInstruction
	label := func(s string) { out = append(out, shiftByInstruction{text: s + ":"}) }
	emit := func(code []byte) { out = append(out, shiftByInstruction{code: code}) }
	describe := func(format string, args ...any) { out[len(out)-1].text = fmt.Sprintf(format, args...) }
	branch := func(cc byte, target string) {
		out = append(out, shiftByInstruction{code: []byte{0x0f, cc, 0, 0, 0, 0}, target: target})
		if text {
			describe("j%s .shift_%s", branchSuffix(cc), target)
		}
	}
	jump := func(target string) {
		out = append(out, shiftByInstruction{code: []byte{0xe9, 0, 0, 0, 0}, target: target})
		if text {
			describe("jmp .shift_%s", target)
		}
	}
	mov := func(d, s backend.Register) {
		if d != s {
			emit([]byte{0x89, modRM(3, byte(s), byte(d))})
			if text {
				describe("mov %s, %s", name(d), name(s))
			}
		}
	}
	zero := func(d backend.Register) {
		emit([]byte{0xb8 | byte(d), 0, 0, 0, 0})
		if text {
			describe("mov %s, 0", name(d))
		}
	}
	immshift := func(d backend.Register, operation op.Opcode, c byte) {
		emit([]byte{0xc1, modRM(3, shiftGroup(operation), byte(d)), c})
		if text {
			describe("%s %s, %d", shiftName(operation), name(d), c)
		}
	}
	shift := func(d backend.Register, operation op.Opcode, w uint8) {
		code := []byte{}
		if w == 16 {
			code = append(code, 0x66)
		}
		opcode := byte(0xd3)
		if w == 8 {
			opcode = 0xd2
		}
		code = append(code, opcode, modRM(3, shiftGroup(operation), byte(d)))
		n := name(d)
		if w == 8 {
			n = "AL"
		}
		if w == 16 {
			n = "AX"
		}
		emit(code)
		if text {
			describe("%s %s, CL", shiftName(operation), n)
		}
	}
	double := func(d, s backend.Register, left bool) {
		opcode := byte(0xad)
		mnemonic := "shrd"
		if left {
			opcode = 0xa5
			mnemonic = "shld"
		}
		emit([]byte{0x0f, opcode, modRM(3, byte(s), byte(d))})
		if text {
			describe("%s %s, %s, CL", mnemonic, name(d), name(s))
		}
	}
	compare := func(w uint8) {
		emit([]byte{0x83, 0xf9, w})
		if text {
			describe("cmp ECX, %d", w)
		}
	}
	rotate := operation == op.OpRotateLeft || operation == op.OpRotateRight
	// The mask zero-extends EAX. Every path that shifts first writes the
	// flags with TEST and CMP, so MOVZX keeps them all written; only a
	// rotation, whose count may be zero, needs AND to write them.
	mask := func() {
		switch {
		case width >= 32:
		case rotate:
			v := uint32(1<<width) - 1
			emit(append32([]byte{0x25}, v))
			if text {
				describe("and EAX, 0x%x", v)
			}
		default:
			z := zeroExtension{0, 0, width}
			emit(z.append(nil))
			if text {
				describe("%s", z.text())
			}
		}
	}
	if rotate && width <= 32 {
		shift(0, operation, width)
		mask()
	} else {
		if modulo {
			if width != 32 {
				emit([]byte{0x83, 0xe1, width - 1})
				if text {
					describe("and ECX, %d", width-1)
				}
			}
		} else if !rotate {
			emit([]byte{0x85, 0xdb})
			if text {
				describe("test EBX, EBX")
			}
			branch(0x85, "overflow")
			compare(width)
			branch(0x83, "overflow")
		}
		if width <= 32 {
			if operation == op.OpShiftRightArithmetic && width < 32 {
				immshift(0, op.OpShiftLeft, 32-width)
				immshift(0, op.OpShiftRightArithmetic, 32-width)
			}
			shift(0, operation, 32)
			mask()
			if !modulo {
				jump("end")
			}
		} else {
			if rotate {
				emit([]byte{0x83, 0xe1, 63})
				if text {
					describe("and ECX, 63")
				}
			}
			compare(32)
			branch(0x83, "large")
			if rotate {
				mov(3, 0)
				if operation == op.OpRotateLeft {
					double(0, 2, true)
					double(2, 3, true)
				} else {
					double(0, 2, false)
					double(2, 3, false)
				}
			} else if operation == op.OpShiftLeft {
				double(2, 0, true)
				shift(0, operation, 32)
			} else {
				double(0, 2, false)
				shift(2, operation, 32)
			}
			jump("end")
			label("large")
			if rotate {
				emit([]byte{0x92})
				if text {
					describe("xchg EAX, EDX")
				}
				mov(3, 0)
				if operation == op.OpRotateLeft {
					double(0, 2, true)
					double(2, 3, true)
				} else {
					double(0, 2, false)
					double(2, 3, false)
				}
			} else if operation == op.OpShiftLeft {
				mov(2, 0)
				shift(2, operation, 32)
				zero(0)
			} else {
				mov(0, 2)
				shift(0, operation, 32)
				if operation == op.OpShiftRightArithmetic {
					immshift(2, operation, 31)
				} else {
					zero(2)
				}
			}
			if !modulo {
				jump("end")
			}
		}
		if !rotate && !modulo {
			label("overflow")
			if operation == op.OpShiftRightArithmetic {
				if width <= 32 {
					if width < 32 {
						immshift(0, op.OpShiftLeft, 32-width)
					}
					immshift(0, operation, 31)
					mask()
				} else {
					immshift(2, operation, 31)
					mov(0, 2)
				}
			} else {
				zero(0)
				if width == 64 {
					zero(2)
				}
			}
		}
		label("end")
	}
	// Resolve private displacements without adding builder-visible labels.
	labels := map[string]int{}
	pc := 0
	for _, i := range out {
		if len(i.code) == 0 {
			labels[i.text[:len(i.text)-1]] = pc
		}
		pc += len(i.code)
	}
	pc = 0
	for n, i := range out {
		if i.target != "" {
			offset := labels[i.target] - (pc + len(i.code))
			start := len(i.code) - 4
			out[n].code = append(append([]byte{}, i.code[:start]...), byte(offset), byte(offset>>8), byte(offset>>16), byte(offset>>24))
		}
		pc += len(i.code)
	}
	return out
}
func (e *ByteAssembler) ShiftByInstruction(ins machine.Instruction) {
	if !e.require(validInstructionRegisters(ins) && validShiftBy(ins)) {
		return
	}

	for _, i := range shiftByPlan(ins, false) {
		e.code = append(e.code, i.code...)
	}
}
func (e *TextAssembler) ShiftByInstruction(ins machine.Instruction) {
	if !e.require(validInstructionRegisters(ins) && validShiftBy(ins)) {
		return
	}

	start := e.AssembledSize()
	for _, i := range shiftByPlan(ins, true) {
		if len(i.code) > 0 {
			if i.target != "" {
				e.record("%s_%x", i.text, start)
			} else {
				e.record("%s", i.text)
			}
		} else {
			e.record(".shift_%s_%x:", strings.TrimSuffix(i.text, ":"), start)
		}
		e.code = append(e.code, i.code...)
	}
}

// branchSuffix names the condition of a JNE or JAE opcode byte.
func branchSuffix(cc byte) string {
	switch cc {
	case 0x85:
		return "ne"
	case 0x83:
		return "ae"
	}
	return ""
}

// validShiftBy accepts OpShiftBy, and OpShiftByModulo of a shift.
func validShiftBy(ins machine.Instruction) bool {
	switch ins.Op {
	case machine.OpShiftBy:
		return true
	case machine.OpShiftByModulo:
		return ins.Arithmetic == op.OpShiftLeft || ins.Arithmetic == op.OpShiftRight || ins.Arithmetic == op.OpShiftRightArithmetic
	}
	return false
}
