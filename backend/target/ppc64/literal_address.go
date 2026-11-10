package ppc64

import (
	"fmt"
	"math"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

// OpLiteralAddress forms the address of literal-pool data at Disp from the
// PC that BCL leaves in LR, on every POWER level:
//
//	mflr   r12              ; keep LR, which BCL overwrites
//	bcl    20, 31, $+4
//	mflr   a                ; a = the PC after the BCL
//	mtlr   r12
//	addis  a, a, ha(Disp - pc - 8)
//	addi   a, a, lo(Disp - pc - 8)
//
// POWER10's PADDI with R=1 would be shorter, but a prefixed instruction must
// not cross a 64-byte boundary of its final address, and code placement
// (hardened entries in 16-byte slots, LinkAt bases) only guarantees 16-byte
// alignment. r12 is the expansion temporary; LR is restored, and CR, XER and
// CTR are untouched.

// validLiteralAddressDestination rejects r0, which reads as zero as ADDI's
// base, the fixed r1, r2 and r13, and r12, which holds LR until MTLR.
func validLiteralAddressDestination(r backend.Register) bool {
	return r > 2 && r < 32 && r != 12 && r != 13
}

// literalAddress expands an OpLiteralAddress at pc.
func (p *expansion) literalAddress(ins machine.Instruction, pc int) error {
	if !validLiteralAddressDestination(ins.A) {
		return machine.ErrUnsupportedOperation
	}
	if pc < 0 || pc > math.MaxInt-8 || ins.Disp > math.MaxInt64 {
		return backend.ErrBackendLimit
	}
	delta := int64(ins.Disp) - int64(pc+8)
	if delta < -(1<<31) || delta > (1<<31)-32769 {
		return fmt.Errorf("ppc64 literal address offset exceeds ADDIS reach: %w", backend.ErrBackendLimit)
	}
	hi := (delta + 32768) >> 16
	lo := delta - hi*65536
	p.emit(Instruction{Op: Mflr, A: 12})
	p.emit(Instruction{Op: Bc, BO: 20, BI: 31, Imm: 4, Link: true})
	p.emit(Instruction{Op: Mflr, A: ins.A})
	p.emit(Instruction{Op: Mtlr, A: 12})
	p.emit(Instruction{Op: Addis, A: ins.A, B: ins.A, Imm: hi})
	p.emit(Instruction{Op: Addi, A: ins.A, B: ins.A, Imm: lo})
	return nil
}
