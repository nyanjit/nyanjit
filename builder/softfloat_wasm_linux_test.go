package builder

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// wasmSoftfloatFile holds the recipes WebAssembly calls, lowered for it,
// which wasm.Module.Add brings into the modules that call them.
const wasmSoftfloatFile = "../backend/target/wasm/softfloat_functions.bin"

// wasmSoftFuncs are the recipes WebAssembly calls: fused multiply-add at
// both formats, which Wasm 2.0 has no instruction for. Every other
// floating-point operation is an instruction.
func wasmSoftFuncs() []softFunc {
	return []softFunc{{op: softFMA, from: 32}, {op: softFMA, from: 64}}
}

// wasmSoftfloatFunctions lowers wasmSoftFuncs for WebAssembly in
// softfloat_functions.bin's format (backend/target/wasm/softfloat.go).
func wasmSoftfloatFunctions(t *testing.T) []byte {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal}
	var out bytes.Buffer
	functions := wasmSoftFuncs()
	binary.Write(&out, binary.LittleEndian, uint32(len(functions)))
	for _, sf := range functions {
		p, err := softfloatRecipe(t, sf).Finish()
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatalf("%v: %v", sf, err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		if len(tpl.Relocations()) != 0 {
			t.Fatalf("%v: a softfloat function has relocations: %v", sf, tpl.Relocations())
		}
		code, err := tpl.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		name := ebpfSoftfloatName(sf)
		binary.Write(&out, binary.LittleEndian, uint16(len(name)))
		out.WriteString(name)
		sig := tpl.Report().Signature()
		for _, words := range [][]abi.Word{sig.Params, sig.Results} {
			out.WriteByte(byte(len(words)))
			for _, w := range words {
				if w.Kind == abi.WordFloat || w.Bits != 64 {
					t.Fatalf("%v: word %v is not a 64-bit integer", sf, w)
				}
				out.WriteByte(0x7e) // i64
			}
		}
		binary.Write(&out, binary.LittleEndian, uint32(len(code)))
		out.Write(code)
	}
	return out.Bytes()
}

// TestWasmSoftfloatFunctions checks that softfloat_functions.bin holds the
// recipes as NyanJIT lowers them for WebAssembly today; -update rewrites
// it. compile's TestWasmFMA runs them against irinterp.
func TestWasmSoftfloatFunctions(t *testing.T) {
	want := wasmSoftfloatFunctions(t)
	if *updateEBPFSoftfloat {
		if err := os.WriteFile(wasmSoftfloatFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d bytes", len(want))
		return
	}
	got, err := os.ReadFile(wasmSoftfloatFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: go test ./builder -run TestWasmSoftfloatFunctions -update", wasmSoftfloatFile)
	}
}
