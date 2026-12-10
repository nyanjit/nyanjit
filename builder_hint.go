package nyanjit

import "github.com/nyanjit/nyanjit/ir"

// Hint emits the processor hint kind (ir.HintSpinPause or ir.HintNop) at this
// point; see builder.Builder.Hint. A spin-wait loop gives one
// ir.HintSpinPause per poll, before loading the polled word again.
func (b *Builder) Hint(kind ir.HintKind) {
	if b.ready() {
		b.okDo(b.inner.Hint(kind))
	}
}
