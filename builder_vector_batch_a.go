package nyanjit

import "github.com/moriyoshi/nyanjit/ir"

// Reinterpret returns vector v as type t, a vector of the same total width:
// the same bytes, in memory lane order.
func (b *Builder) Reinterpret(t ir.Type, v Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.Reinterpret(t, v))
}

// FMin returns the IEEE 754-2019 minimum of binary32 or binary64 x and y,
// scalars or float-lane vectors of one type: a NaN when either is a NaN,
// and -0 below +0.
func (b *Builder) FMin(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.FMin(x, y))
}

// FMax returns the IEEE 754-2019 maximum of x and y, as FMin does the
// minimum.
func (b *Builder) FMax(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.FMax(x, y))
}

// VFCompare compares matching float-lane vectors lane by lane with an IEEE
// 754 condition.
func (b *Builder) VFCompare(x Value, condition ir.FloatCondition, y Value) VMask {
	value := takeValue(b, func() (Value, error) {
		m, err := b.inner.VFCompare(x, condition, y)
		return m.Value(), err
	})
	return value.Mask()
}

// MaskVector returns mask m as vector type t of its lane count: a lane of
// all ones where m is true, else zero.
func (b *Builder) MaskVector(t ir.Type, m VMask) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.MaskVector(t, m))
}

// SelectLanes returns, lane by lane, ifTrue where m is true and ifFalse
// elsewhere; both are vectors of one type with m's lane count.
func (b *Builder) SelectLanes(m VMask, ifTrue, ifFalse Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.SelectLanes(m, ifTrue, ifFalse))
}

// NarrowLanesSigned narrows vectors x and y of one type with 16-, 32- or
// 64-bit lanes to one vector of twice the lanes at half the width: x's
// lanes, then y's, each saturated to the signed range.
func (b *Builder) NarrowLanesSigned(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.NarrowLanesSigned(x, y))
}

// NarrowLanesUnsigned narrows as NarrowLanesSigned does, reading each lane
// as signed and saturating it to the unsigned range.
func (b *Builder) NarrowLanesUnsigned(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.NarrowLanesUnsigned(x, y))
}

// WidenHalfLanes zero-extends the low half of v's lanes, or the high half,
// to twice their width: a vector of half the lane count. v's lanes must be
// 8, 16 or 32 bits wide.
func (b *Builder) WidenHalfLanes(v Value, high bool) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.WidenHalfLanes(v, high))
}

// WidenHalfLanesSigned sign-extends half of v's lanes, as WidenHalfLanes
// zero-extends them.
func (b *Builder) WidenHalfLanesSigned(v Value, high bool) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.WidenHalfLanesSigned(v, high))
}

// MinSigned returns the signed minimum of same-width integers x and y,
// scalars or lane-wise vectors of one type.
func (b *Builder) MinSigned(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.MinSigned(x, y))
}

// MinUnsigned returns the unsigned minimum of x and y, as MinSigned does.
func (b *Builder) MinUnsigned(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.MinUnsigned(x, y))
}

// MaxSigned returns the signed maximum of x and y, as MinSigned does.
func (b *Builder) MaxSigned(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.MaxSigned(x, y))
}

// MaxUnsigned returns the unsigned maximum of x and y, as MinSigned does.
func (b *Builder) MaxUnsigned(x, y Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.MaxUnsigned(x, y))
}
