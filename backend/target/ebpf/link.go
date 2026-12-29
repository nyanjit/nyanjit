package ebpf

import (
	"fmt"
	"strings"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// LinkFunction is one lowered function of a program.
type LinkFunction struct {
	Name        string
	Code        []byte // a Unit's bytes
	Relocations []machine.Relocation
	StackBytes  int // its frame: the unit's abi.Report.StackBytes()
}

// Function is where a function of a linked program starts and the stack
// it needs, as rbpf-style runners take them.
type Function struct {
	Name       string
	Start      int // instruction index
	StackBytes int
}

// Program is a linked program.
type Program struct {
	Code      []byte // little-endian instructions
	Functions []Function
}

// softfloatPrefix begins the names of the software floating-point
// functions that lowering calls for floating-point operations; Link adds
// the ones a program calls after its own functions.
const softfloatPrefix = "__nyanjit_softfloat_"

// linkBase is where Link places the program for machine.LinkRelocationsAt:
// any nonzero multiple of 8, since a call's immediate is relative.
const linkBase = 8

// Link places functions in order, the first being the entry, resolves the
// calls between them, and patches other symbols from bindings, as
// machine.LinkRelocations does. A call to a name outside the set, an
// unbound symbol, or a call out of range is an error wrapping
// backend.ErrInvalidFunction or backend.ErrBackendLimit.
func Link(functions []LinkFunction, bindings map[string]uint64) (*Program, error) {
	if len(functions) == 0 {
		return nil, fmt.Errorf("ebpf: link of no functions: %w", backend.ErrInvalidFunction)
	}
	placed := make(map[string]int, len(functions))
	var code []byte
	var relocations []machine.Relocation
	program := &Program{}
	place := func(f LinkFunction) error {
		if f.Name == "" || len(f.Code)%8 != 0 || f.StackBytes < 0 || f.StackBytes > maxFrame {
			return fmt.Errorf("ebpf: function %q: %w", f.Name, backend.ErrInvalidFunction)
		}
		if _, ok := placed[f.Name]; ok {
			return fmt.Errorf("ebpf: function %q placed twice: %w", f.Name, backend.ErrInvalidFunction)
		}
		if _, ok := bindings[f.Name]; ok {
			return fmt.Errorf("ebpf: function %q is also bound: %w", f.Name, backend.ErrInvalidFunction)
		}
		placed[f.Name] = len(code)
		program.Functions = append(program.Functions, Function{Name: f.Name, Start: len(code) / 8, StackBytes: f.StackBytes})
		for _, r := range f.Relocations {
			if r.Offset < 0 || r.Offset >= len(f.Code) {
				return fmt.Errorf("ebpf: function %q: relocation outside its code: %w", f.Name, backend.ErrInvalidFunction)
			}
			r.Offset += len(code)
			relocations = append(relocations, r)
		}
		code = append(code, f.Code...)
		return nil
	}
	for _, f := range functions {
		if strings.HasPrefix(f.Name, softfloatPrefix) {
			return nil, fmt.Errorf("ebpf: function name %q is reserved: %w", f.Name, backend.ErrInvalidFunction)
		}
		if err := place(f); err != nil {
			return nil, err
		}
	}
	// The software floating-point functions are leaves without
	// relocations, so one pass over the program's own calls adds them all.
	for i := 0; i < len(relocations); i++ {
		r := relocations[i]
		if r.Encoding != machine.RelocEBPFCall {
			continue
		}
		if _, ok := placed[r.Symbol]; ok {
			continue
		}
		f, ok := softfloatFunction(r.Symbol)
		if !ok {
			return nil, fmt.Errorf("ebpf: call to %q, which is not a function of the program: %w", r.Symbol, backend.ErrInvalidFunction)
		}
		if err := place(f); err != nil {
			return nil, err
		}
	}
	// A call's immediate counts 32 bits of instructions.
	if uint64(len(code)/8) >= 1<<31 {
		return nil, fmt.Errorf("ebpf: program of %d instructions: %w", len(code)/8, backend.ErrBackendLimit)
	}
	symbols := make(map[string]uint64, len(placed)+len(bindings))
	for name, value := range bindings {
		symbols[name] = value
	}
	for _, r := range relocations {
		if r.Encoding == machine.RelocEBPFCall {
			// Only the called functions: like machine.LinkRelocations,
			// LinkRelocationsAt refuses a binding nothing uses.
			symbols[r.Symbol] = linkBase + uint64(placed[r.Symbol])
			continue
		}
		if r.Encoding != machine.RelocEBPFImm64 {
			return nil, fmt.Errorf("ebpf: relocation %v of %q: %w", r.Encoding, r.Symbol, backend.ErrInvalidFunction)
		}
		if _, ok := placed[r.Symbol]; ok {
			// A function's address as a value means nothing to a VM.
			return nil, fmt.Errorf("ebpf: the address of function %q: %w", r.Symbol, backend.ErrInvalidFunction)
		}
	}
	linked, err := machine.LinkRelocationsAt(code, relocations, symbols, linkBase)
	if err != nil {
		return nil, fmt.Errorf("ebpf: %w: %w", err, backend.ErrInvalidFunction)
	}
	program.Code = linked
	return program, nil
}
