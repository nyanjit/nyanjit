package irinterp

import (
	"encoding/binary"
	"fmt"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

// vector executes a vector or mask operation lane by lane, with the meaning
// that scalar lowering (VectorsOff) gives it.
func (m *machine) vector(i int, ins *ir.Instruction) error {
	t := ins.ValueType()
	lanes := int(t.Lanes)
	bits := t.LaneBits
	mask := widthMask(bits)
	vals := m.vals
	out := make([]uint64, lanes)
	set := func(inputs ...value) { vals[i] = value{lanes: out, t: merge(inputs...)} }
	switch ins.Op {
	case ir.OpVZero:
		set()
	case ir.OpVConst:
		size := int(bits / 8)
		for n := range out {
			var word [8]byte
			copy(word[:], ins.Data[n*size:(n+1)*size])
			out[n] = binary.LittleEndian.Uint64(word[:]) & mask
		}
		set()
	case ir.OpVSplat:
		a := vals[ins.A]
		for n := range out {
			out[n] = a.x & mask
		}
		set(a)
	case ir.OpVLoad:
		a := vals[ins.A]
		size := int(bits / 8)
		for n := range out {
			out[n] = load(a.x+uint64(n*size), size, ins.ByteOrder)
		}
		set(a)
		if m.memory {
			vals[i].t = unknown
		}
	case ir.OpVStore:
		a, b := vals[ins.A], vals[ins.B]
		if a.t != exact || b.t != exact {
			m.memory = true
		}
		size := int(bits / 8)
		for n, x := range b.lanes {
			store(a.x+uint64(n*size), size, ins.ByteOrder, x)
		}
	case ir.OpVExtract:
		a := vals[ins.A]
		vals[i] = value{x: a.lanes[ins.Imm], t: merge(a)}
	case ir.OpVInsert, ir.OpVInsertZero:
		a, b := vals[ins.A], vals[ins.B]
		copy(out, a.lanes)
		out[ins.Imm] = b.x & mask
		set(a, b)
	case ir.OpVCompare:
		a, b := vals[ins.A], vals[ins.B]
		for n := range out {
			if compare(ir.BranchCondition(ins.Imm), a.lanes[n], b.lanes[n], ins.Bits) {
				out[n] = 1
			}
		}
		set(a, b)
	case ir.OpVMaskBits:
		a := vals[ins.A]
		var x uint64
		for n, lane := range a.lanes {
			x |= (lane & 1) << n
		}
		vals[i] = value{x: x & widthMask(ins.Bits), t: merge(a)}
	case ir.OpIntrinsic:
		if m.crypto(i, ins) {
			return nil
		}
		if fn := intrinsic.ID(ins.Imm); fn == intrinsic.RCPPS || fn == intrinsic.RSQRTPS {
			a := vals[ins.Args[0]]
			for k, x := range a.lanes {
				out[k] = uint64(estimateLane(uint32(x), fn == intrinsic.RSQRTPS))
			}
			set(a)
			break
		}
		selector := ins.Imm - uint64(intrinsic.VCarrylessMul(0, 0))
		if selector > 3 {
			return fmt.Errorf("unsupported intrinsic %v", intrinsic.ID(ins.Imm))
		}
		a, b := vals[ins.Args[0]], vals[ins.Args[1]]
		for chunk := 0; chunk < lanes; chunk += 2 {
			x, y := a.lanes[chunk+int(selector&1)], b.lanes[chunk+int(selector>>1)]
			var lo, hi uint64
			for bit := range uint64(64) {
				if y>>bit&1 == 0 {
					continue
				}
				lo ^= x << bit
				if bit != 0 {
					hi ^= x >> (64 - bit)
				}
			}
			out[chunk], out[chunk+1] = lo, hi
		}
		set(a, b)
	case ir.OpVShuffle:
		a, b := vals[ins.A], vals[ins.B]
		for n, index := range ins.Data {
			if int(index) < lanes {
				out[n] = a.lanes[index]
			} else {
				out[n] = b.lanes[int(index)-lanes]
			}
		}
		set(a, b)
	case ir.OpVExtendUnsigned, ir.OpVExtendSigned:
		// An input of twice the lanes widens its half Imm.
		a := vals[ins.A]
		half := a.lanes[int(ins.Imm)*lanes:]
		narrow := bits / 2
		for n := range out {
			x := half[n]
			if ins.Op == ir.OpVExtendSigned && x>>(narrow-1)&1 != 0 {
				x |= mask &^ widthMask(narrow)
			}
			out[n] = x & mask
		}
		set(a)
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor:
		a, b := vals[ins.A], vals[ins.B]
		for n := range out {
			out[n] = integer(ins.Op, a.lanes[n], b.lanes[n], bits)
		}
		set(a, b)
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		a := vals[ins.A]
		for n := range out {
			out[n] = shift(ins.Op, a.lanes[n], ins.Imm, bits)
		}
		set(a)
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		immediate, _ := op.ShiftByOperation(ins.Op)
		a, b := vals[ins.A], vals[ins.B]
		for n := range out {
			count := b.x
			if b.lanes != nil {
				count = b.lanes[n]
			}
			out[n] = shift(immediate, a.lanes[n], count, bits)
		}
		set(a, b)
	case ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		a, b := vals[ins.A], vals[ins.B]
		for n := range out {
			out[n] = minMax(ins.Op, a.lanes[n], b.lanes[n], bits)
		}
		set(a, b)
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax, ir.OpFSqrt:
		a, b := vals[ins.A], vals[ins.A]
		if ins.Op != ir.OpFSqrt {
			b = vals[ins.B]
		}
		results := make([]value, lanes)
		for n := range out {
			p, q := value{x: a.lanes[n], t: a.t}, value{x: b.lanes[n], t: b.t}
			switch ins.Op {
			case ir.OpFMin, ir.OpFMax:
				results[n] = floatMinMax(ins.Op == ir.OpFMax, bits, p, q)
			case ir.OpFSqrt:
				results[n] = floatSqrt(bits, p)
			default:
				results[n] = float(ins.Op, bits, p, q)
			}
			out[n] = results[n].x
		}
		vals[i] = value{lanes: out, t: merge(results...)}
	case ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		a := vals[ins.A]
		results := make([]value, lanes)
		for n := range out {
			if ins.Op == ir.OpFFromSigned || ins.Op == ir.OpFFromUnsigned {
				results[n] = floatResult(bits, fromInteger(ins.Op == ir.OpFFromSigned, a.lanes[n], bits, bits), a)
			} else {
				s := ir.ConversionSemantics(ins.Imm)
				x, defined := toInteger(ins.Op == ir.OpFToSigned, s, a.lanes[n], bits, bits)
				results[n] = value{x: x}
				if !defined || a.t == unknown || a.t == nanPayload && s != ir.ConversionSaturate {
					results[n].t = unknown
				}
			}
			out[n] = results[n].x
		}
		vals[i] = value{lanes: out, t: merge(results...)}
		if (ins.Op == ir.OpFFromSigned || ins.Op == ir.OpFFromUnsigned) && a.t != exact {
			vals[i].t = unknown
		}
	case ir.OpSelect:
		a, b, c := vals[ins.A], vals[ins.B], vals[ins.C]
		for n := range out {
			out[n] = c.lanes[n]
			if a.lanes[n] != 0 {
				out[n] = b.lanes[n]
			}
		}
		set(b, c)
		if a.t != exact {
			vals[i].t = unknown
		}
	case ir.OpVFCompare:
		a, b := vals[ins.A], vals[ins.B]
		for n := range out {
			if floatCompare(ir.FloatCondition(ins.Imm), ins.Bits, a.lanes[n], b.lanes[n]) {
				out[n] = 1
			}
		}
		vals[i] = value{lanes: out}
		// A NaN's payload does not matter, only that it is a NaN.
		if a.t == unknown || b.t == unknown {
			vals[i].t = unknown
		}
	case ir.OpVMaskVector:
		a := vals[ins.A]
		for n := range out {
			if a.lanes[n] != 0 {
				out[n] = mask
			}
		}
		set(a)
	case ir.OpVReinterpret:
		a := vals[ins.A]
		in := m.ops[ins.A].ValueType()
		raw := make([]byte, 0, t.Bits()/8)
		for _, x := range a.lanes {
			raw = binary.LittleEndian.AppendUint64(raw, x)[:len(raw)+int(in.LaneBits/8)]
		}
		size := int(bits / 8)
		for n := range out {
			var word [8]byte
			copy(word[:], raw[n*size:(n+1)*size])
			out[n] = binary.LittleEndian.Uint64(word[:])
		}
		set(a)
	case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		a, b := vals[ins.A], vals[ins.B]
		wide := 2 * bits
		lo, hi := -int64(1)<<(bits-1), int64(1)<<(bits-1)-1
		if ins.Op == ir.OpVNarrowUnsigned {
			lo, hi = 0, int64(mask)
		}
		for n := range out {
			x := a.lanes[n%(lanes/2)]
			if n >= lanes/2 {
				x = b.lanes[n-lanes/2]
			}
			v := min(max(int64(signExtend(x, wide)), lo), hi)
			out[n] = uint64(v) & mask
		}
		set(a, b)
	default:
		return fmt.Errorf("vector %s at value %d: %w", ins.Op, i, ErrUnsupported)
	}
	return nil
}

// estimateLane models the portable Q14 result. Hardware estimates may
// differ in their low bits within the instruction's error bound.
func estimateLane(x uint32, root bool) uint32 {
	sign, mag := x&0x80000000, x&0x7fffffff
	e := mag >> 23
	switch {
	case mag > 0x7f800000:
		return x | 0x400000
	case e == 0:
		return sign | 0x7f800000
	case root && sign != 0:
		return 0xffc00000
	case e == 255 || !root && mag > 0x7e800000:
		return sign
	}
	m, y := (mag&0x7fffff)>>9|1<<14, uint32(1<<14)
	if root {
		m <<= (e + 1) & 1
		for range 5 {
			y = y * (3<<14 - ((m * y >> 14) * y >> 16)) >> 15
		}
		return (189-(e+1)/2)<<23 + y<<9
	}
	for range 5 {
		y = y * (2<<14 - (m * y >> 15)) >> 14
	}
	return sign | ((252-e)<<23 + y<<9)
}
