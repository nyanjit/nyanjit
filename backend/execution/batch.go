package execution

import (
	"errors"
	"fmt"
	"math"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend"
)

// slotAlignment separates the images that one BindAll packs into shared
// pages. It keeps the 16-byte instruction and literal alignment that every
// image assumes, and gives each function its own cache lines.
const slotAlignment = 64

// sharedRun is a run of pages that one BindAll filled for several Codes.
type sharedRun struct {
	pages []byte
	refs  []int32 // open Codes on each page; guarded by Arena.mu
}

// BindAll binds templates into consecutive slots of one free run of pages
// with a single write-to-execute transition for all of them, and returns
// their Codes in order. Each template is linked as Bind would link it with
// the bindings its relocations and Go call targets name; a binding that no
// template names returns backend.ErrInvalidFunction. Otherwise BindAll
// returns the errors of BindIn, where ErrArenaFull means that no free run
// fits all of the templates. On error no Code is returned and the arena is
// unchanged, with one exception: when registering a Go-managed template fails
// after the Go runtime retained code from the batch, the pages of that code
// stay reserved, as they would after a failed BindIn.
//
// Each Code is closed independently. Neighbouring Codes share the pages at
// their slot boundaries, and a page is made inaccessible and returned to the
// arena when the last Code on it is closed, so closing a Code whose pages all
// remain shared makes no system call. Until then the closed Code's bytes stay
// mapped read-execute: no call can enter them through the closed Code, and
// they are not overwritten, since that would make a page writable while other
// code on it may run. No page is ever writable and executable at once.
//
// An empty templates binds nothing and returns no Codes. A nil Arena returns
// ErrClosed.
func (a *Arena) BindAll(templates []*Template, bindings Symbols) ([]*Code, error) {
	if a == nil {
		return nil, ErrClosed
	}
	if len(templates) == 0 {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closed || a.mem == nil {
			return nil, ErrClosed
		}
		return []*Code{}, nil
	}
	mappings := make([]mapping, len(templates))
	var used map[string]bool
	if len(bindings) != 0 {
		used = make(map[string]bool, len(bindings))
	}
	// Each prepared mapping holds a Finalizers share for its Code.
	cancel := func() {
		for i := range mappings {
			mappings[i].cancel()
		}
	}
	for i, t := range templates {
		var err error
		if mappings[i], err = t.prepare(t.symbolsFrom(bindings, used)); err != nil {
			cancel()
			return nil, err
		}
	}
	if len(used) != len(bindings) {
		cancel()
		return nil, backend.ErrInvalidFunction
	}
	codes, err := a.bindMappings(mappings)
	if err != nil {
		cancel()
	}
	return codes, err
}

// symbolsFrom returns the bindings that t's relocations and Go call targets
// name, and marks those names in used unless it is nil.
func (t *Template) symbolsFrom(bindings Symbols, used map[string]bool) Symbols {
	if t == nil || len(bindings) == 0 {
		return nil
	}
	var symbols Symbols
	pick := func(name string) {
		if value, ok := bindings[name]; ok {
			if symbols == nil {
				symbols = make(Symbols, len(bindings))
			}
			symbols[name] = value
			if used != nil {
				used[name] = true
			}
		}
	}
	for _, r := range t.relocations {
		if !r.NeedsCodeBase() {
			pick(r.Symbol)
		}
	}
	for _, target := range t.options.GoCallTargets {
		if target.Symbol != "" {
			pick(target.Symbol)
		}
	}
	return symbols
}

// Batch queues templates and binds them together. Add links a template and
// keeps the linked image; no page of any Arena is touched until Flush, which
// binds everything queued as Arena.BindAll does: one run of pages, written
// while not executable and made executable once. The queued image is a private
// heap copy, never a writable executable page. A Batch is not safe for
// concurrent use; it holds one Finalizers share per queued template until
// Flush or Discard. The zero Batch is not usable; use NewBatch.
type Batch struct {
	list mappingList
	size int
}

// NewBatch returns an empty Batch. It is not tied to an Arena.
func NewBatch() *Batch {
	return &Batch{list: mappingList{first: batchFirst, shift: batchShift}}
}

// A Batch keeps its first batchFirst mappings in a small chunk and the rest
// in chunks of 1<<batchShift (150 KB). Smaller later chunks make a garbage
// collection that starts while a large batch fills run long, and its write
// barrier slows the Adds in progress.
const (
	batchFirst = 16
	batchShift = 9
)

