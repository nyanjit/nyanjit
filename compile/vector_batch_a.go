package compile

import (
	"slices"

	"github.com/nyanjit/nyanjit/ir"
)

// Vector batch A (Wasm SIMD's hot set): OpVReinterpret, OpFMin, OpFMax,
// OpVFCompare, OpVMaskVector, OpVNarrowSigned, OpVNarrowUnsigned and the
// integer minimum and maximum, plus vector float arithmetic, conversions
// and mask selects. The legalizer lowers each to existing scalar operations
// lane by lane; scalar OpFMin, OpFMax and the minimum and maximum take the
// same expansion, so no backend implements them. Only OpVReinterpret has a
// native form, in the baseline engine: a copy of the piece.

// batchAScalar reports whether o, on scalars, is one of batch A's
// operations that the legalizer expands.
func batchAScalar(o ir.Opcode) bool {
	switch o {
	case ir.OpFMin, ir.OpFMax, ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		return true
	}
	return false
}

// expandScalar emits batch A operation o on w-bit scalars a and b and
// returns the result.
func (l *vectorLegalizer) expandScalar(o ir.Opcode, w uint8, a, b int) int {
	if o == ir.OpFMin || o == ir.OpFMax {
		return l.floatMinMax(o == ir.OpFMax, w, a, b)
	}
	return l.minMax(o, w, a, b)
}

// minMax emits the signed or unsigned minimum or maximum of w-bit a and b.
func (l *vectorLegalizer) minMax(o ir.Opcode, w uint8, a, b int) int {
	condition := ir.BranchBelow
	if o == ir.OpMinSigned || o == ir.OpMaxSigned {
		condition = ir.BranchLess
	}
	less := l.compare(w, condition, a, b)
	if o == ir.OpMinSigned || o == ir.OpMinUnsigned {
		return l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: less, B: a, C: b})
	}
	return l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: less, B: b, C: a})
}

// floatMinMax emits the IEEE 754-2019 minimum or maximum of w-bit floats a
// and b: the ordered smaller or larger one; of equal ones their bits ORed
// (minimum) or ANDed (maximum), so -0 orders below +0; and a + b, a quiet
// NaN, when either is a NaN.
func (l *vectorLegalizer) floatMinMax(max bool, w uint8, a, b int) int {
	fcompare := func(x int, c ir.FloatCondition, y int) int {
		return l.emit(ir.Instruction{Op: ir.OpFCompare, Bits: w, A: x, B: y, Imm: uint64(c)})
	}
	less, greater := fcompare(a, ir.FloatLess, b), fcompare(b, ir.FloatLess, a)
	equal := fcompare(a, ir.FloatEqual, b)
	combine := ir.OpOr
	if max {
		combine, less, greater = ir.OpAnd, greater, less
	}
	same := l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: equal, B: l.binary(combine, w, a, b), C: l.binary(ir.OpFAdd, w, a, b)})
	other := l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: greater, B: b, C: same})
	return l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: less, B: a, C: other})
}

