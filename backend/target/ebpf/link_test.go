package ebpf

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// linkFunction assembles body into a LinkFunction named name.
func linkFunction(t *testing.T, name string, stack int, body func(a *ByteAssembler)) LinkFunction {
	t.Helper()
	a := NewByteAssembler(abi.StackPlatform, 0)
	body(a)
	if err := a.Err(); err != nil {
		t.Fatal(err)
	}
	return LinkFunction{Name: name, Code: append([]byte(nil), a.Bytes()...), Relocations: append([]machine.Relocation(nil), a.Relocations()...), StackBytes: stack}
}

// TestLink links an entry, a callee placed after it and a symbol from
// bindings, and runs the program.
func TestLink(t *testing.T) {
	entry := linkFunction(t, "entry", 16, func(a *ByteAssembler) {
		a.Move(r6, r1)
		a.CallSymbol("double")
		a.Symbol(r1, "k")
		a.Binary(op.OpAdd, 64, r0, r0, r1)
		a.Binary(op.OpAdd, 64, r0, r0, r6)
		a.Ret()
	})
	double := linkFunction(t, "double", 0, func(a *ByteAssembler) {
		a.Binary(op.OpAdd, 64, r1, r1, r1)
		a.Move(r0, r1)
		a.Ret()
	})
	p, err := Link([]LinkFunction{entry, double}, map[string]uint64{"k": 0x1000})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Functions) != 2 || p.Functions[0] != (Function{"entry", 0, 16}) || p.Functions[1].Name != "double" || p.Functions[1].Start != len(entry.Code)/8 {
		t.Fatalf("functions %+v", p.Functions)
	}
	got, err := runVM(p.Code, 0, [5]uint64{21}, nil, 1000)
	if err != nil || got != 21*2+0x1000+21 {
		t.Fatalf("got %#x (%v)", got, err)
	}
}

// TestLinkRefusals checks Link's errors.
func TestLinkRefusals(t *testing.T) {
	ret := func(name string) LinkFunction {
		return linkFunction(t, name, 0, func(a *ByteAssembler) { a.Ret() })
	}
	call := func(name, callee string) LinkFunction {
		return linkFunction(t, name, 0, func(a *ByteAssembler) { a.CallSymbol(callee); a.Ret() })
	}
	value := func(name, symbol string) LinkFunction {
		return linkFunction(t, name, 0, func(a *ByteAssembler) { a.Symbol(r0, symbol); a.Ret() })
	}
	cases := []struct {
		name      string
		functions []LinkFunction
		bindings  map[string]uint64
	}{
		{"none", nil, nil},
		{"unknown-call", []LinkFunction{call("entry", "missing")}, nil},
		{"unknown-softfloat", []LinkFunction{call("entry", softfloatPrefix+"nonesuch")}, nil},
		{"twice", []LinkFunction{ret("f"), ret("f")}, nil},
		{"reserved", []LinkFunction{ret(softfloatPrefix + "add64")}, nil},
		{"bound-function", []LinkFunction{ret("f")}, map[string]uint64{"f": 8}},
		{"unbound", []LinkFunction{value("entry", "k")}, nil},
		{"function-address", []LinkFunction{value("entry", "g"), ret("g")}, nil},
		{"frame", []LinkFunction{{Name: "f", Code: ret("f").Code, StackBytes: 520}}, nil},
		{"misaligned", []LinkFunction{{Name: "f", Code: []byte{0x95, 0, 0, 0}}}, nil},
	}
	for _, c := range cases {
		if _, err := Link(c.functions, c.bindings); !errors.Is(err, backend.ErrInvalidFunction) {
			t.Errorf("%s: got %v, want ErrInvalidFunction", c.name, err)
		}
	}
}
