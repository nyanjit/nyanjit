//go:build nyanjit_crypto

package compile

import (
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
)

const machineIntrinsic = machine.OpIntrinsic

// CRC32 is destructive on x86. SHA instructions generally overwrite
// their first operand, as AESE and AESD overwrite their state. Preserve
// later inputs if allocation reused one.
func (e *baselineEngine) lowerCrypto(r *bRec, dst int8, src [3]int8) {
	if r.op == intrinsicOpcode {
		a, b := src[0], src[1]
		if e.archID == archAMD64 && dst != a {
			if dst == b {
				e.put(bPhys{k: pkMove, w: 64, a: e.m.transit, b: b})
				b = e.m.transit
			}
			e.put(bPhys{k: pkMove, w: 32, a: dst, b: a})
			a = dst
		}
		e.put(bPhys{k: pkVector, sub: uint8(intrinsicOpcode), w: e.recs[r.b].resultBits(), a: dst, b: a, c: b, d: noReg, imm: r.imm})
		return
	}
	n := int(r.op-bOpIntrinsic1) + 1
	a := dst
	id := intrinsic.ID(r.imm)
	// AESMC and AESIMC, like SHA1H, read only their source.
	if dst != src[0] && id != intrinsic.SHA1H && id != intrinsic.AESMC && id != intrinsic.AESIMC {
		if dst == src[1] || n == 3 && dst == src[2] {
			a = e.m.scratchFP
			// SHA256RNDS2 also uses XMM0, the normal vector scratch.
			if id == intrinsic.SHA256Rounds2 {
				a = fpBase + 14
			}
			e.alloc.used |= regBit(a)
		}
		e.put(bPhys{k: pkMove, w: 128, a: a, b: src[0]})
		src[0] = a
	}
	// SHA works on 32-bit lanes, AES on bytes.
	w := uint8(32)
	if id >= intrinsic.AESE && id <= intrinsic.AESIMC {
		w = 8
	}
	p := bPhys{k: pkVector, sub: uint8(intrinsicOpcode), w: w, a: a, b: src[0], c: noReg, d: noReg, imm: r.imm}
	if n > 1 {
		p.c = src[1]
	}
	if n == 3 {
		p.d = src[2]
	}
	if id == intrinsic.SHA256Rounds2 {
		e.alloc.used |= regBit(amd64X0)
	}
	e.put(p)
	if a != dst {
		e.put(bPhys{k: pkMove, w: 128, a: dst, b: a})
	}
}
