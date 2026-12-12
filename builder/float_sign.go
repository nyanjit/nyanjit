package builder

// FNeg flips the sign bit of a 32- or 64-bit float bit pattern (IEEE negate:
// exact, NaN payload kept).
func (b *Builder) FNeg(x Value) (Value, error) {
	return b.floatMath("Neg", x)
}

// FAbs clears the sign bit (IEEE abs).
func (b *Builder) FAbs(x Value) (Value, error) {
	return b.floatMath("Abs", x)
}

// FCopySign returns x with y's sign bit; x and y have the same width.
func (b *Builder) FCopySign(x, y Value) (Value, error) {
	return b.floatMath("CopySign", x, y)
}
