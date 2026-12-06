package nyanjit

// ReturnAddress returns the native-width address the function returns to;
// see builder.Builder.ReturnAddress and docs/ir.md.
func (b *Builder) ReturnAddress() Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.ReturnAddress())
}

// FrameAddress returns the function's canonical frame address (DWARF's
// CFA), the stack pointer at its call site just before the call; it lowers
// only in C-ABI functions of ContextForeign or ContextExternal with a
// platform stack. See builder.Builder.FrameAddress and docs/ir.md.
func (b *Builder) FrameAddress() Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.FrameAddress())
}
