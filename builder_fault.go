package nyanjit

// OnFault ends the open block at its last operation, which must be a load,
// a store or an atomic operation other than a fence, as an ir.TermAccess: the code after the call continues in a new
// block when the access completes, and handler receives control when it
// faults and the program's signal handler resumes the function at the
// access's fault target (compile.Unit.FaultTable). See
// builder.Builder.OnFault and docs/fault-tables.md.
func (b *Builder) OnFault(handler Label) {
	if b.ready() {
		b.okDo(b.inner.OnFault(handler))
	}
}

// FaultAddress returns the fault address (ir.OpFaultAddress), a native
// value. It must be the first operation after Bind of a label that only
// OnFault edges reach. See builder.Builder.FaultAddress.
func (b *Builder) FaultAddress() Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.FaultAddress())
}