// batchALanes lowers batch A vector operation ins, of type t, lane by lane:
// it returns the result's lanes and whether ins is one of them.
func (l *vectorLegalizer) batchALanes(ins *ir.Instruction, t ir.Type) ([]int, bool) {
	w := t.LaneBits
	var lanes []int
	switch ins.Op {
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv:
		a, b := l.unpack(ins.A), l.unpack(ins.B)
		for n := range a {
			lanes = append(lanes, l.binary(ins.Op, w, a[n], b[n]))
		}
	case ir.OpFMin, ir.OpFMax, ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		a, b := l.unpack(ins.A), l.unpack(ins.B)
		for n := range a {
			lanes = append(lanes, l.expandScalar(ins.Op, w, a[n], b[n]))
		}
	case ir.OpFSqrt, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		for _, x := range l.unpack(ins.A) {
			lanes = append(lanes, l.emit(ir.Instruction{Op: ins.Op, Bits: w, A: x, Imm: ins.Imm}))
		}
	case ir.OpSelect:
		m, a, b := l.unpack(ins.A), l.unpack(ins.B), l.unpack(ins.C)
		for n := range a {
			lanes = append(lanes, l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: m[n], B: a[n], C: b[n]}))
		}
	case ir.OpVFCompare:
		a, b := l.unpack(ins.A), l.unpack(ins.B)
		for n := range a {
			c := l.emit(ir.Instruction{Op: ir.OpFCompare, Bits: ins.Bits, A: a[n], B: b[n], Imm: ins.Imm})
			lanes = append(lanes, l.cast(c, 8))
		}
	case ir.OpVMaskVector:
		// A mask lane is 0 or 1: its negation is the lane of all ones.
		zero := l.constant(w, 0)
		for _, m := range l.unpack(ins.A) {
			lanes = append(lanes, l.binary(ir.OpSub, w, zero, l.cast(m, w)))
		}
	case ir.OpVReinterpret:
		lanes = l.reinterpretLanes(l.unpack(ins.A), l.source.Instructions[ins.A].ValueType().LaneBits, w)
	case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		wide := 2 * w
		lo, hi := l.constant(wide, ^uint64(0)<<(w-1)), l.constant(wide, uint64(1)<<(w-1)-1)
		if ins.Op == ir.OpVNarrowUnsigned {
			lo, hi = l.constant(wide, 0), l.constant(wide, uint64(1)<<w-1)
		}
		for _, x := range append(append([]int(nil), l.unpack(ins.A)...), l.unpack(ins.B)...) {
			x = l.emit(ir.Instruction{Op: ir.OpSelect, Bits: wide, A: l.compare(wide, ir.BranchLess, x, lo), B: lo, C: x})
			x = l.emit(ir.Instruction{Op: ir.OpSelect, Bits: wide, A: l.compare(wide, ir.BranchLess, hi, x), B: hi, C: x})
			lanes = append(lanes, l.cast(x, w))
		}
	default:
		return nil, false
	}
	return lanes, true
}

// reinterpretLanes regroups lanes of width from into lanes of width to
// through 64-bit words, lane zero in the low bits.
func (l *vectorLegalizer) reinterpretLanes(in []int, from, to uint8) []int {
	if from == to {
		return in
	}
	total := len(in) * int(from)
	words := make([]int, (total+63)/64)
	for k := range words {
		words[k] = -1
	}
	for i, x := range in {
		bit := i * int(from)
		v := l.cast(x, 64)
		if s := bit % 64; s != 0 {
			v = l.emit(ir.Instruction{Op: ir.OpShiftLeft, Bits: 64, A: v, Imm: uint64(s)})
		}
		if k := bit / 64; words[k] < 0 {
			words[k] = v
		} else {
			words[k] = l.binary(ir.OpOr, 64, words[k], v)
		}
	}
	out := make([]int, 0, total/int(to))
	for bit := 0; bit < total; bit += int(to) {
		v := words[bit/64]
		if s := bit % 64; s != 0 {
			v = l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: v, Imm: uint64(s)})
		}
		out = append(out, l.cast(v, to))
	}
	return out
}

// isFloatLaneOperation reports whether o is float arithmetic or a
// conversion, which on vectors works on float lanes.
func isFloatLaneOperation(o ir.Opcode) bool {
	switch o {
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax:
		return true
	}
	return isUnaryFloatLane(o)
}

// engineLaneOperation reports whether vector operation o is native in the
// engine beyond the SSA pipeline's set (nativeVectorOperation): immediate
// shifts and rotations, the integer minimum and maximum, and narrowing.
func engineLaneOperation(o ir.Opcode) bool {
	switch o {
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight,
		ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned, ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		return true
	}
	return false
}

// isUnaryFloatLane reports whether float lane operation o has one operand.
func isUnaryFloatLane(o ir.Opcode) bool {
	switch o {
	case ir.OpFSqrt, ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		return true
	}
	return false
}

// floatLanes reports whether t is a vector of binary32 or binary64 lanes,
// as ir requires of vector float operations.
func floatLanes(t ir.Type) bool {
	return t.Kind == ir.VectorKind && (t.LaneBits == 32 || t.LaneBits == 64)
}

