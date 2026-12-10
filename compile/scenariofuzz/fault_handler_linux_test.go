//go:build linux

package scenariofuzz

// The test signal handler for faulting accesses (docs/fault-tables.md): a
// SIGSEGV and SIGBUS handler installed ahead of Go's that resumes a faulting
// access at its fault target. It is itself generated code: a C-ABI function
// of ContextForeign, which the kernel enters on the thread's signal stack.
// The same file serves the other test packages that run faulting code
// (the root package, compile, compile/scenariofuzz and compile/varfuzz).

import (
	"encoding/binary"
	"runtime"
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

// faultSignalLayout locates, in the target's Linux signal frame, the
// interrupted PC and the fault table's AddressRegister in the ucontext, and
// si_addr in the siginfo. regs, when nonnegative, is the offset of a pointer
// to the register block, which pc and carrier are then relative to
// (ppc64le's uc_mcontext.regs).
type faultSignalLayout struct {
	pc, carrier, regs, addr int
}

func faultSignalOffsets() faultSignalLayout {
	switch runtime.GOARCH {
	case "arm64":
		return faultSignalLayout{pc: 440, carrier: 312, regs: -1, addr: 16}
	case "amd64":
		return faultSignalLayout{pc: 168, carrier: 64, regs: -1, addr: 16}
	case "386":
		return faultSignalLayout{pc: 76, carrier: 60, regs: -1, addr: 12}
	case "riscv64":
		return faultSignalLayout{pc: 176, carrier: 400, regs: -1, addr: 16}
	case "loong64":
		return faultSignalLayout{pc: 176, carrier: 280, regs: -1, addr: 16}
	case "ppc64le":
		return faultSignalLayout{pc: 256, carrier: 96, regs: 224, addr: 16}
	}
	return faultSignalLayout{pc: -1}
}

// testFaultHandler is the installed handler. Its table holds words of the
// pointer width: [0] the entry count, [1] the last fault address, [2] the
// resumes, then (start, end, target) triples of absolute addresses. A
// removed entry is (0, 0, 0).
type testFaultHandler struct {
	mu    sync.Mutex
	table []byte
	// codes are the handlers, one per signal, which stay mapped.
	codes []*execution.Code
}

const faultTableBytes = 8 << 20

var (
	faultHandlerOnce      sync.Once
	faultHandlerInstalled *testFaultHandler
	faultHandlerErr       string
)

// installTestFaultHandler installs the handler once per process, for
// SIGSEGV and SIGBUS, chaining to the handlers it replaces.
func installTestFaultHandler(t testing.TB) *testFaultHandler {
	t.Helper()
	faultHandlerOnce.Do(func() { faultHandlerErr = installFaultHandlerOnce() })
	if faultHandlerErr != "" {
		t.Fatal(faultHandlerErr)
	}
	return faultHandlerInstalled
}

func installFaultHandlerOnce() string {
	layout := faultSignalOffsets()
	if layout.pc < 0 {
		return "no signal frame layout for " + runtime.GOARCH
	}
	table, err := syscall.Mmap(-1, 0, faultTableBytes, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		return err.Error()
	}
	h := &testFaultHandler{table: table}
	for _, sig := range []syscall.Signal{syscall.SIGSEGV, syscall.SIGBUS} {
		// The kernel's struct sigaction starts with the handler; the
		// rest (flags, restorer, mask) is kept as Go set it.
		var previous [64]byte
		if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), 0, uintptr(unsafe.Pointer(&previous[0])), 8, 0, 0); e != 0 {
			return e.Error()
		}
		prev := *(*uintptr)(unsafe.Pointer(&previous[0]))
		code, err := buildFaultHandler(uintptr(unsafe.Pointer(&table[0])), prev, layout)
		if err != nil {
			return err.Error()
		}
		entry, err := code.EntryAddress()
		if err != nil {
			return err.Error()
		}
		action := previous
		*(*uintptr)(unsafe.Pointer(&action[0])) = entry
		if _, _, e := syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&action[0])), 0, 8, 0, 0); e != 0 {
			return e.Error()
		}
		h.codes = append(h.codes, code)
	}
	faultHandlerInstalled = h
	return ""
}

// buildFaultHandler generates the handler for table, chaining to prev.
func buildFaultHandler(table, prev uintptr, layout faultSignalLayout) (*execution.Code, error) {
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
	entry := at(must(b.Add(tbl, must(b.Mul(k, must(b.ConstNative(3*word)))))), 3*word)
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
	store(at(tbl, word), address)
	store(at(tbl, 2*word), must(b.Add(load(at(tbl, 2*word)), must(b.ConstNative(1)))))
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

func (h *testFaultHandler) word(i int) uint64 {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return uint64(binary.LittleEndian.Uint32(h.table[4*i:]))
	}
	return binary.LittleEndian.Uint64(h.table[8*i:])
}

func (h *testFaultHandler) setWord(i int, x uint64) {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		binary.LittleEndian.PutUint32(h.table[4*i:], uint32(x))
		return
	}
	binary.LittleEndian.PutUint64(h.table[8*i:], x)
}

// lastAddress and resumes read the handler's counters.
func (h *testFaultHandler) lastAddress() uint64 { return h.word(1) }
func (h *testFaultHandler) resumes() uint64     { return h.word(2) }

// add publishes table's entries for code at entry and returns a function
// that removes them, which must run before the code is closed.
func (h *testFaultHandler) add(t testing.TB, table compile.FaultTable, entry uintptr) func() {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	n := int(h.word(0))
	if size := 3 + 3*(n+len(table.Entries)); size*int(unsafe.Sizeof(uintptr(0))) > len(h.table) {
		t.Fatalf("fault table full: %d entries", n)
	}
	first := n
	for _, r := range table.Entries {
		h.setWord(3+3*n, uint64(entry)+uint64(r.Start))
		h.setWord(4+3*n, uint64(entry)+uint64(r.End))
		h.setWord(5+3*n, uint64(entry)+uint64(r.Target))
		n++
	}
	h.setWord(0, uint64(n))
	last := n
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for k := first; k < last; k++ {
			h.setWord(3+3*k, 0)
			h.setWord(4+3*k, 0)
		}
	}
}

// faultPages maps a readable and writable page followed by an inaccessible
// one, and returns the mapping and the pages' addresses.
func faultPages(t testing.TB) (mem []byte, good, bad uintptr) {
	t.Helper()
	mem, err := syscall.Mmap(-1, 0, 2*4096, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mprotect(mem[4096:], syscall.PROT_NONE); err != nil {
		t.Fatal(err)
	}
	base := uintptr(unsafe.Pointer(&mem[0]))
	return mem, base, base + 4096
}
