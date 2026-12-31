//go:build nyanjit_crypto

package arm64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

func cryptoInstruction(i machine.Instruction) bool { return i.Op == machine.OpIntrinsic }

type cryptoCPU struct{ profile abi.ResolvedCPU }

func (c *cryptoCPU) set(p abi.ResolvedCPU) { c.profile = p }
func (c cryptoCPU) plan(i machine.Instruction, text bool) (word uint32, line string) {
	id := intrinsic.ID(i.Imm)
	if !id.Native(c.profile) || i.ByteOrder != op.ByteOrderNative {
		return
	}
	if id == intrinsic.CRC32C {
		if !validGeneralRegisters(i.A, i.B, i.C) {
			return
		}
		var suffix string
		src := "w"
		switch i.Bits {
		case 8:
			word, suffix = 0x1ac05000, "b"
		case 16:
			word, suffix = 0x1ac05400, "h"
		case 32:
			word, suffix = 0x1ac05800, "w"
		case 64:
			word, suffix, src = 0x9ac05c00, "x", "x"
		default:
			return
		}
		word |= uint32(i.A) | uint32(i.B)<<5 | uint32(i.C)<<16
		if text {
			line = fmt.Sprintf("crc32c%s w%d, w%d, %s%d", suffix, i.A, i.B, src, i.C)
		}
		return
	}
	if id >= intrinsic.AESE && id <= intrinsic.AESIMC {
		return aesPlan(i, id, text)
	}
	if i.Bits != 32 || !validVectorRegister(i.A) || !validVectorRegister(i.B) || i.A != i.B && id != intrinsic.SHA1H {
		return
	}

	a, b, n, m := backend.VectorNumber(i.A), backend.VectorNumber(i.B), backend.VectorNumber(i.C), backend.VectorNumber(i.D)
	var name string
	switch id {
	case intrinsic.SHA1C:
		word, name = 0x5e000000, "sha1c"
	case intrinsic.SHA1P:
		word, name = 0x5e001000, "sha1p"
	case intrinsic.SHA1M:
		word, name = 0x5e002000, "sha1m"
	case intrinsic.SHA1SU0:
		word, name = 0x5e003000, "sha1su0"
	case intrinsic.SHA256H:
		word, name = 0x5e004000, "sha256h"
	case intrinsic.SHA256H2:
		word, name = 0x5e005000, "sha256h2"
	case intrinsic.SHA256SU1:
		word, name = 0x5e006000, "sha256su1"
	case intrinsic.SHA1H:
		if text {
			line = fmt.Sprintf("sha1h s%d, s%d", a, b)
		}
		return 0x5e280800 | uint32(b)<<5 | uint32(a), line
	case intrinsic.SHA1SU1, intrinsic.SHA256SU0:
		if !validVectorRegister(i.C) {
			return
		}
		word, name = 0x5e281800, "sha1su1"
		if id == intrinsic.SHA256SU0 {
			word, name = 0x5e282800, "sha256su0"
		}
		if text {
			line = fmt.Sprintf("%s v%d.4s, v%d.4s", name, a, n)
		}
		return word | uint32(n)<<5 | uint32(a), line
	default:
		return
	}
	if !validVectorRegister(i.C) || !validVectorRegister(i.D) {
		return 0, ""
	}
	if text {
		switch id {
		case intrinsic.SHA1C, intrinsic.SHA1P, intrinsic.SHA1M:
			line = fmt.Sprintf("%s q%d, s%d, v%d.4s", name, a, n, m)
		case intrinsic.SHA256H, intrinsic.SHA256H2:
			line = fmt.Sprintf("%s q%d, q%d, v%d.4s", name, a, n, m)
		default:
			line = fmt.Sprintf("%s v%d.4s, v%d.4s, v%d.4s", name, a, n, m)
		}
	}
	return word | uint32(m)<<16 | uint32(n)<<5 | uint32(a), line
}

// aesPlan encodes an AES round step on bytes. AESE and AESD read and
// write A (A = B, the state) and take the key in C; AESMC and AESIMC
// read B.
func aesPlan(i machine.Instruction, id intrinsic.ID, text bool) (word uint32, line string) {
	if i.Bits != 8 || !validVectorRegister(i.A) || !validVectorRegister(i.B) {
		return
	}
	var name string
	n := i.B
	switch id {
	case intrinsic.AESE:
		word, name = 0x4e284800, "aese"
	case intrinsic.AESD:
		word, name = 0x4e285800, "aesd"
	case intrinsic.AESMC:
		word, name = 0x4e286800, "aesmc"
	case intrinsic.AESIMC:
		word, name = 0x4e287800, "aesimc"
	default:
		return
	}
	if id == intrinsic.AESE || id == intrinsic.AESD {
		if i.A != i.B || !validVectorRegister(i.C) {
			return 0, ""
		}
		n = i.C
	}
	a, b := backend.VectorNumber(i.A), backend.VectorNumber(n)
	if text {
		line = fmt.Sprintf("%s v%d.16b, v%d.16b", name, a, b)
	}
	return word | uint32(b)<<5 | uint32(a), line
}

func cryptoSize(i machine.Instruction, p abi.ResolvedCPU) int {
	var c cryptoCPU
	c.set(p)
	if w, _ := c.plan(i, false); w != 0 {
		return 4
	}
	return 0
}
func (e *ByteAssembler) emitCrypto(i machine.Instruction) error {
	w, _ := e.crypto.plan(i, false)
	if !e.require(w != 0) {
		return machine.ErrUnsupportedOperation
	}
	e.words = append(e.words, w)
	return nil
}
func (e *TextAssembler) emitCrypto(i machine.Instruction) error {
	_, s := e.crypto.plan(i, true)
	e.line("%s", s)
	return nil
}
