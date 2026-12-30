//go:build linux || (darwin && arm64)

// Package faulthandler is the tests' signal handler for faulting accesses
// (docs/fault-tables.md): a SIGSEGV and SIGBUS handler installed ahead of
// Go's that resumes a faulting access at its fault target. It is itself
// generated code: a C-ABI function of ContextForeign, which the kernel (on
// darwin, libSystem's signal trampoline) enters on the thread's signal
// stack. The OS's signal frame layout and signal actions are in
// signal_linux.go and signal_darwin_arm64.go. The test packages that run
// faulting code (integration, compile, compile/scenariofuzz and
// compile/varfuzz) share it.
package faulthandler

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// signalLayout locates, in the target's signal frame, the interrupted PC
// and the fault table's AddressRegister in the ucontext, and si_addr in the
// siginfo. regs, when nonnegative, is the offset of a pointer to the
// register block, which pc and carrier are then relative to (ppc64le's
// uc_mcontext.regs, darwin's uc_mcontext).
type signalLayout struct {
	pc, carrier, regs, addr int
}

// The table's header words, of the pointer width: the entry count, the
// last fault address, the resumes, the last fault's signal number (its low
// 32 bits), and the resumes of each hooked signal. (start, end, target)
// triples of absolute addresses follow; a removed entry is (0, 0, 0). The
// handler updates the header with plain loads and stores, so faults on
// several threads at once may lose counts.
const (
	wordCount = iota
	wordAddress
	wordResumes
	wordSignal
	wordSegv
	wordBus
	headerWords
)

// hooked are the signals the handler is installed for, with the header
// word that counts each one's resumes.
var hooked = []struct {
	sig  syscall.Signal
	word int
}{{syscall.SIGSEGV, wordSegv}, {syscall.SIGBUS, wordBus}}

// The kinds of fault the tests cause, for Note.
const (
	// Guard is an access to an inaccessible (PROT_NONE) page.
	Guard = "guard page"
	// ReadOnly is a store to a read-only page.
	ReadOnly = "read-only page"
)

// Handler is the installed handler.
type Handler struct {
	mu    sync.Mutex
	table []byte
	// codes are the handlers, one per signal, which stay mapped.
	codes []*execution.Code
	// noted counts Note's signals by kind of fault, until Report.
	noted map[string]map[syscall.Signal]int
}

const tableBytes = 8 << 20

var (
	once      sync.Once
	installed *Handler
	failure   string
)

// Install installs the handler once per process, for SIGSEGV and SIGBUS,
// chaining to the handlers it replaces.
func Install(t testing.TB) *Handler {
	t.Helper()
	once.Do(func() { failure = install() })
	if failure != "" {
		t.Fatal(failure)
	}
	return installed
}

func install() string {
	layout := signalOffsets()
	if layout.pc < 0 {
		return "no signal frame layout for " + runtime.GOARCH
	}
	table, err := syscall.Mmap(-1, 0, tableBytes, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		return err.Error()
	}
	h := &Handler{table: table, noted: map[string]map[syscall.Signal]int{}}
	for _, s := range hooked {
		// The signal action starts with the handler; the rest (flags,
		// mask and on Linux the restorer) is kept as Go set it.
		var previous signalAction
		if err := getAction(s.sig, &previous); err != nil {
			return err.Error()
		}
		prev := *(*uintptr)(unsafe.Pointer(&previous[0]))
		code, err := build(uintptr(unsafe.Pointer(&table[0])), prev, s.word, layout)
		if err != nil {
			return err.Error()
		}
		entry, err := code.EntryAddress()
		if err != nil {
			return err.Error()
		}
		action := previous
		*(*uintptr)(unsafe.Pointer(&action[0])) = entry
		if err := setAction(s.sig, &action); err != nil {
			return err.Error()
		}
		h.codes = append(h.codes, code)
	}
	installed = h
	return ""
}

