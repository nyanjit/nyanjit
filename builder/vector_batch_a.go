package builder

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// Reinterpret returns vector v as type t, a vector of the same total width:
// the same bytes, in memory lane order.
func (b *Builder) Reinterpret(t ir.Type, v Value) (Value, error) {
	v, err := b.materialize(v)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(v) || v.Type().Kind != ir.VectorKind || t.Kind != ir.VectorKind || !t.Valid() || t.Bits() != v.Type().Bits() {
		return Value{}, fmt.Errorf("Reinterpret: need a vector and a vector type of the same width (got %+v and %+v): %w", v.Type(), t, ErrInvalidFunction)
	}
	return b.append(instruction{Op: ir.OpVReinterpret, Type: t, Bits: t.LaneBits, A: v.id}), nil
}

// FMin returns the IEEE 754-2019 minimum of binary32 or binary64 x and y,
// scalars or float-lane vectors of one type: a NaN when either is a NaN,
// and -0 below +0.
func (b *Builder) FMin(x, y Value) (Value, error) { return b.pairwise("FMin", ir.OpFMin, true, x, y) }

// FMax returns the IEEE 754-2019 maximum of x and y, as FMin does the
// minimum.
func (b *Builder) FMax(x, y Value) (Value, error) { return b.pairwise("FMax", ir.OpFMax, true, x, y) }

// MinSigned returns the signed minimum of same-width integers x and y,
// scalars or lane-wise vectors of one type.
func (b *Builder) MinSigned(x, y Value) (Value, error) {
	return b.pairwise("MinSigned", ir.OpMinSigned, false, x, y)
}

// MinUnsigned returns the unsigned minimum of x and y, as MinSigned does.
func (b *Builder) MinUnsigned(x, y Value) (Value, error) {
	return b.pairwise("MinUnsigned", ir.OpMinUnsigned, false, x, y)
}

// MaxSigned returns the signed maximum of x and y, as MinSigned does.
func (b *Builder) MaxSigned(x, y Value) (Value, error) {
	return b.pairwise("MaxSigned", ir.OpMaxSigned, false, x, y)
}

// MaxUnsigned returns the unsigned maximum of x and y, as MinSigned does.
func (b *Builder) MaxUnsigned(x, y Value) (Value, error) {
	return b.pairwise("MaxUnsigned", ir.OpMaxUnsigned, false, x, y)
}

// pairwise appends operation on x and y of one type: scalars of 8 to 64
// bits, or vectors; float operations need 32- or 64-bit lanes.
func (b *Builder) pairwise(name string, operation op, float bool, x, y Value) (Value, error) {
	values, err := b.materializeValues([]Value{x, y})
	if err != nil {
		return Value{}, err
	}
	x, y = values[0], values[1]
	t := x.Type()
	ok := b.valid(x) && b.valid(y) && t == y.Type() && x.composite == nil && y.composite == nil &&
		(t.Kind == ir.VectorKind || t.Kind == ir.ScalarKind && t.LaneBits <= 64) && (!float || t.LaneBits == 32 || t.LaneBits == 64)
	if !ok {
		return Value{}, fmt.Errorf("%s: operands must be in scope and have one scalar or vector type (got %+v and %+v): %w", name, t, y.Type(), ErrInvalidFunction)
	}
	if t.Kind == ir.VectorKind {
		return b.append(instruction{Op: operation, Type: t, Bits: t.LaneBits, A: x.id, B: y.id}), nil
	}
	if operation == ir.OpFMin {
		return b.Intrinsic(intrinsic.FMin, x, y)
	}
	if operation == ir.OpFMax {
		return b.Intrinsic(intrinsic.FMax, x, y)
	}
	return b.append(instruction{Op: operation, Bits: t.LaneBits, A: x.id, B: y.id}), nil
}

// VFCompare compares matching float-lane vectors (32- or 64-bit lanes) lane
// by lane with an IEEE 754 condition.
func (b *Builder) VFCompare(x Value, condition ir.FloatCondition, y Value) (VMask, error) {
	values, err := b.materializeValues([]Value{x, y})
	if err != nil {
		return VMask{}, err
	}
	x, y = values[0], values[1]
	t := x.Type()
	if !b.valid(x) || !b.valid(y) || t.Kind != ir.VectorKind || t != y.Type() || t.LaneBits != 32 && t.LaneBits != 64 || condition > ir.FloatUnorderedEqual {
		return VMask{}, fmt.Errorf("VFCompare: need two vectors of one float-lane type and a defined condition: %w", ErrInvalidFunction)
	}
	return VMask{b.append(instruction{Op: ir.OpVFCompare, Type: ir.Mask(t.Lanes), Bits: t.LaneBits, A: x.id, B: y.id, Imm: uint64(condition)})}, nil
}

// MaskVector returns mask m as vector type t of its lane count: a lane of
// all ones where m is true, else zero.
func (b *Builder) MaskVector(t ir.Type, m VMask) (Value, error) {
	value, err := b.materialize(m.value)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(value) || value.Type().Kind != ir.MaskKind || t.Kind != ir.VectorKind || !t.Valid() || t.Lanes != value.Type().Lanes {
		return Value{}, fmt.Errorf("MaskVector: need a mask and a vector type of its lane count: %w", ErrInvalidFunction)
	}
	return b.append(instruction{Op: ir.OpVMaskVector, Type: t, Bits: t.LaneBits, A: value.id}), nil
}

