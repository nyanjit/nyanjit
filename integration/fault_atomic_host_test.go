//go:build linux || (darwin && arm64)

package integration

import (
	"encoding/binary"
	"fmt"
	"github.com/nyanjit/nyanjit"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/ir"
)

// Faulting atomic operations (docs/ir.md §4.13), resumed by the test signal
// handler: every operation at every width and order, on an accessible
// page, on an inaccessible one, and on a read-only one, where a
// load-reserved/store-conditional loop's load succeeds and its store
// faults. With pressure, live values cross the access in every register
// class, callee-saved ones included (EBX and ESI on 386, which a 64-bit
// atomic's expansion saves and overwrites).

// faultAtomicOp is one atomic operation and the orders it takes.
type faultAtomicOp struct {
	op     ir.Opcode
	orders []ir.MemoryOrder
}

var faultAtomicOps = []faultAtomicOp{
	{ir.OpAtomicLoad, []ir.MemoryOrder{ir.MemoryOrderSequential, ir.MemoryOrderAcquire}},
	{ir.OpAtomicStore, []ir.MemoryOrder{ir.MemoryOrderSequential, ir.MemoryOrderRelease}},
	{ir.OpAtomicAdd, []ir.MemoryOrder{ir.MemoryOrderSequential}},
	{ir.OpAtomicAnd, []ir.MemoryOrder{ir.MemoryOrderSequential}},
	{ir.OpAtomicOr, []ir.MemoryOrder{ir.MemoryOrderSequential}},
	{ir.OpAtomicXor, []ir.MemoryOrder{ir.MemoryOrderSequential}},
	{ir.OpAtomicSwap, []ir.MemoryOrder{ir.MemoryOrderSequential}},
	{ir.OpAtomicCompareSwap, []ir.MemoryOrder{ir.MemoryOrderSequential}},
}

// faultAtomicLive is the number of 64-bit values live across the access
// with pressure, and faultAtomicNative that of native ones, which hold the
// general registers on 386.
const (
	faultAtomicLive   = 20
	faultAtomicNative = 6
)

// faultAtomicBuild builds f(address, a, c) for op at bits: the operand is
// a+1 at the width, compare-and-swap expects c and stores a+1. The
// continuation returns the old value plus a+1 and the live values; the
// handler returns 1000(a+1) plus a weighted sum of the live values.
func faultAtomicBuild(op ir.Opcode, bits uint8, order ir.MemoryOrder, pressure bool) func(*nyanjit.Builder) {
	return func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		var live, native []nyanjit.Value
		if pressure {
			for k := range faultAtomicLive {
				live = append(live, b.Add(b.Mul(a, b.Const(uint64(k+2))), c))
			}
			for k := range faultAtomicNative {
				native = append(native, b.Add(addr, b.ConstNative(uint64(8*k+8))))
			}
		}
		x := b.Add(a, b.Const(1))
		narrow := func(v nyanjit.Value) nyanjit.Value {
			if bits == 64 {
				return v
			}
			return b.CastUnsigned(v, bits)
		}
		h := b.NewLabel()
		var v nyanjit.Value
		switch op {
		case ir.OpAtomicLoad:
			v = b.AtomicLoadOrder(addr, bits, order)
		case ir.OpAtomicStore:
			b.AtomicStoreOrder(addr, narrow(x), order)
		case ir.OpAtomicAdd:
			v = b.AtomicAdd(addr, narrow(x))
		case ir.OpAtomicAnd:
			v = b.AtomicAnd(addr, narrow(x))
		case ir.OpAtomicOr:
			v = b.AtomicOr(addr, narrow(x))
		case ir.OpAtomicXor:
			v = b.AtomicXor(addr, narrow(x))
		case ir.OpAtomicSwap:
			v = b.AtomicSwap(addr, narrow(x))
		case ir.OpAtomicCompareSwap:
			v = b.AtomicCompareSwap(addr, narrow(c), narrow(x))
		}
		b.OnFault(h)
		sum := x
		if op != ir.OpAtomicStore {
			old := v
			if bits != 64 {
				old = b.CastUnsigned(v, 64)
			}
			sum = b.Add(sum, old)
		}
		for _, l := range live {
			sum = b.Add(sum, l)
		}
		for _, n := range native {
			sum = b.Add(sum, b.CastUnsigned(n, 64))
		}
		b.Return(sum)
		b.Bind(h)
		sum = b.Mul(x, b.Const(1000))
		for _, l := range live {
			sum = b.Add(b.Mul(sum, b.Const(3)), l)
		}
		for _, n := range native {
			sum = b.Add(b.Mul(sum, b.Const(5)), b.CastUnsigned(n, 64))
		}
		b.Return(sum)
	}
}

