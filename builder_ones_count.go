package nyanjit

// OnesCount counts set bits, returning zero for zero.
func (b *Builder) OnesCount(v Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.OnesCount(v))
}
