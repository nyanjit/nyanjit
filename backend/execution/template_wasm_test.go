package execution

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestTemplateRefusesWasm checks that a template with a WebAssembly
// relocation does not bind: only a module writer resolves one.
func TestTemplateRefusesWasm(t *testing.T) {
	code := []byte{0x10, 0x80, 0x80, 0x80, 0x80, 0x00}
	for _, encoding := range []machine.RelocationEncoding{machine.RelocWasmFunctionIndex, machine.RelocWasmTableIndex,
		machine.RelocWasmTypeIndex, machine.RelocWasmGlobalIndex, machine.RelocWasmMemoryAddress} {
		template := NewTemplate(code, nil, []machine.Relocation{{Symbol: "f", Offset: 1, Encoding: encoding}}, CodeOptions{}, goregister.Frame{})
		if _, err := template.Bind(Symbols{"f": 0x1000}); !errors.Is(err, ErrInvalidCodeOptions) {
			t.Errorf("%d: Bind: %v", encoding, err)
		}
	}
}
