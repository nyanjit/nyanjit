package compile

import (
	"bytes"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/ir"
)

// TestWasmMathTable checks that backend/target/wasm's copy of the math
// functions' table, the data segment of ir.MathPi4Symbol, is the
// compiler's (mathPi4Bytes), in a module and in an object.
func TestWasmMathTable(t *testing.T) {
	a := targetwasm.NewByteAssembler()
	a.Symbol(targetwasm.I32Const, machine.RelocWasmMemoryAddress, ir.MathPi4Symbol)
	a.Op(targetwasm.End)
	if err := a.Err(); err != nil {
		t.Fatal(err)
	}
	m := &targetwasm.Module{Pages: 1, ReservedAt: 1024, ReservedBytes: 4096}
	f := targetwasm.Function{Name: "table", Signature: abi.Signature{Results: []abi.Word{{Bits: 32}}}, Code: a.Bytes(), Relocations: a.Relocations()}
	if _, err := m.Add(f); err != nil {
		t.Fatal(err)
	}
	for name, encode := range map[string]func() ([]byte, error){"module": m.Encode, "object": m.Object} {
		code, err := encode()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(code, mathPi4Bytes) {
			t.Errorf("the %s does not hold the compiler's table of 4/pi", name)
		}
	}
}