// Add links t with the entries of bindings that its relocations and Go call
// targets name (names no template uses are ignored, unlike BindAll, which
// rejects a binding no template names), queues it and returns the index of
// its Code in the next Flush result. On error nothing is queued. Add returns the
// errors of Template.Bind that precede mapping: backend.ErrInvalidFunction for
// a nil Template or an unbound Go call target, machine.ErrUnboundSymbol,
// ErrExternalCallOnly, ErrClosed once the template's Finalizers have run, and
// the option errors of NewCode.
func (b *Batch) Add(t *Template, bindings Symbols) (int, error) {
	m, err := t.prepare(t.symbolsFrom(bindings, nil))
	if err != nil {
		return 0, err
	}
	size := (b.size + slotAlignment - 1) &^ (slotAlignment - 1)
	if len(m.image) > math.MaxInt/2-size {
		m.cancel()
		return 0, fmt.Errorf("%d templates: %w", b.list.n+1, ErrArenaFull)
	}
	b.size = size + len(m.image)
	if b.list.n == b.list.capacity() {
		size := 1 << batchShift
		if len(b.list.chunks) == 0 {
			size = batchFirst
		}
		b.list.chunks = append(b.list.chunks, make([]mapping, size))
	}
	*b.list.at(b.list.n) = m
	b.list.n++
	return b.list.n - 1, nil
}

// Len returns the number of queued templates.
func (b *Batch) Len() int { return b.list.n }

// Size returns the bytes the queued images occupy, slot padding included: the
// largest run of pages Flush can need is Size rounded up to whole pages.
func (b *Batch) Size() int { return b.size }

// Flush binds the queued templates into arena and returns their Codes in Add
// order; the batch is then empty and may be reused. It has the errors, sharing
// and release rules of Arena.BindAll: neighbouring Codes share pages, a page is
// returned when its last Code closes, no page is ever writable and executable at
// once, and pages that held Go-managed code are never released. After
// ErrArenaFull the batch is unchanged (flush it into another Arena, or Discard);
// after any other error it is empty and its shares are released. Flush of an
// empty batch returns no Codes and no error; a nil or closed arena returns
// ErrClosed.
func (b *Batch) Flush(arena *Arena) ([]*Code, error) {
	if arena == nil {
		b.Discard()
		return nil, ErrClosed
	}
	if b.list.n == 0 {
		arena.mu.Lock()
		defer arena.mu.Unlock()
		if arena.closed || arena.mem == nil {
			return nil, ErrClosed
		}
		return []*Code{}, nil
	}
	codes, err := arena.bindList(b.list)
	if errors.Is(err, ErrArenaFull) {
		return nil, err
	}
	if err != nil {
		b.cancel()
	}
	b.reset()
	return codes, err
}

// Discard drops the queued templates and releases their Finalizers shares.
func (b *Batch) Discard() {
	b.cancel()
	b.reset()
}

func (b *Batch) cancel() {
	for i := 0; i < b.list.n; i++ {
		b.list.at(i).cancel()
	}
}

// reset empties the batch and keeps its first two chunks for reuse.
func (b *Batch) reset() {
	start := 0
	for i, c := range b.list.chunks {
		if i > 1 {
			// Dropped chunks need no clearing.
			b.list.chunks[i] = nil
			continue
		}
		clear(c[:min(max(b.list.n-start, 0), len(c))])
		start += len(c)
	}
	b.list.chunks = b.list.chunks[:min(len(b.list.chunks), 2)]
	b.list.n = 0
	b.size = 0
}

// mappingList is prepared mappings kept in chunks, so that a Batch grows
// without copying them: a mapping is several hundred bytes. The first chunk
// holds first mappings and each later one 1<<shift.
type mappingList struct {
	chunks [][]mapping
	first  int
	shift  uint
	n      int
}

// listOf views one slice as a mappingList.
func listOf(mappings []mapping) mappingList {
	return mappingList{chunks: [][]mapping{mappings}, first: len(mappings), n: len(mappings)}
}

func (l *mappingList) at(i int) *mapping {
	if i < l.first {
		return &l.chunks[0][i]
	}
	i -= l.first
	return &l.chunks[1+i>>l.shift][i&(1<<l.shift-1)]
}

// capacity returns the mappings the chunks hold.
func (l *mappingList) capacity() int {
	if len(l.chunks) == 0 {
		return 0
	}
	return l.first + (len(l.chunks)-1)<<l.shift
}