// faultAtomicApply returns the old value and the new memory word of op at
// bits on memory old with operand x and expected value c.
func faultAtomicApply(op ir.Opcode, bits uint8, old, x, c uint64) (result, stored uint64) {
	mask := ^uint64(0)
	if bits < 64 {
		mask = 1<<bits - 1
	}
	old, x, c = old&mask, x&mask, c&mask
	switch op {
	case ir.OpAtomicLoad:
		return old, old
	case ir.OpAtomicStore:
		return 0, x
	case ir.OpAtomicAdd:
		return old, (old + x) & mask
	case ir.OpAtomicAnd:
		return old, old & x
	case ir.OpAtomicOr:
		return old, old | x
	case ir.OpAtomicXor:
		return old, old ^ x
	case ir.OpAtomicSwap:
		return old, x
	}
	if old == c {
		return old, x
	}
	return old, old
}

// faultAtomicPages maps a read-write page, a read-only page and an
// inaccessible one, of the host's page size.
func faultAtomicPages(t *testing.T) (mem []byte, rw, ro, none uintptr) {
	t.Helper()
	size := os.Getpagesize()
	mem, err := syscall.Mmap(-1, 0, 3*size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Munmap(mem) })
	for k := range 2 * size / 8 {
		binary.LittleEndian.PutUint64(mem[8*k:], faultWord0^uint64(k)*0x0101010101010101)
	}
	if err := syscall.Mprotect(mem[size:2*size], syscall.PROT_READ); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mprotect(mem[2*size:], syscall.PROT_NONE); err != nil {
		t.Fatal(err)
	}
	base := uintptr(unsafe.Pointer(&mem[0]))
	return mem, base, base + uintptr(size), base + 2*uintptr(size)
}

