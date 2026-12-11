package arm64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Masks (FORMS batch B): a compare yields lanes of all ones or zero, which
// OpSelect takes as a bit-select mask and OpVMaskBits packs into a scalar.

// maskPlan appends the words of compare, float compare or mask select ins
// (A, B, C and, for a select, D) to plan.
func maskPlan(plan *concretePlan, ins machine.Instruction, text bool) error {
	vn := func(r backend.Register) uint32 { return uint32(backend.VectorNumber(r)) }
	a, b, c, d := vn(ins.A), vn(ins.B), vn(ins.C), vn(ins.D)
	emit := func(word uint32, f string, args ...any) {
		plan.parts[plan.n].word = word
		if text {
			plan.parts[plan.n].text = fmt.Sprintf(f, args...)
		}
		plan.n++
	}
	v := func(n uint32) string { return registerName(vq, n, 0) }
	size, suffix, _ := vectorLanes(ins.Bits)
	// three emits a three-register compare: dst = x cmp y.
	three := func(base uint32, name string, dst, x, y uint32) {
		emit(base|size<<22|y<<16|x<<5|dst, "%s %s.%s, %s.%s, %s.%s", name, v(dst), suffix, v(x), suffix, v(y), suffix)
	}
	not := func() { emit(0x6e205800|a<<5|a, "mvn %s.16B, %s.16B", v(a), v(a)) }
	or31 := func() { emit(0x4ea01c00|31<<16|a<<5|a, "orr %s.16B, %s.16B, V31.16B", v(a), v(a)) }
	switch ins.Arithmetic {
	case op.OpVCompare:
		const cmeq, cmgt, cmge, cmhi, cmhs = 0x6e208c00, 0x4e203400, 0x4e203c00, 0x6e203400, 0x6e203c00
		name := func(base uint32) string {
			switch base {
			case cmeq:
				return "cmeq"
			case cmgt:
				return "cmgt"
			case cmge:
				return "cmge"
			case cmhi:
				return "cmhi"
			}
			return "cmhs"
		}
		cmp := func(base uint32, x, y uint32) { three(base, name(base), a, x, y) }
		if ins.Disp == 1 {
			// A compare against zero (CMEQ, CMGT, CMGE, CMLT and CMLE #0), signed
			// conditions only; C is unused.
			zero := func(base uint32, mnemonic string) {
				emit(base|size<<22|b<<5|a, "%s %s.%s, %s.%s, #0", mnemonic, v(a), suffix, v(b), suffix)
			}
			switch op.BranchCondition(ins.Imm) {
			case op.BranchEqual:
				zero(0x4e209800, "cmeq")
			case op.BranchNotEqual:
				zero(0x4e209800, "cmeq")
				not()
			case op.BranchLess:
				zero(0x4e20a800, "cmlt")
			case op.BranchLessEqual:
				zero(0x6e209800, "cmle")
			case op.BranchGreater:
				zero(0x4e208800, "cmgt")
			case op.BranchGreaterEqual:
				zero(0x6e208800, "cmge")
			default:
				return machine.ErrUnsupportedOperation
			}
			break
		}
		switch op.BranchCondition(ins.Imm) {
		case op.BranchEqual:
			cmp(cmeq, b, c)
		case op.BranchNotEqual:
			cmp(cmeq, b, c)
			not()
		case op.BranchLess:
			cmp(cmgt, c, b)
		case op.BranchGreaterEqual:
			cmp(cmge, b, c)
		case op.BranchLessEqual:
			cmp(cmge, c, b)
		case op.BranchGreater:
			cmp(cmgt, b, c)
		case op.BranchBelow:
			cmp(cmhi, c, b)
		case op.BranchAboveEqual:
			cmp(cmhs, b, c)
		case op.BranchBelowEqual:
			cmp(cmhs, c, b)
		case op.BranchAbove:
			cmp(cmhi, b, c)
		default:
			return machine.ErrUnsupportedOperation
		}
	case op.OpVFCompare:
		sz := uint32(0)
		if ins.Bits == 64 {
			sz = 1
		}
		fsuffix := [...]string{"4S", "2D"}[sz]
		const fcmeq, fcmge, fcmgt = 0x4e20e400, 0x6e20e400, 0x6ea0e400
		name := func(base uint32) string {
			switch base {
			case fcmeq:
				return "fcmeq"
			case fcmge:
				return "fcmge"
			}
			return "fcmgt"
		}
		cmp := func(base uint32, dst, x, y uint32) {
			emit(base|sz<<22|y<<16|x<<5|dst, "%s %s.%s, %s.%s, %s.%s", name(base), v(dst), fsuffix, v(x), fsuffix, v(y), fsuffix)
		}
		// Conditions pair with their negations (c^1); the second of each
		// pair is the first followed by MVN.
		switch c0 := op.FloatCondition(ins.Imm) &^ 1; c0 {
		case op.FloatEqual:
			cmp(fcmeq, a, b, c)
		case op.FloatLess:
			cmp(fcmgt, a, c, b)
		case op.FloatLessEqual:
			cmp(fcmge, a, c, b)
		case op.FloatGreater:
			cmp(fcmgt, a, b, c)
		case op.FloatGreaterEqual:
			cmp(fcmge, a, b, c)
		case op.FloatOrdered:
			// b >= c or c > b: false only when unordered. V31 first, so A
			// may alias B or C.
			cmp(fcmgt, 31, c, b)
			cmp(fcmge, a, b, c)
			or31()
		case op.FloatOrderedNotEqual:
			cmp(fcmgt, 31, c, b)
			cmp(fcmgt, a, b, c)
			or31()
		default:
			return machine.ErrUnsupportedOperation
		}
		if ins.Imm&1 != 0 {
			not()
		}
	case op.OpSelect:
		// B is the mask; C where it is set, D elsewhere.
		switch {
		case a == b:
			emit(0x6e601c00|d<<16|c<<5|a, "bsl %s.16B, %s.16B, %s.16B", v(a), v(c), v(d))
		case a == d:
			emit(0x6ea01c00|b<<16|c<<5|a, "bit %s.16B, %s.16B, %s.16B", v(a), v(c), v(b))
		case a == c:
			emit(0x6ee01c00|b<<16|d<<5|a, "bif %s.16B, %s.16B, %s.16B", v(a), v(d), v(b))
		default:
			emit(0x4ea01c00|b<<16|b<<5|a, "mov %s.16B, %s.16B", v(a), v(b))
			emit(0x6e601c00|d<<16|c<<5|a, "bsl %s.16B, %s.16B, %s.16B", v(a), v(c), v(d))
		}
	default:
		return machine.ErrUnsupportedOperation
	}
	return nil
}

// narrowMask narrows mask src of Bits-wide lanes to bytes in V31 with XTN,
// so the byte mask path packs it; it returns the register to pack.
func narrowMask(plan *concretePlan, bits uint8, src uint32, text bool) uint32 {
	for size := uint32(0); bits > 8; bits /= 2 {
		switch bits {
		case 16:
			size = 0
		case 32:
			size = 1
		case 64:
			size = 2
		}
		plan.parts[plan.n].word = 0x0e212800 | size<<22 | src<<5 | 31
		if text {
			from := [...]string{"8H", "4S", "2D"}[size]
			to := [...]string{"8B", "4H", "2S"}[size]
			plan.parts[plan.n].text = fmt.Sprintf("xtn V31.%s, %s.%s", to, registerName(vq, src, 0), from)
		}
		plan.n++
		src = 31
	}
	return src
}
