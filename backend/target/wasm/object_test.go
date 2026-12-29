package wasm

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// linker finds wasm-ld, or Rust's rust-lld with -flavor wasm when LLVM's is
// not installed. It skips the test without either.
func linker(t *testing.T) []string {
	if path, err := exec.LookPath("wasm-ld"); err == nil {
		return []string{path}
	}
	var patterns []string
	if sysroot, err := exec.Command("rustc", "--print", "sysroot").Output(); err == nil {
		patterns = append(patterns, filepath.Join(strings.TrimSpace(string(sysroot)), "lib/rustlib/*/bin/rust-lld"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		patterns = append(patterns, filepath.Join(home, ".rustup/toolchains/*/lib/rustlib/*/bin/rust-lld"))
	}
	for _, pattern := range patterns {
		if m, _ := filepath.Glob(pattern); len(m) != 0 {
			return []string{m[0], "-flavor", "wasm"}
		}
	}
	t.Skip("no wasm-ld")
	return nil
}

// TestObject links two relocatable objects that call each other, one of
// them through the table and the other with the shadow stack, and runs the
// result under node.
func TestObject(t *testing.T) {
	unary := sig([]abi.Word{w64}, w64)

	// a.o: run(x) = g(x) + 1 + h(x), h through the table; h(x) = x + 3.
	a := &Module{}
	if err := a.Declare("g", unary); err != nil {
		t.Fatal(err)
	}
	add(t, a, "run", unary, nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.Symbol(Call, machine.RelocWasmFunctionIndex, "g")
		a.I64Const(1)
		a.Op(I64Add)
		a.Index(LocalGet, 0)
		a.Symbol(I32Const, machine.RelocWasmTableIndex, "h")
		a.Symbol(CallIndirect, machine.RelocWasmTypeIndex, "type:i64->i64")
		a.Op(I64Add)
	})
	add(t, a, "h", unary, nil, func(a *ByteAssembler) {
		a.Index(LocalGet, 0)
		a.I64Const(3)
		a.Op(I64Add)
	})

	// b.o: g(x) = 2 * h(x), with h's result kept in a shadow stack frame.
	b := &Module{}
	if err := b.Declare("h", unary); err != nil {
		t.Fatal(err)
	}
	add(t, b, "g", unary, []Local{{Count: 1, Type: I32}}, func(a *ByteAssembler) {
		a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, stackPointer)
		a.I32Const(16)
		a.Op(I32Sub)
		a.Index(LocalTee, 1)
		a.Symbol(GlobalSet, machine.RelocWasmGlobalIndex, stackPointer)
		a.Index(LocalGet, 1)
		a.Index(LocalGet, 0)
		a.Symbol(Call, machine.RelocWasmFunctionIndex, "h")
		a.Memory(I64Store, 3, 0)
		a.Index(LocalGet, 1)
		a.Memory(I64Load, 3, 0)
		a.I64Const(2)
		a.Op(I64Mul)
		a.Index(LocalGet, 1)
		a.I32Const(16)
		a.Op(I32Add)
		a.Symbol(GlobalSet, machine.RelocWasmGlobalIndex, stackPointer)
	})

	dir := t.TempDir()
	var objects [][]byte
	for name, m := range map[string]*Module{"a.o": a, "b.o": b} {
		code, err := m.Object()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), code, 0o600); err != nil {
			t.Fatal(err)
		}
		objects = append(objects, code)
	}
	ld := linker(t)
	t.Logf("linking with %v", ld)
	out := filepath.Join(dir, "out.wasm")
	args := append(ld[1:], "--no-entry", "--export=run", "--export=g", "--export-memory", "-o", out,
		filepath.Join(dir, "a.o"), filepath.Join(dir, "b.o"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if output, err := exec.CommandContext(ctx, ld[0], args...).CombinedOutput(); err != nil || len(output) != 0 {
		t.Fatalf("wasm-ld: %v\n%s", err, output)
	}
	linked, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	modules := append(objects, linked)
	valid, errs, replies := nodeRun(t, modules, []nodeCase{
		{Module: 2, Func: "run", Args: []nodeArg{i64("10")}},
		{Module: 2, Func: "g", Args: []nodeArg{i64("5")}},
	})
	for i, ok := range valid {
		if !ok {
			t.Errorf("module %d does not validate: %s", i, errs[i])
		}
	}
	// run(10) = 2*13 + 1 + 13; g(5) = 2*8.
	for i, want := range []string{"40", "16"} {
		if r := replies[i]; r.Error != "" || strings.Join(r.Results, ",") != want {
			t.Errorf("case %d: %+v, want %s", i, r, want)
		}
	}
}

// TestObjectErrors checks what an object refuses: a call to a function of
// no module, whose type is unknown, and a global other than the stack
// pointer.
func TestObjectErrors(t *testing.T) {
	m := &Module{}
	add(t, m, "f", sig(nil), nil, func(a *ByteAssembler) {
		a.Symbol(Call, machine.RelocWasmFunctionIndex, "unknown")
	})
	if _, err := m.Object(); err == nil {
		t.Error("Object took a call of unknown type")
	}
	m = &Module{}
	add(t, m, "f", sig(nil), nil, func(a *ByteAssembler) {
		a.Symbol(GlobalGet, machine.RelocWasmGlobalIndex, "__heap_base")
		a.Op(Drop)
	})
	if _, err := m.Object(); err == nil {
		t.Error("Object took an unknown global")
	}
	// A data address is an undefined data symbol.
	m = &Module{}
	add(t, m, "f", sig(nil, w32), nil, func(a *ByteAssembler) {
		a.Symbol(I32Const, machine.RelocWasmMemoryAddress, "table")
	})
	code, err := m.Object()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(code), "reloc.CODE") || !strings.Contains(string(code), "table") {
		t.Error("no relocation of the data symbol")
	}
	nodeValidate(t, code)
}
