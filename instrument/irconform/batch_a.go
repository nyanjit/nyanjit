package irconform

import (
	byteorder "encoding/binary"
	"math"

	"github.com/moriyoshi/nyanjit/ir"
)

// floatLanePairs are the lanes of the float inputs of vector batch A: equal
// values, zeros of both signs in both orders, infinities and subnormals, so
// that no stored result is a NaN (the interpreter's NaN payload is its own).
var floatLanePairs = [][2]float64{
	{1.5, 1.5}, {math.Copysign(0, -1), 0}, {0, math.Copysign(0, -1)}, {-2.25, 3},
	{math.Inf(1), 1}, {math.Inf(-1), 2}, {-1, -1}, {0.1, 0.2},
}

// floatLaneData encodes lane n of t as value(n), as OpVConst data.
func floatLaneData(t ir.Type, value func(n int) float64) []byte {
	out := make([]byte, 0, t.Bits()/8)
	for n := range int(t.Lanes) {
		v := value(n)
		if t.LaneBits == 32 {
			out = byteorder.LittleEndian.AppendUint32(out, math.Float32bits(float32(v)))
		} else {
			out = byteorder.LittleEndian.AppendUint64(out, math.Float64bits(v))
		}
	}
	return out
}

// batchACases cover vector batch A at every width it accepts: the scalar
// minimum and maximum, and the vector operations lane by lane.
func batchACases() []Case {
	var cases []Case
	for _, w := range []uint8{32, 64} {
		var pairs [][]uint64
		for _, x := range floatValues(w) {
			for _, y := range floatValues(w) {
				pairs = append(pairs, []uint64{x, y})
			}
		}
		for _, op := range []ir.Opcode{ir.OpFMin, ir.OpFMax} {
			cases = append(cases, Case{Name: name("float", op, w), Inputs: pairs,
				Build: straight(append(params(w, w), ir.Instruction{Op: op, Bits: w, A: 0, B: 1})...)})
		}
	}
	minMax := []ir.Opcode{ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned}
	for _, w := range widths {
		for _, op := range minMax {
			cases = append(cases, Case{Name: name("integer", op, w), Inputs: binary(w),
				Build: straight(append(params(w, w), ir.Instruction{Op: op, Bits: w, A: 0, B: 1})...)})
		}
	}
	none := [][]uint64{{}}
	add := func(group string, t ir.Type, body func(next, x, y int) ([]ir.Instruction, int, int), detail ...any) {
		cases = append(cases, Case{Name: name("vector", append([]any{group, t.Lanes, t.LaneBits}, detail...)...), Buffer: vectorSize, Inputs: none, Build: vectorProgram(t, nil, body)})
	}
	for _, t := range vectorTypes {
		bits := t.LaneBits
		mask := ir.Mask(t.Lanes)
		for _, op := range minMax {
			add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
				return []ir.Instruction{{Op: op, Type: t, Bits: bits, A: x, B: y}}, next, -1
			})
		}
		for _, u := range vectorTypes {
			if u.Bits() == t.Bits() && u != t {
				add("OpVReinterpret", t, func(next, x, y int) ([]ir.Instruction, int, int) {
					return []ir.Instruction{
						{Op: ir.OpVReinterpret, Type: u, Bits: u.LaneBits, A: x},
						{Op: ir.OpVReinterpret, Type: u, Bits: u.LaneBits, A: y},
						{Op: ir.OpAdd, Type: u, Bits: u.LaneBits, A: next, B: next + 1},
					}, next + 2, -1
				}, u.LaneBits)
			}
		}
		for _, c := range []ir.BranchCondition{ir.BranchLess, ir.BranchBelow, ir.BranchEqual} {
			compare := ir.Instruction{Op: ir.OpVCompare, Type: mask, Bits: bits, Imm: uint64(c)}
			add("OpVMaskVector", t, func(next, x, y int) ([]ir.Instruction, int, int) {
				compare.A, compare.B = x, y
				return []ir.Instruction{compare, {Op: ir.OpVMaskVector, Type: t, Bits: bits, A: next}}, next + 1, -1
			}, conditionName[c])
			add("OpSelect", t, func(next, x, y int) ([]ir.Instruction, int, int) {
				compare.A, compare.B = x, y
				return []ir.Instruction{compare, {Op: ir.OpSelect, Type: t, Bits: bits, A: next, B: y, C: x}}, next + 1, -1
			}, conditionName[c])
		}
		if bits >= 16 {
			narrow := ir.Vec(2*t.Lanes, bits/2)
			for _, op := range []ir.Opcode{ir.OpVNarrowSigned, ir.OpVNarrowUnsigned} {
				add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
					return []ir.Instruction{{Op: op, Type: narrow, Bits: bits / 2, A: x, B: y}}, next, -1
				})
				// Small lanes, most of them in range.
				add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
					return []ir.Instruction{
						{Op: ir.OpShiftRightArithmetic, Type: t, Bits: bits, A: x, Imm: uint64(bits/2 + 1)},
						{Op: ir.OpShiftRightArithmetic, Type: t, Bits: bits, A: y, Imm: uint64(bits/2 - 1)},
						{Op: op, Type: narrow, Bits: bits / 2, A: next, B: next + 1},
					}, next + 2, -1
				}, "small")
			}
		}
		if bits != 32 && bits != 64 {
			continue
		}
		fx := floatLaneData(t, func(n int) float64 { return floatLanePairs[n%len(floatLanePairs)][0] })
		fy := floatLaneData(t, func(n int) float64 { return floatLanePairs[n%len(floatLanePairs)][1] })
		// Division by a nonzero lane, and square roots of magnitudes.
		divisor := floatLaneData(t, func(n int) float64 {
			if y := floatLanePairs[n%len(floatLanePairs)][1]; y != 0 {
				return y
			}
			return 4
		})
		magnitude := floatLaneData(t, func(n int) float64 { return math.Abs(floatLanePairs[n%len(floatLanePairs)][0]) })
		consts := func(next int, a, b []byte) []ir.Instruction {
			return []ir.Instruction{{Op: ir.OpVConst, Type: t, Bits: bits, Data: a}, {Op: ir.OpVConst, Type: t, Bits: bits, Data: b}}
		}
		for _, op := range []ir.Opcode{ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax} {
			add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
				b := fy
				if op == ir.OpFDiv {
					b = divisor
				}
				return append(consts(next, fx, b), ir.Instruction{Op: op, Type: t, Bits: bits, A: next, B: next + 1}), next + 2, -1
			})
		}
		add("OpFSqrt", t, func(next, x, y int) ([]ir.Instruction, int, int) {
			return []ir.Instruction{{Op: ir.OpVConst, Type: t, Bits: bits, Data: magnitude}, {Op: ir.OpFSqrt, Type: t, Bits: bits, A: next}}, next + 1, -1
		})
		maskBits := uint8(8)
		for uint16(maskBits) < t.Lanes {
			maskBits *= 2
		}
		nan := floatLaneData(t, func(n int) float64 { return [...]float64{math.NaN(), 1, math.NaN(), 0}[n%4] })
		other := floatLaneData(t, func(n int) float64 { return [...]float64{2, math.NaN(), math.NaN(), math.Copysign(0, -1)}[n%4] })
		for c := ir.FloatEqual; c <= ir.FloatUnorderedEqual; c++ {
			for k, data := range [][2][]byte{{fx, fy}, {nan, other}} {
				add("OpVFCompare", t, func(next, x, y int) ([]ir.Instruction, int, int) {
					return append(consts(next, data[0], data[1]),
						ir.Instruction{Op: ir.OpVFCompare, Type: mask, Bits: bits, A: next, B: next + 1, Imm: uint64(c)},
						ir.Instruction{Op: ir.OpVMaskBits, Bits: maskBits, A: next + 2}), -1, next + 3
				}, c, k)
			}
		}
		// Which lanes of a minimum or maximum are NaNs.
		for _, op := range []ir.Opcode{ir.OpFMin, ir.OpFMax} {
			add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
				return append(consts(next, nan, other),
					ir.Instruction{Op: op, Type: t, Bits: bits, A: next, B: next + 1},
					ir.Instruction{Op: ir.OpVFCompare, Type: mask, Bits: bits, A: next + 2, B: next + 2, Imm: uint64(ir.FloatUnordered)},
					ir.Instruction{Op: ir.OpVMaskBits, Bits: maskBits, A: next + 3}), -1, next + 4
			}, "nan")
		}
		for _, op := range []ir.Opcode{ir.OpFFromSigned, ir.OpFFromUnsigned} {
			add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
				return []ir.Instruction{{Op: op, Type: t, Bits: bits, A: x}}, next, -1
			})
		}
		edge := floatLaneData(t, func(n int) float64 {
			return [...]float64{1.5, -1.5, 1e30, -1e30, math.NaN(), math.Inf(1), math.Inf(-1), -0.5}[n%8]
		})
		for _, op := range []ir.Opcode{ir.OpFToSigned, ir.OpFToUnsigned} {
			add(op.String(), t, func(next, x, y int) ([]ir.Instruction, int, int) {
				return []ir.Instruction{{Op: ir.OpVConst, Type: t, Bits: bits, Data: edge},
					{Op: op, Type: t, Bits: bits, A: next, Imm: uint64(ir.ConversionSaturate)}}, next + 1, -1
			}, "saturate")
		}
	}
	return cases
}