// build generates the handler for table, chaining to prev; a resume counts
// in the header word counter.
func build(table, prev uintptr, counter int, layout signalLayout) (*execution.Code, error) {
	var first error
	must := func(v builder.Value, err error) builder.Value {
		if err != nil && first == nil {
			first = err
		}
		return v
	}
	do := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	b := builder.NewBuilder()
	word := uint64(unsafe.Sizeof(uintptr(0)))
	load := func(address builder.Value) builder.Value {
		if word == 4 {
			return must(b.CastNative(must(b.Load32(address))))
		}
		return must(b.CastNative(must(b.Load64(address))))
	}
	store := func(address, value builder.Value) {
		if word == 4 {
			do(b.Store32(address, must(b.CastUnsigned(value, 32))))
		} else {
			do(b.Store64(address, must(b.CastUnsigned(value, 64))))
		}
	}
	at := func(base builder.Value, offset uint64) builder.Value {
		return must(b.Add(base, must(b.ConstNative(offset))))
	}
	sig, info, uc := must(b.ParamNative()), must(b.ParamNative()), must(b.ParamNative())
	regs := uc
	if layout.regs >= 0 {
		regs = load(at(uc, uint64(layout.regs)))
	}
	pc := load(at(regs, uint64(layout.pc)))
	tbl := must(b.ConstNative(uint64(table)))
	n := load(tbl)
	i, err := b.Var(must(b.ConstNative(0)))
	do(err)
	head, next, miss, hit := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	do(b.Jump(head))
	do(b.Bind(head))
	k := must(b.Get(i))
	done, err := b.Compare(k, ir.BranchAboveEqual, n)
	do(err)
	do(b.Branch(done, miss))
	entry := at(must(b.Add(tbl, must(b.Mul(k, must(b.ConstNative(3*word)))))), headerWords*word)
	start, end, target := load(entry), load(at(entry, word)), load(at(entry, 2*word))
	before, err := b.Compare(pc, ir.BranchBelow, start)
	do(err)
	do(b.Branch(before, next))
	after, err := b.Compare(pc, ir.BranchAboveEqual, end)
	do(err)
	do(b.Branch(after, next))
	do(b.Jump(hit))
	do(b.Bind(next))
	do(b.Set(i, must(b.Add(must(b.Get(i)), must(b.ConstNative(1))))))
	do(b.Jump(head))
	do(b.Bind(hit))
	// Resume at the target with the fault address in the carrier.
	store(at(regs, uint64(layout.pc)), target)
	address := load(at(info, uint64(layout.addr)))
	store(at(regs, uint64(layout.carrier)), address)
	store(at(tbl, wordAddress*word), address)
	// The signal is a C int: only its low 32 bits are defined.
	do(b.Store32(at(tbl, wordSignal*word), must(b.CastUnsigned(sig, 32))))
	store(at(tbl, uint64(counter)*word), must(b.Add(load(at(tbl, uint64(counter)*word)), must(b.ConstNative(1)))))
	store(at(tbl, wordResumes*word), must(b.Add(load(at(tbl, wordResumes*word)), must(b.ConstNative(1)))))
	do(b.Return(must(b.ConstNative(0))))
	do(b.Bind(miss))
	// Not ours: the previous handler, as if it had run first.
	do(b.TailCallC(must(b.ConstNative(uint64(prev))), sig, info, uc))
	if first != nil {
		return nil, first
	}
	p, err := b.Finish()
	if err != nil {
		return nil, err
	}
	target0, err := compile.NewTarget(compile.TargetSpec{Tier: compile.TierBaseline})
	if err != nil {
		return nil, err
	}
	unit, err := compile.Lower(target0, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		return nil, err
	}
	tmpl, err := unit.Template()
	if err != nil {
		return nil, err
	}
	return tmpl.Bind(nil)
}

func (h *Handler) word(i int) uint64 {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return uint64(binary.LittleEndian.Uint32(h.table[4*i:]))
	}
	return binary.LittleEndian.Uint64(h.table[8*i:])
}

func (h *Handler) setWord(i int, x uint64) {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		binary.LittleEndian.PutUint32(h.table[4*i:], uint32(x))
		return
	}
	binary.LittleEndian.PutUint64(h.table[8*i:], x)
}

// LastAddress and Resumes read the handler's counters.
func (h *Handler) LastAddress() uint64 { return h.word(wordAddress) }
func (h *Handler) Resumes() uint64     { return h.word(wordResumes) }

// LastSignal is the signal of the last fault the handler resumed.
func (h *Handler) LastSignal() syscall.Signal {
	return syscall.Signal(int32(uint32(h.word(wordSignal))))
}