// SelectLanes returns, lane by lane, ifTrue where m is true and ifFalse
// elsewhere; both are vectors of one type with m's lane count.
func (b *Builder) SelectLanes(m VMask, ifTrue, ifFalse Value) (Value, error) {
	values, err := b.materializeValues([]Value{m.value, ifTrue, ifFalse})
	if err != nil {
		return Value{}, err
	}
	mask, x, y := values[0], values[1], values[2]
	t := x.Type()
	if !b.valid(mask) || !b.valid(x) || !b.valid(y) || t.Kind != ir.VectorKind || t != y.Type() || mask.Type() != ir.Mask(t.Lanes) {
		return Value{}, fmt.Errorf("SelectLanes: need a mask and two vectors of one type with its lane count: %w", ErrInvalidFunction)
	}
	return b.append(instruction{Op: ir.OpSelect, Type: t, Bits: t.LaneBits, A: mask.id, B: x.id, C: y.id}), nil
}

// NarrowLanesSigned narrows vectors x and y of one type with 16-, 32- or
// 64-bit lanes to one vector of twice the lanes at half the width: x's
// lanes, then y's, each saturated to the signed range.
func (b *Builder) NarrowLanesSigned(x, y Value) (Value, error) {
	return b.narrowLanes("NarrowLanesSigned", ir.OpVNarrowSigned, x, y)
}

// NarrowLanesUnsigned narrows as NarrowLanesSigned does, reading each lane
// as signed and saturating it to the unsigned range.
func (b *Builder) NarrowLanesUnsigned(x, y Value) (Value, error) {
	return b.narrowLanes("NarrowLanesUnsigned", ir.OpVNarrowUnsigned, x, y)
}

func (b *Builder) narrowLanes(name string, operation op, x, y Value) (Value, error) {
	values, err := b.materializeValues([]Value{x, y})
	if err != nil {
		return Value{}, err
	}
	x, y = values[0], values[1]
	t := x.Type()
	narrow := ir.Type{}
	if t.Kind == ir.VectorKind && t.LaneBits >= 16 {
		narrow = ir.Vec(2*t.Lanes, t.LaneBits/2)
	}
	if !b.valid(x) || !b.valid(y) || t != y.Type() || !narrow.Valid() {
		return Value{}, fmt.Errorf("%s: need two vectors of one type with 16-, 32- or 64-bit lanes (got %+v and %+v): %w", name, t, y.Type(), ErrInvalidFunction)
	}
	return b.append(instruction{Op: operation, Type: narrow, Bits: narrow.LaneBits, A: x.id, B: y.id}), nil
}

// WidenHalfLanes zero-extends the low half of v's lanes, or the high half,
// to twice their width: a vector of half the lane count. v's lanes must be
// 8, 16 or 32 bits wide.
func (b *Builder) WidenHalfLanes(v Value, high bool) (Value, error) {
	return b.widenHalf("WidenHalfLanes", ir.OpVExtendUnsigned, v, high)
}

// WidenHalfLanesSigned sign-extends half of v's lanes, as WidenHalfLanes
// zero-extends them.
func (b *Builder) WidenHalfLanesSigned(v Value, high bool) (Value, error) {
	return b.widenHalf("WidenHalfLanesSigned", ir.OpVExtendSigned, v, high)
}

func (b *Builder) widenHalf(name string, operation op, v Value, high bool) (Value, error) {
	v, err := b.materialize(v)
	if err != nil {
		return Value{}, err
	}
	t := v.Type()
	wide := ir.Type{}
	if t.Kind == ir.VectorKind && t.LaneBits <= 32 && t.Lanes%2 == 0 {
		wide = ir.Vec(t.Lanes/2, 2*t.LaneBits)
	}
	if !b.valid(v) || !wide.Valid() {
		return Value{}, fmt.Errorf("%s: need a vector of an even number of 8-, 16- or 32-bit lanes (got type %+v): %w", name, t, ErrInvalidFunction)
	}
	half := uint64(0)
	if high {
		half = 1
	}
	return b.append(instruction{Op: operation, Type: wide, Bits: wide.LaneBits, A: v.id, Imm: half}), nil
}

// vectorFloat appends float operation on vectors x and y (y unused for a
// unary operation) of one float-lane type.
func (b *Builder) vectorFloat(operation op, x, y Value, unary bool) (Value, error) {
	inputs := []Value{x, y}
	if unary {
		inputs = inputs[:1]
	}
	values, err := b.materializeValues(inputs)
	if err != nil {
		return Value{}, err
	}
	t := values[0].Type()
	ok := t.LaneBits == 32 || t.LaneBits == 64
	for _, v := range values {
		ok = ok && b.valid(v) && v.Type() == t
	}
	if !ok {
		return Value{}, fmt.Errorf("%s: vector operands must be in scope and have one type of 32- or 64-bit lanes: %w", floatOperationName(operation), ErrInvalidFunction)
	}
	ins := instruction{Op: operation, Type: t, Bits: t.LaneBits, A: values[0].id}
	if !unary {
		ins.B = values[1].id
	}
	return b.append(ins), nil
}
