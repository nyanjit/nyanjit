package arm64

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

// Saturating narrow and integer minimum and maximum (FORMS batch B).

// narrowMinMaxPlan appends OpVNarrowSigned/Unsigned (A = B's lanes then C's,
// narrowed to Bits with signed or unsigned saturation: SQXTN/SQXTN2 or
// SQXTUN/SQXTUN2) or a minimum or maximum (SMIN/SMAX/UMIN/UMAX; 64-bit
// lanes CMGT or CMHI into V31 and a bit select).
func narrowMinMaxPlan(plan *concretePlan, ins machine.Instruction, text bool) error {
	vn := func(r backend.Register) uint32 { return uint32(backend.VectorNumber(r)) }
	a, b, c := vn(ins.A), vn(ins.B), vn(ins.C)
	v := func(n uint32) string { return registerName(vq, n, 0) }
	emit := func(word uint32, s string) {
		plan.parts[plan.n].word = word
		if text {
			plan.parts[plan.n].text = s
		}
		plan.n++
	}
	size, suffix, _ := vectorLanes(ins.Bits)
	switch ins.Arithmetic {
	case op.OpVNarrowSigned, op.OpVNarrowUnsigned:
		if ins.Bits > 32 {
			return machine.ErrUnsupportedOperation
		}
		low, high, name := uint32(0x0e214800), uint32(0x4e214800), "sqxtn"
		if ins.Arithmetic == op.OpVNarrowUnsigned {
			low, high, name = 0x2e212800, 0x6e212800, "sqxtun"
		}
		wide := []string{"8H", "4S", "2D"}[size]
		half := []string{"8B", "4H", "2S"}[size]
		// The low half's instruction clears A's high half, so a C in A
		// is narrowed in V31 first.
		d := a
		if a == c {
			d = 31
		}
		emit(low|size<<22|b<<5|d, name+" "+v(d)+"."+half+", "+v(b)+"."+wide)
		emit(high|size<<22|c<<5|d, name+"2 "+v(d)+"."+suffix+", "+v(c)+"."+wide)
		if d != a {
			emit(0x4ea01c00|d<<16|d<<5|a, "mov "+v(a)+".16B, "+v(d)+".16B")
		}
	case op.OpMinSigned, op.OpMinUnsigned, op.OpMaxSigned, op.OpMaxUnsigned:
		three := func(word uint32, name string, d, x, y uint32) {
			emit(word|size<<22|y<<16|x<<5|d, name+" "+v(d)+"."+suffix+", "+v(x)+"."+suffix+", "+v(y)+"."+suffix)
		}
		if ins.Bits < 64 {
			word, name := uint32(0x4e206c00), "smin"
			switch ins.Arithmetic {
			case op.OpMaxSigned:
				word, name = 0x4e206400, "smax"
			case op.OpMinUnsigned:
				word, name = 0x6e206c00, "umin"
			case op.OpMaxUnsigned:
				word, name = 0x6e206400, "umax"
			}
			three(word, name, a, b, c)
			break
		}
		// V31 = lanes where B is the result: C > B for a minimum, B > C
		// for a maximum.
		word, name := uint32(0x4e203400), "cmgt"
		if ins.Arithmetic == op.OpMinUnsigned || ins.Arithmetic == op.OpMaxUnsigned {
			word, name = 0x6e203400, "cmhi"
		}
		if ins.Arithmetic == op.OpMinSigned || ins.Arithmetic == op.OpMinUnsigned {
			three(word, name, 31, c, b)
		} else {
			three(word, name, 31, b, c)
		}
		switch a {
		case c:
			emit(0x6ea01c00|31<<16|b<<5|a, "bit "+v(a)+".16B, "+v(b)+".16B, V31.16B")
		case b:
			emit(0x6ee01c00|31<<16|c<<5|a, "bif "+v(a)+".16B, "+v(c)+".16B, V31.16B")
		default:
			emit(0x4ea01c00|c<<16|c<<5|a, "mov "+v(a)+".16B, "+v(c)+".16B")
			emit(0x6ea01c00|31<<16|b<<5|a, "bit "+v(a)+".16B, "+v(b)+".16B, V31.16B")
		}
	default:
		return machine.ErrUnsupportedOperation
	}
	return nil
}
