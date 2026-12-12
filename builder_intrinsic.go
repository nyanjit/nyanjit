package nyanjit

import "github.com/nyanjit/nyanjit/backend/intrinsic"

// Intrinsic applies a pure inline operation. The target selects its implementation.
func (b *Builder) Intrinsic(id intrinsic.ID, args ...Value) Value {
	if !b.ready() {
		return Value{}
	}
	return b.okValue(b.inner.Intrinsic(id, args...))
}

// VZeroUpper clears the upper lanes of amd64 vector registers, preserving XMM values.
// Requires AVX.
func (b *Builder) VZeroUpper() {
	if b.ready() {
		b.okDo(b.inner.VZeroUpper())
	}
}

// VZeroAll clears amd64 vector registers, spilling live values as needed.
// Requires AVX.
func (b *Builder) VZeroAll() {
	if b.ready() {
		b.okDo(b.inner.VZeroAll())
	}
}
