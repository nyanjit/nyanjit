//go:build nyanjit_crypto

package amd64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

func cryptoInstruction(i machine.Instruction) bool { return i.Op == machine.OpIntrinsic }

// Destructive operands are tied by the caller. SHA256RNDS2 also reads
// XMM0, which is reserved by the shared engine.
func cryptoPlan(i machine.Instruction, p abi.ResolvedCPU, text bool) (code []byte, lines []vectorLine) {
	id := intrinsic.ID(i.Imm)
	if !id.Native(p) || i.ByteOrder != op.ByteOrderNative || i.A != i.B {
		return
	}
	var buf [16]byte
	code = buf[:0]
	if id == intrinsic.CRC32C {
		if !validGeneralRegisters(i.A, i.C) {
			return
		}
		a, c := byte(i.A), byte(i.C)
		dst := uint8(32)
		opcode := byte(0xf1)
		rex := byte(0x40) | a>>3<<2 | c>>3
		switch i.Bits {
		case 8:
			opcode = 0xf0
		case 16:
			code = append(code, 0x66)
		case 32:
		case 64:
			rex |= 8
			dst = 64
		default:
			return
		}
		code = append(code, 0xf2)
		if rex != 0x40 || i.Bits == 8 && c >= 4 {
			code = append(code, rex)
		}
		code = append(code, 0x0f, 0x38, opcode, 0xc0|(a&7)<<3|c&7)
		if text {
			lines = append(lines, vectorLine{len(code), fmt.Sprintf("crc32 %s, %s", atomicRegisterName(a, dst), atomicRegisterName(c, i.Bits))})
		}
		return
	}
	if i.Bits != 32 || !validVectorRegister(i.A) || !validVectorRegister(i.C) {
		return
	}
	a, c := backend.VectorNumber(i.A), backend.VectorNumber(i.C)
	esc := byte(0x38)
	var opcode byte
	var name string
	switch id {
	case intrinsic.SHA1Rounds4(0), intrinsic.SHA1Rounds4(1), intrinsic.SHA1Rounds4(2), intrinsic.SHA1Rounds4(3):
		esc, opcode, name = 0x3a, 0xcc, "sha1rnds4"
	case intrinsic.SHA1NextE:
		opcode, name = 0xc8, "sha1nexte"
	case intrinsic.SHA1Msg1:
		opcode, name = 0xc9, "sha1msg1"
	case intrinsic.SHA1Msg2:
		opcode, name = 0xca, "sha1msg2"
	case intrinsic.SHA256Rounds2:
		if !validVectorRegister(i.D) || a == 0 || c == 0 {
			return
		}
		opcode, name = 0xcb, "sha256rnds2"
		if d := backend.VectorNumber(i.D); d != 0 {
			code = vectorRR(code, 0x66, 0x6f, 0, d, false)
			if text {
				lines = append(lines, vectorLine{len(code), fmt.Sprintf("movdqa xmm0, xmm%d", d)})
			}
		}
	case intrinsic.SHA256Msg1:
		opcode, name = 0xcc, "sha256msg1"
	case intrinsic.SHA256Msg2:
		opcode, name = 0xcd, "sha256msg2"
	default:
		return
	}
	start := len(code)
	if a >= 8 || c >= 8 {
		code = append(code, 0x40|a>>3<<2|c>>3)
	}
	code = append(code, 0x0f, esc, opcode, 0xc0|(a&7)<<3|c&7)
	if esc == 0x3a {
		code = append(code, byte(id-intrinsic.SHA1Rounds4(0)))
	}
	if text {
		s := fmt.Sprintf("%s xmm%d, xmm%d", name, a, c)
		if esc == 0x3a {
			s += fmt.Sprintf(", %d", id-intrinsic.SHA1Rounds4(0))
		}
		if id == intrinsic.SHA256Rounds2 {
			s += ", xmm0"
		}
		lines = append(lines, vectorLine{len(code) - start, s})
	}
	return
}
func cryptoSize(i machine.Instruction, p abi.ResolvedCPU) int {
	code, _ := cryptoPlan(i, p, false)
	return len(code)
}
func (e *ByteAssembler) emitCrypto(i machine.Instruction) error {
	code, _ := cryptoPlan(i, e.profile, false)
	if !e.require(len(code) > 0) {
		return machine.ErrUnsupportedOperation
	}
	e.code = append(e.code, code...)
	return nil
}
func (e *TextAssembler) emitCrypto(i machine.Instruction) error {
	_, lines := cryptoPlan(i, e.profile, true)
	for _, l := range lines {
		e.line(l.size, "%s", l.text)
	}
	return nil
}
