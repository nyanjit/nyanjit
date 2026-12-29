package machine

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
)

// ebpfCallSite is a call to a function of the program (opcode 0x85, src 1)
// with a zero imm, followed by an lddw of r1 (opcode 0x18, two slots).
func ebpfCallSite() []byte {
	code := make([]byte, 24)
	code[0], code[1] = 0x85, 1<<4
	code[8], code[9] = 0x18, 1
	return code
}

func TestLinkEBPF(t *testing.T) {
	rels := []Relocation{
		{Symbol: "f", Offset: 0, Encoding: RelocEBPFCall},
		{Symbol: "k", Offset: 8, Encoding: RelocEBPFImm64},
	}
	bindings := map[string]uint64{"f": 0x1000 + 8 + 5*8, "k": 0x1122334455667788}
	linked, err := LinkRelocationsAt(ebpfCallSite(), rels, bindings, 0x1000)
	if err != nil {
		t.Fatal(err)
	}
	if imm := int32(binary.LittleEndian.Uint32(linked[4:])); imm != 5 {
		t.Fatalf("call imm %d, want 5", imm)
	}
	if lo, hi := binary.LittleEndian.Uint32(linked[12:]), binary.LittleEndian.Uint32(linked[20:]); lo != 0x55667788 || hi != 0x11223344 {
		t.Fatalf("lddw imm %#x %#x", lo, hi)
	}

	// Backwards: a target before the call.
	bindings["f"] = 0x1000 - 16
	if linked, err = LinkRelocationsAt(ebpfCallSite(), rels, bindings, 0x1000); err != nil {
		t.Fatal(err)
	}
	if imm := int32(binary.LittleEndian.Uint32(linked[4:])); imm != -3 {
		t.Fatalf("backward call imm %d, want -3", imm)
	}

	// Without a base the call keeps its zero imm for an object writer; the
	// lddw is patched.
	if linked, err = LinkRelocations(ebpfCallSite(), rels, bindings); err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint32(linked[4:]) != 0 || binary.LittleEndian.Uint32(linked[12:]) != 0x55667788 {
		t.Fatalf("unbased link %x", linked)
	}

	for name, bad := range map[string]func(code []byte, rels []Relocation, b map[string]uint64){
		"misaligned target": func(_ []byte, _ []Relocation, b map[string]uint64) { b["f"] = 0x1000 + 12 },
		"not a pseudo call": func(code []byte, _ []Relocation, _ map[string]uint64) { code[1] = 0 },
		"patched call":      func(code []byte, _ []Relocation, _ map[string]uint64) { code[4] = 1 },
		"not an lddw":       func(code []byte, _ []Relocation, _ map[string]uint64) { code[8] = 0x61 },
		"odd offset":        func(_ []byte, rels []Relocation, _ map[string]uint64) { rels[1].Offset = 4 },
	} {
		code := ebpfCallSite()
		r := append([]Relocation(nil), rels...)
		b := map[string]uint64{"f": 0x1000 + 16, "k": 1}
		bad(code, r, b)
		if _, err := LinkRelocationsAt(code, r, b, 0x1000); !errors.Is(err, backend.ErrInvalidFunction) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
