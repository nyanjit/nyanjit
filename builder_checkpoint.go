package nyanjit

// Checkpoint fills the resume record at native-width address record with
// key and returns 0; a later Resume of the record with the same key returns
// from it a second time with the Resume's value. key must not be a
// compile-time constant. See builder.Builder.Checkpoint and docs/ir.md.
func (b *Builder) Checkpoint(record, key Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.Checkpoint(record, key))
}

// CheckpointStart fills the resume record at record so that a Resume of it
// with the same key enters the C function entry on a fresh stack below
// stackTop, with the Resume's value as its one argument; see
// builder.Builder.CheckpointStart.
func (b *Builder) CheckpointStart(record, stackTop, entry, key Value) {
	if b.ready() {
		b.okDo(b.inner.CheckpointStart(record, stackTop, entry, key))
	}
}

// Resume ends the current block by resuming the resume record at record
// with value; it never falls through. See builder.Builder.Resume.
func (b *Builder) Resume(record, value, key Value) {
	if b.ready() {
		b.okDo(b.inner.Resume(record, value, key))
	}
}
