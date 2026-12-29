package machine

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
)

// TestLinkRefusesWasm checks that the WebAssembly relocations, which name
// module index spaces, are refused rather than patched or left unbound.
func TestLinkRefusesWasm(t *testing.T) {
	code := []byte{0x10, 0x80, 0x80, 0x80, 0x80, 0x00}
	for _, encoding := range []RelocationEncoding{RelocWasmFunctionIndex, RelocWasmTableIndex, RelocWasmTypeIndex, RelocWasmGlobalIndex, RelocWasmMemoryAddress} {
		relocations := []Relocation{{Symbol: "f", Offset: 1, Encoding: encoding}}
		for name, bindings := range map[string]map[string]uint64{"bound": {"f": 1}, "unbound": nil} {
			if _, err := LinkRelocations(code, relocations, bindings); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Errorf("%d, %s: LinkRelocations: %v", encoding, name, err)
			}
			if _, err := LinkRelocationsAt(code, relocations, bindings, 0x1000); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Errorf("%d, %s: LinkRelocationsAt: %v", encoding, name, err)
			}
		}
	}
	if RelocWasmFunctionIndex != RelocEBPFImm64+1 || RelocWasmMemoryAddress != RelocEBPFImm64+5 {
		t.Error("the WebAssembly relocations do not follow RelocEBPFImm64")
	}
}