// onlyMaskBits reports whether every use of mask id is an OpVMaskBits: a
// native mask has no lanes to extract, so a compare is native only when
// its mask feeds native mask extraction alone.
func (l *vectorLegalizer) onlyMaskBits(id int) bool {
	var buffer [4]int
	for k := id + 1; k < len(l.source.Instructions); k++ {
		ins := &l.source.Instructions[k]
		for _, x := range ins.InputsInto(buffer[:0]) {
			if x == id && ins.Op != ir.OpVMaskBits {
				return false
			}
		}
	}
	for _, exit := range l.source.ScopeExits {
		if slices.Contains(exit.Exports, id) || slices.Contains(exit.Hidden, id) {
			return false
		}
	}
	return true
}

// isMaskOperation reports whether ins makes or consumes a mask: a compare,
// mask extraction, mask to vector, or a mask select.
func isMaskOperation(ins ir.Instruction) bool {
	switch ins.Op {
	case ir.OpVCompare, ir.OpVFCompare, ir.OpVMaskBits, ir.OpVMaskVector:
		return true
	case ir.OpSelect:
		return ins.Type.Kind == ir.VectorKind
	}
	return false
}

// nativeMask reports whether the engine lowers mask operation id natively:
// on a target with native masks, as vectors of all-ones or zero lanes. A
// native mask has no lanes to extract, so a compare is native only when
// each use is native too (nativeMaskUses); a consumer is native when its
// mask is, at the same lane width.
func (l *vectorLegalizer) nativeMask(id int, ins *ir.Instruction, t ir.Type) bool {
	if !baselineNativeMasks(l.arch) {
		return false
	}
	pieces := func(x int) bool { return len(l.values[x].pieces) > 0 }
	switch ins.Op {
	case ir.OpVCompare, ir.OpVFCompare:
		in := l.source.Instructions[ins.A].ValueType()
		return in.Bits()%128 == 0 && pieces(ins.A) && pieces(ins.B) && l.nativeMaskUses(id, ins.Bits)
	case ir.OpVMaskBits:
		return pieces(ins.A)
	case ir.OpVMaskVector:
		return pieces(ins.A) && t.Bits()%128 == 0 && l.values[ins.A].pieces[0].t.LaneBits == t.LaneBits
	case ir.OpSelect:
		return pieces(ins.A) && pieces(ins.B) && pieces(ins.C) && t.Bits()%128 == 0 && l.values[ins.A].pieces[0].t.LaneBits == t.LaneBits
	}
	return false
}

// nativeMaskUses reports whether every use of mask id, whose compare reads
// lanes of width lane, is a native mask consumer: OpVMaskBits, or a mask
// select or OpVMaskVector of that lane width, in id's own straight-line
// code (no label argument, Var, scope capture or step operand).
func (l *vectorLegalizer) nativeMaskUses(id int, lane uint8) bool {
	var buffer [4]int
	for k := id + 1; k < len(l.source.Instructions); k++ {
		ins := &l.source.Instructions[k]
		for _, x := range ins.InputsInto(buffer[:0]) {
			if x != id {
				continue
			}
			t := ins.ValueType()
			switch {
			case ins.Op == ir.OpVMaskBits:
			case ins.Op == ir.OpVMaskVector && t.LaneBits == lane && t.Bits()%128 == 0:
			case ins.Op == ir.OpSelect && ins.A == id && ins.B != id && ins.C != id && t.Kind == ir.VectorKind && t.LaneBits == lane && t.Bits()%128 == 0:
			default:
				return false
			}
		}
	}
	for _, exit := range l.source.ScopeExits {
		if slices.Contains(exit.Exports, id) || slices.Contains(exit.Hidden, id) {
			return false
		}
	}
	if c := l.source.Control; c != nil {
		for _, step := range c.Steps {
			if !step.IsLabel && (slices.Contains(step.Args, id) || slices.Contains(step.OtherArgs, id) || slices.Contains(step.Values, id) ||
				termUsesResult(step.Term, step.Result) && step.Result == id || step.Term == ir.TermSwitch && step.Selector == id) {
				return false
			}
		}
	}
	return true
}