// faultWordAddress reports whether the target's byte and halfword
// read-modify-writes access their aligned word, so that the kernel may
// report its address (docs/ir.md §4.13).
func faultWordAddress() bool { return runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64" }

// faultAtomicWord reads the bits-wide word at offset off of mem.
func faultAtomicWord(mem []byte, off uintptr, bits uint8) uint64 {
	switch bits {
	case 8:
		return uint64(mem[off])
	case 16:
		return uint64(binary.LittleEndian.Uint16(mem[off:]))
	case 32:
		return uint64(binary.LittleEndian.Uint32(mem[off:]))
	}
	return binary.LittleEndian.Uint64(mem[off:])
}

// TestFaultAccessAtomics runs each faulting atomic operation on the three
// pages. On the read-write page it completes and returns the old value and
// the memory holds the new one. On the inaccessible page it faults. On the
// read-only page an operation that stores faults with the memory unchanged
// (compare-and-swap expects the value there, so it does store), and a load
// completes.
func TestFaultAccessAtomics(t *testing.T) {
	requireForeign(t)
	h := faulthandler.Install(t)
	defer h.Report(t)
	mem, rw, ro, none := faultAtomicPages(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for fi, f := range faultFuncs() {
			for _, stream := range []bool{false, true} {
				for _, o := range faultAtomicOps {
					for _, order := range o.orders {
						for _, bits := range []uint8{8, 16, 32, 64} {
							for _, pressure := range []bool{false, true} {
								name := fmt.Sprintf("%v/f%d/stream=%v/%v/%d/order%d/pressure=%v", tier, fi, stream, o.op, bits, order, pressure)
								faultAtomicRun(t, h, target, f, stream, name, o.op, bits, order, pressure, mem, rw, ro, none)
							}
						}
					}
				}
			}
		}
	}
}

// faultAtomicRun lowers and runs one case of TestFaultAccessAtomics. Each
// run passes the word at the access's address as compare-and-swap's
// expected value, so compare-and-swap stores wherever it may.
func faultAtomicRun(t *testing.T, h *faulthandler.Handler, target compile.Target, f compile.Func, stream bool, name string,
	op ir.Opcode, bits uint8, order ir.MemoryOrder, pressure bool, mem []byte, rw, ro, none uintptr) {
	t.Helper()
	const a = 0x1234567890abcdef
	x := uint64(a + 1)
	c := &faultCase{name: name, build: faultAtomicBuild(op, bits, order, pressure)}
	unit, err := lowerFaultCase(target, f, c, stream)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	table, err := unit.FaultTable()
	if err != nil || len(table.Entries) != 1 {
		t.Fatalf("%s: FaultTable %+v, %v", name, table, err)
	}
	checkFaultFrames(t, name, unit, table, f)
	tmpl, err := unit.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tmpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	defer h.Add(t, table, entry)()
	// The continuation's sum of the live values, and the handler's result,
	// for the address p.
	live := func(p, cv uint64) (s uint64) {
		if pressure {
			for k := range faultAtomicLive {
				s += a*uint64(k+2) + cv
			}
			for k := range faultAtomicNative {
				s += p + uint64(8*k+8)
			}
		}
		return s
	}
	handled := func(p, cv uint64) uint64 {
		s := x * 1000
		if pressure {
			for k := range faultAtomicLive {
				s = s*3 + a*uint64(k+2) + cv
			}
			for k := range faultAtomicNative {
				s = s*5 + p + uint64(8*k+8)
			}
		}
		return s
	}
	// A narrow access lies inside its aligned word, where riscv64's and
	// loong64's word-wide forms may make the kernel report the word.
	off := uintptr(64)
	if bits < 32 {
		off += uintptr(4 - bits/8)
	}
	for _, run := range []struct {
		page     string
		at       uintptr
		writable bool
		readable bool
	}{{"rw", rw, true, true}, {"none", none, false, false}, {"ro", ro, false, true}} {
		old := uint64(0)
		if run.readable {
			old = faultAtomicWord(mem, run.at-rw+off, bits)
		}
		cv := old
		before := h.Resumes()
		p := uint64(run.at + off)
		got, err := callFault(code, []uint64{p, a, cv})
		resumed := h.Resumes() - before
		result, stored := faultAtomicApply(op, bits, old, x, cv)
		faults := !run.readable || !run.writable && op != ir.OpAtomicLoad
		want := x + live(p, cv)
		if op != ir.OpAtomicStore {
			want += result
		}
		if faults {
			want, stored = handled(p, cv), old
		}
		if err != nil || got != want {
			t.Errorf("%s on %s: got %#x, %v; want %#x", name, run.page, got, err, want)
		}
		if faults != (resumed == 1) || resumed > 1 {
			t.Errorf("%s on %s: %d resumes, faulting %v", name, run.page, resumed, faults)
		}
		if faults && resumed == 1 {
			kind := faulthandler.Guard
			if run.readable {
				kind = faulthandler.ReadOnly
			}
			h.Note(t, kind, name+" on "+run.page)
		}
		if got := uint64(h.LastAddress()); faults && got != p && (got != p&^3 || !faultWordAddress()) {
			t.Errorf("%s on %s: fault address %#x, want %#x", name, run.page, got, p)
		}
		if run.readable {
			if after := faultAtomicWord(mem, run.at-rw+off, bits); after != stored {
				t.Errorf("%s on %s: memory %#x after, want %#x (was %#x)", name, run.page, after, stored, old)
			}
		}
	}
	if op != ir.OpAtomicCompareSwap {
		return
	}
	// A compare-and-swap whose comparison fails on the read-only page:
	// x86's locked compare-exchange writes and faults; elsewhere it may
	// complete without a store. Either way the memory is unchanged.
	old := faultAtomicWord(mem, ro-rw+off, bits)
	cv := old ^ 1
	p := uint64(ro + off)
	before := h.Resumes()
	got, err := callFault(code, []uint64{p, a, cv})
	resumed := h.Resumes() - before
	want := x + live(p, cv) + old
	x86 := runtime.GOARCH == "amd64" || runtime.GOARCH == "386"
	if resumed == 1 {
		want = handled(p, cv)
		h.Note(t, faulthandler.ReadOnly, name+" on ro, comparison failing")
	}
	if err != nil || got != want || resumed > 1 || x86 && resumed != 1 {
		t.Errorf("%s on ro, comparison failing: got %#x, %v, %d resumes; want %#x", name, got, err, resumed, want)
	}
	if after := faultAtomicWord(mem, ro-rw+off, bits); after != old {
		t.Errorf("%s on ro, comparison failing: memory %#x after, want %#x", name, after, old)
	}
}