// bindMappings places prepared images as BindAll does.
func (a *Arena) bindMappings(mappings []mapping) ([]*Code, error) {
	return a.bindList(listOf(mappings))
}

func (a *Arena) bindList(list mappingList) ([]*Code, error) {
	n := list.n
	offsets := make([]int, n)
	size := 0
	for i := 0; i < n; i++ {
		size = (size + slotAlignment - 1) &^ (slotAlignment - 1)
		image := len(list.at(i).image)
		if image > math.MaxInt/2-size {
			return nil, fmt.Errorf("%d templates: %w", n, ErrArenaFull)
		}
		offsets[i] = size
		size += image
	}
	pages, err := a.take(size, n)
	if err != nil {
		return nil, err
	}
	if err = a.fillRun(pages, size, list, offsets); err != nil {
		_ = a.releasePages(pages, n)
		return nil, err
	}
	run := &sharedRun{pages: pages, refs: make([]int32, len(pages)/a.page)}
	codes := make([]*Code, n)
	for i := range codes {
		m := list.at(i)
		slot := pages[offsets[i] : offsets[i]+len(m.image) : offsets[i]+len(m.image)]
		first, last := run.span(slot, a.page)
		for p := first; p <= last; p++ {
			run.refs[p]++
		}
		codes[i] = m.code(slot, a, run)
	}
	if err = a.registerRun(run, list, codes); err != nil {
		return nil, err
	}
	for i := range codes {
		list.at(i).publish(codes[i], nil)
	}
	return codes, nil
}

// fillRun makes the fresh pages writable, writes and relocates every image
// at its offset, and seals the pages executable. size is the number of bytes
// written.
func (a *Arena) fillRun(pages []byte, size int, list mappingList, offsets []int) error {
	if err := commitPages(pages); err != nil {
		return err
	}
	for i := 0; i < list.n; i++ {
		m := list.at(i)
		end := offsets[i] + len(m.image)
		if err := writeCode(pages[offsets[i]:end:end], m.image, m.relocate); err != nil {
			return err
		}
	}
	return makeExecutable(pages, size)
}

// registerRun registers the Go-managed Codes of a filled run. On failure it
// returns the run's pages to the arena, except those holding code the Go
// runtime already retained.
func (a *Arena) registerRun(run *sharedRun, list mappingList, codes []*Code) error {
	var retained []bool
	var failure error
	for i := range codes {
		m := list.at(i)
		if m.register == nil {
			continue
		}
		linked, err := m.register(m.body(codes[i].mem))
		if linked {
			if retained == nil {
				retained = make([]bool, len(codes))
			}
			retained[i] = true
		}
		if err == nil && !linked {
			err = ErrInvalidCodeOptions
		}
		if err != nil {
			failure = bindError(err)
			break
		}
	}
	switch {
	case failure == nil:
		return nil
	case retained == nil:
		_ = a.releasePages(run.pages, len(codes))
	default:
		for i, c := range codes {
			if !retained[i] {
				_ = a.releaseShared(run, c.mem)
			}
		}
	}
	return failure
}

// span returns the indices of the first and last pages slot occupies.
func (r *sharedRun) span(slot []byte, page int) (first, last int) {
	offset := int(uintptr(unsafe.Pointer(&slot[0])) - uintptr(unsafe.Pointer(&r.pages[0])))
	return offset / page, (offset + len(slot) - 1) / page
}

// releaseShared drops a closed Code's hold on the pages of run that mem
// occupies, and returns the pages no other Code holds to the arena.
func (a *Arena) releaseShared(run *sharedRun, mem []byte) error {
	first, last := run.span(mem, a.page)
	lo, hi := 0, 0
	a.mu.Lock()
	for p := first; p <= last; p++ {
		run.refs[p]--
		if run.refs[p] == 0 {
			// Pages strictly inside mem hold no other Code, so the free
			// pages form one run.
			if hi == 0 {
				lo = p
			}
			hi = p + 1
		}
	}
	if hi == 0 {
		a.used--
		err := a.releaseRangeLocked()
		a.mu.Unlock()
		return err
	}
	a.mu.Unlock()
	return a.release(run.pages[lo*a.page : hi*a.page : hi*a.page])
}

// writeCode copies code into the writable mem and relocates it in place.
func writeCode(mem, code []byte, relocate func([]byte) error) error {
	copy(mem, code)
	if relocate != nil {
		return relocate(mem)
	}
	return nil
}
