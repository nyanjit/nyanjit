package execution

import (
	"bytes"
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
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

// TestTemplateBytesWasm checks that Bytes leaves a WebAssembly relocation's
// padded field for the module writer, needing no binding for it, and still
// links the template's other relocations.
func TestTemplateBytesWasm(t *testing.T) {
	code := []byte{0x10, 0x80, 0x80, 0x80, 0x80, 0x00, 0x0b}
	relocations := []machine.Relocation{{Symbol: "f", Offset: 1, Encoding: machine.RelocWasmFunctionIndex}}
	template := NewTemplate(code, nil, relocations, CodeOptions{External: true}, goregister.Frame{})
	got, err := template.Bytes(nil)
	if err != nil || !bytes.Equal(got, code) {
		t.Fatalf("Bytes: %x, %v; want %x", got, err, code)
	}
	if r := template.Relocations(); len(r) != 1 || r[0] != relocations[0] {
		t.Errorf("Relocations: %+v", r)
	}
	if _, err := template.LinkAt(nil, 0x1000); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Errorf("LinkAt: %v, want ErrInvalidFunction", err)
	}
}