// Caught is the number of faults the handler resumed for sig.
func (h *Handler) Caught(sig syscall.Signal) uint64 {
	for _, s := range hooked {
		if s.sig == sig {
			return h.word(s.word)
		}
	}
	return 0
}

// Note records the signal of the fault that just resumed, a fault of kind
// in the case name, for Report. Where the OS's signal for kind is known
// (Expected), another one fails the test.
func (h *Handler) Note(t testing.TB, kind, name string) {
	t.Helper()
	sig := h.LastSignal()
	h.mu.Lock()
	m := h.noted[kind]
	if m == nil {
		m = map[syscall.Signal]int{}
		h.noted[kind] = m
	}
	m[sig]++
	h.mu.Unlock()
	if want := Expected(kind); want != 0 && sig != want {
		t.Errorf("%s: a fault on a %s raised %s, want %s", name, kind, SignalName(sig), SignalName(want))
	}
}

// Report logs the signals Note recorded since the last Report, by kind of
// fault, and the handler's resumes of each signal since it was installed,
// and starts a new tally.
func (h *Handler) Report(t testing.TB) {
	t.Helper()
	h.mu.Lock()
	noted := h.noted
	h.noted = map[string]map[syscall.Signal]int{}
	h.mu.Unlock()
	kinds := make([]string, 0, len(noted))
	for kind := range noted {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	var parts []string
	for _, kind := range kinds {
		sigs := make([]int, 0, len(noted[kind]))
		for sig := range noted[kind] {
			sigs = append(sigs, int(sig))
		}
		sort.Ints(sigs)
		var counts []string
		for _, sig := range sigs {
			counts = append(counts, fmt.Sprintf("%s %d", SignalName(syscall.Signal(sig)), noted[kind][syscall.Signal(sig)]))
		}
		parts = append(parts, fmt.Sprintf("%s: %s", kind, strings.Join(counts, ", ")))
	}
	if len(parts) == 0 {
		parts = append(parts, "none noted")
	}
	var totals []string
	for _, s := range hooked {
		totals = append(totals, fmt.Sprintf("%s %d", SignalName(s.sig), h.Caught(s.sig)))
	}
	t.Logf("fault signals on %s/%s: %s; resumes since install: %s", runtime.GOOS, runtime.GOARCH,
		strings.Join(parts, "; "), strings.Join(totals, ", "))
}

// SignalName names sig with its number, which differs between OSes.
func SignalName(sig syscall.Signal) string {
	switch sig {
	case syscall.SIGSEGV:
		return fmt.Sprintf("SIGSEGV (%d)", int(sig))
	case syscall.SIGBUS:
		return fmt.Sprintf("SIGBUS (%d)", int(sig))
	}
	return fmt.Sprintf("signal %d", int(sig))
}

// Add publishes table's entries for code at entry and returns a function
// that removes them, which must run before the code is closed.
func (h *Handler) Add(t testing.TB, table compile.FaultTable, entry uintptr) func() {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	n := int(h.word(wordCount))
	if size := headerWords + 3*(n+len(table.Entries)); size*int(unsafe.Sizeof(uintptr(0))) > len(h.table) {
		t.Fatalf("fault table full: %d entries", n)
	}
	first := n
	for _, r := range table.Entries {
		h.setWord(headerWords+3*n, uint64(entry)+uint64(r.Start))
		h.setWord(headerWords+1+3*n, uint64(entry)+uint64(r.End))
		h.setWord(headerWords+2+3*n, uint64(entry)+uint64(r.Target))
		n++
	}
	h.setWord(wordCount, uint64(n))
	last := n
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for k := first; k < last; k++ {
			h.setWord(headerWords+3*k, 0)
			h.setWord(headerWords+1+3*k, 0)
		}
	}
}

// Pages maps a readable and writable page followed by an inaccessible
// one, and returns the last 4096 accessible bytes and the inaccessible page
// (mem, from good), and the addresses of both. darwin/arm64's pages are
// 16 KiB, so the accessible bytes need not start a page.
func Pages(t testing.TB) (mem []byte, good, bad uintptr) {
	t.Helper()
	size := os.Getpagesize()
	full, err := syscall.Mmap(-1, 0, 2*size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mprotect(full[size:], syscall.PROT_NONE); err != nil {
		t.Fatal(err)
	}
	mem = full[size-4096:]
	base := uintptr(unsafe.Pointer(&mem[0]))
	return mem, base, base + 4096
}
