package execution

import (
	"crypto/rand"
	"fmt"
	"runtime"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// Member is one function of a BindGroup.
type Member struct {
	// Name is the symbol by which every member, this one included, calls it.
	Name     string
	Template *Template
}

// groupAlignment is the members' alignment in a BindGroup mapping, and the
// least bytes each takes: the linker's MINFUNC, which goregister requires.
const groupAlignment = 16

// BindGroup links the members' templates into one executable mapping, in
// order, as a linker places the functions of one object. Each member's symbols
// resolve first to the members' entries by Name, then to bindings, so members
// may call each other and themselves with CallGo. Every member must be a
// ContextGoManaged template for this process; the group registers with the Go
// runtime as one module. It returns one Code per member, in member order, or
// Bind's errors and no Code.
func BindGroup(members []Member, bindings Symbols) ([]*Code, error) {
	if len(members) == 0 {
		return nil, backend.ErrInvalidFunction
	}
	offsets := make([]int, len(members)+1)
	names := make(map[string]bool, len(members))
	harden := false
	for i, member := range members {
		t := member.Template
		if t == nil || member.Name == "" || names[member.Name] {
			return nil, backend.ErrInvalidFunction
		}
		names[member.Name] = true
		if t.options.External {
			return nil, ErrExternalCallOnly
		}
		if !t.split() || len(t.code) == 0 {
			return nil, groupMemberError(i, member.Name, t)
		}
		harden = harden || t.options.Harden
		size := (len(t.code) + groupAlignment - 1) &^ (groupAlignment - 1)
		offsets[i+1] = offsets[i] + size
	}
	length := offsets[len(members)]
	// The members' bytes are linked once the mapping's address is known;
	// until then the image holds traps, also in the padding between them.
	body := make([]byte, length)
	fillTraps(body)
	image, start, err := mappingBody(body, harden, true, rand.Reader)
	if err != nil {
		return nil, err
	}
	mem, err := reserveCode(len(image))
	if err != nil {
		return nil, err
	}
	base := Entry(mem) + uintptr(start)
	symbols := make(Symbols, len(bindings)+len(members))
	for name, value := range bindings {
		symbols[name] = value
	}
	// The members share one share, which each member holds, so that it
	// ends with the last of them (go_target.go).
	share := newSplitShare(len(members))
	entries := make(map[uintptr]splitEntry, len(members))
	for i, member := range members {
		symbols[member.Name] = uint64(base + uintptr(offsets[i]))
	}
	used := make(map[string]bool, len(symbols))
	mappings := make([]mapping, 0, len(members))
	fail := func(err error) ([]*Code, error) {
		for i := range mappings {
			mappings[i].cancel()
		}
		_ = unmapCode(mem)
		return nil, err
	}
	registered := func([]byte) (bool, error) { return false, ErrInvalidCodeOptions }
	// Every member is linked before any is prepared: its linked options
	// give its entry signature, which the others' calls are checked with.
	type memberLink struct {
		code    []byte
		options CodeOptions
		local   []machine.Relocation
	}
	links := make([]memberLink, len(members))
	for i, member := range members {
		t := member.Template
		code, options, _, local, err := t.link(t.symbolsFrom(symbols, used))
		if err != nil {
			return fail(err)
		}
		links[i] = memberLink{code, options, local}
		if options.ABI == abi.Go {
			entries[base+uintptr(offsets[i])] = splitEntry{share: share, signature: entrySignature(options), goABI: true}
		}
	}
	for i := range members {
		code, options, local := links[i].code, links[i].options, links[i].local
		// The group places its members; each starts at its offset.
		options.Harden = false
		m, err := prepareCode(code, options, registered, local, true, entries)
		if err != nil {
			return fail(bindError(err))
		}
		mappings = append(mappings, m)
	}
	// As BindAll: a binding that no member names is an error.
	for name := range bindings {
		if !used[name] && !names[name] {
			return fail(backend.ErrInvalidFunction)
		}
	}
	copy(mem, image)
	for i := range mappings {
		m := &mappings[i]
		at := start + offsets[i]
		slot := mem[at : at+m.size : at+m.size]
		if err := writeCode(slot, m.image[m.offset:m.offset+m.size], m.relocate); err != nil {
			return fail(err)
		}
	}
	if err := makeExecutable(mem, len(image)); err != nil {
		return fail(err)
	}
	frames := make([]goregister.Frame, len(members))
	for i, member := range members {
		frames[i] = member.Template.frame
		frames[i].Offset = offsets[i]
		frames[i].CodeBytes = offsets[i+1] - offsets[i]
	}
	linked, err := goregister.Register(mem[start:start+length], frames)
	if err == nil && !linked {
		err = ErrInvalidCodeOptions
	}
	if err != nil {
		for i := range mappings {
			mappings[i].cancel()
		}
		if !linked {
			_ = unmapCode(mem)
		}
		return nil, bindError(err)
	}
	codes := make([]*Code, len(members))
	for i := range mappings {
		m := &mappings[i]
		at := start + offsets[i]
		codes[i] = &Code{mem: mem, entry: Entry(mem[at:]), options: m.options, floats: m.floats, result: resultExtensionOf(m.options), fixed: fixedPlanOf(m.options, m.floats), multi: multiPlanOf(m.options), args386: go386ArgOffsets(m.options), owner: m.owner, retained: m.retained}
		m.publish(codes[i], share)
	}
	return codes, nil
}

// groupMemberError says why member i, named name, cannot join a BindGroup,
// wrapping ErrInvalidCodeOptions: its template has no code, is not
// ContextGoManaged, or has no split prologue, which this build gives
// Go-managed functions only on Go 1.26 and 1.27 without the nyanjit_no_split_prologue
// tag.
func groupMemberError(i int, name string, t *Template) error {
	var reason string
	switch {
	case len(t.code) == 0:
		reason = "has no code"
	case !t.options.GoManaged:
		reason = "is not a ContextGoManaged template"
	case !splitPrologues:
		reason = fmt.Sprintf("has no split prologue: this build gives Go-managed functions none (they need Go 1.26 or 1.27 and no nyanjit_no_split_prologue build tag; this is %s)", runtime.Version())
	default:
		reason = "has no split prologue"
	}
	return fmt.Errorf("BindGroup member %d (%q) %s: %w", i, name, reason, ErrInvalidCodeOptions)
}
