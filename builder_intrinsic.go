package nyanjit

import "github.com/nyanjit/nyanjit/backend/intrinsic"

// Intrinsic applies a pure inline operation. The target selects its implementation.
func (b *Builder) Intrinsic(id intrinsic.ID, args ...Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.Intrinsic(id, args...))
}
