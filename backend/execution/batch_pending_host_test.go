//go:build (linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)) || (darwin && arm64)

package execution

import (
	"errors"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
)

func batchTest(t *testing.T, size int, f func(t *testing.T, a *Arena)) {
	t.Helper()
	a, err := NewArena(size)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	f(t, a)
	checkArenaEmpty(t, a)
}

// executableBytes returns the bytes of the process's executable mappings.
func executableBytes(t testing.TB) uint64 {
	t.Helper()
	var n uint64
	for _, r := range readMaps(t) {
		if len(r.perms) >= 3 && r.perms[2] == 'x' {
			n += r.hi - r.lo
		}
	}
	return n
}

func mustAdd(t testing.TB, b *Batch, tm *Template, bindings Symbols) int {
	t.Helper()
	i, err := b.Add(tm, bindings)
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// Adding touches no page of the arena and creates no Code; the flush seals
// one run, and no page is ever writable and executable.
func TestBatchAddTouchesNothingFlushSeals(t *testing.T) {
	batchTest(t, 8<<20, func(t *testing.T, a *Arena) {
		b := NewBatch()
		before := executableBytes(t)
		for i := 0; i < 40; i++ {
			if got := mustAdd(t, b, returnTemplate(uint16(100+i), 10+i, false), nil); got != i {
				t.Fatalf("Add returned index %d, want %d", got, i)
			}
		}
		a.mu.Lock()
		untouched := a.used == 0 && len(a.free) == 1 && a.free[0] == (pageRun{0, len(a.mem) / a.page})
		a.mu.Unlock()
		if !untouched {
			t.Fatal("Add changed the arena")
		}
		if after := executableBytes(t); after != before {
			t.Fatalf("Add changed the executable mappings: %d bytes, was %d", after, before)
		}
		if p := pagePermissions(t, Entry(a.mem)); p != "---p" {
			t.Fatalf("arena permissions %q before flush, want ---p", p)
		}
		codes, err := b.Flush(a)
		if err != nil {
			t.Fatal(err)
		}
		if len(codes) != 40 || b.Len() != 0 || b.Size() != 0 {
			t.Fatalf("after Flush: %d codes, Len %d, Size %d", len(codes), b.Len(), b.Size())
		}
		for i, c := range codes {
			if got, err := c.Call(); err != nil || got != uintptr(100+i) {
				t.Fatalf("code %d = %d, %v", i, got, err)
			}
		}
		pages := map[uintptr]bool{}
		for _, c := range codes {
			pages[c.entry/uintptr(a.page)] = true
			if p := pagePermissions(t, c.entry); p != "r-xp" {
				t.Fatalf("sealed permissions %q, want r-xp", p)
			}
			if bad := writableExecutable(t, c.mem); len(bad) != 0 {
				t.Fatalf("writable+executable: %v", bad)
			}
		}
		if len(pages) > 3 {
			t.Fatalf("40 small codes on %d pages", len(pages))
		}
		// A second flush reuses the batch.
		mustAdd(t, b, returnTemplate(7, 0, false), nil)
		more, err := b.Flush(a)
		if err != nil || len(more) != 1 {
			t.Fatalf("second flush: %v %v", more, err)
		}
		if got, err := more[0].Call(); err != nil || got != 7 {
			t.Fatalf("second flush code = %d, %v", got, err)
		}
		for _, c := range append(codes, more...) {
			c.Close()
		}
	})
}

func TestBatchCloseInSharedPage(t *testing.T) {
	batchTest(t, 1<<20, func(t *testing.T, a *Arena) {
		b := NewBatch()
		for i := 0; i < 30; i++ {
			mustAdd(t, b, returnTemplate(uint16(100+i), 0, false), nil)
		}
		codes, err := b.Flush(a)
		if err != nil {
			t.Fatal(err)
		}
		closed := make([]bool, len(codes))
		for i := 0; i < len(codes); i += 2 {
			codes[i].Close()
			closed[i] = true
		}
		checkCalls(t, codes, closed)
		for _, c := range codes {
			c.Close()
		}
	})
}

func TestBatchLenSize(t *testing.T) {
	b := NewBatch()
	if b.Len() != 0 || b.Size() != 0 {
		t.Fatalf("new batch: %d, %d", b.Len(), b.Size())
	}
	var images []int
	for _, nops := range []int{0, 3, 100, 1000} {
		tm := returnTemplate(1, nops, false)
		m, err := tm.prepare(nil)
		if err != nil {
			t.Fatal(err)
		}
		images = append(images, len(m.image))
		m.cancel()
		mustAdd(t, b, tm, nil)
	}
	size := 0
	for i, n := range images {
		size = (size + slotAlignment - 1) &^ (slotAlignment - 1)
		if i > 0 && size%slotAlignment != 0 {
			t.Fatal("test arithmetic")
		}
		size += n
	}
	if b.Len() != 4 || b.Size() != size {
		t.Fatalf("Len %d Size %d, want 4 and %d", b.Len(), b.Size(), size)
	}
	// A failed Add changes neither.
	if _, err := b.Add(nil, nil); err == nil {
		t.Fatal("nil template accepted")
	}
	if b.Len() != 4 || b.Size() != size {
		t.Fatalf("after failed Add: Len %d Size %d", b.Len(), b.Size())
	}
	// Size bounds the pages a flush takes, and padding is counted: the
	// first slot ends mid-line.
	if images[0]%slotAlignment == 0 {
		t.Fatalf("test needs an image that is not a multiple of %d: %d", slotAlignment, images[0])
	}
	if sum := images[0] + images[1] + images[2] + images[3]; b.Size() <= sum {
		t.Fatalf("Size %d does not count padding (images total %d)", b.Size(), sum)
	}
	b.Discard()
	if b.Len() != 0 || b.Size() != 0 {
		t.Fatalf("after Discard: %d, %d", b.Len(), b.Size())
	}
	mustAdd(t, b, returnTemplate(100, 0, false), nil)
	batchTest(t, 1<<20, func(t *testing.T, a *Arena) {
		codes, err := b.Flush(a)
		if err != nil || len(codes) != 1 {
			t.Fatalf("flush after Discard: %v %v", codes, err)
		}
		checkCalls(t, codes, nil)
		codes[0].Close()
	})
}

func TestBatchAddErrors(t *testing.T) {
	b := NewBatch()
	unbound := NewTemplate(make([]byte, 16), nil, []machine.Relocation{{Symbol: "missing", Encoding: machine.RelocAMD64Immediate}}, CodeOptions{ABI: abi.C}, goregister.Frame{})
	external := NewTemplate(returnBytes(1, 0), nil, nil, CodeOptions{ABI: abi.C, External: true}, goregister.Frame{})
	invalid := NewTemplate(returnBytes(1, 0), nil, nil, CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: []abi.Word{{Bits: 7}}}}, goregister.Frame{})
	for _, tc := range []struct {
		name     string
		template *Template
		bindings Symbols
		want     error
	}{
		{"nil", nil, nil, backend.ErrInvalidFunction},
		{"unbound", unbound, nil, machine.ErrUnboundSymbol},
		{"unbound with other", unbound, Symbols{"other": 1}, machine.ErrUnboundSymbol},
		{"external", external, nil, ErrExternalCallOnly},
		{"options", invalid, nil, ErrInvalidCodeOptions},
	} {
		if _, err := b.Add(tc.template, tc.bindings); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %v, want %v", tc.name, err, tc.want)
		}
		if b.Len() != 0 || b.Size() != 0 {
			t.Fatalf("%s: failed Add queued something", tc.name)
		}
	}
	// Bindings that no template names are ignored.
	mustAdd(t, b, returnTemplate(1, 0, false), Symbols{"unused": 1})
	// Finalizers that already ran: ErrClosed, and no share is taken.
	fs, runs := countingFinalizers()
	tm := NewTemplate(returnBytes(5, 0), nil, nil, CodeOptions{ABI: abi.C, Finalizers: fs}, goregister.Frame{})
	c, err := tm.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if runs.Load() != 1 {
		t.Fatalf("finalizers ran %d times", runs.Load())
	}
	if _, err := b.Add(tm, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("Add after finalizers: %v", err)
	}
	b.Discard()
}

// A batch links each template with its own slice of the bindings.
func TestBatchLinksEachSlot(t *testing.T) {
	batchTest(t, 64<<10, func(t *testing.T, a *Arena) {
		immediate := func(symbol string) *Template {
			return NewTemplate([]byte{0x48, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0}, nil, []machine.Relocation{{Symbol: symbol, Encoding: machine.RelocAMD64Immediate}}, CodeOptions{ABI: abi.C}, goregister.Frame{})
		}
		values := Symbols{"a": 0x123456789abcdef0, "b": 0x0fedcba987654321, "unused": 9}
		b := NewBatch()
		names := []string{"a", "b", "a"}
		for _, n := range names {
			mustAdd(t, b, immediate(n), values)
		}
		codes, err := b.Flush(a)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range codes {
			offset := int(c.entry - Entry(c.mem))
			if got := uint64(0); true {
				for k := 7; k >= 0; k-- {
					got = got<<8 | uint64(c.mem[offset+2+k])
				}
				if got != values[names[i]] {
					t.Fatalf("code %d immediate %#x", i, got)
				}
			}
			c.Close()
		}
	})
}

// A full arena keeps the queue for a larger one; any other failure empties it.
func TestBatchErrors(t *testing.T) {
	a, err := NewArena(2 * pageSize())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := NewBatch()
	mustAdd(t, b, returnTemplate(100, 0, false), nil)
	mustAdd(t, b, returnTemplate(101, a.page, false), nil) // over a page of nops
	mustAdd(t, b, returnTemplate(102, a.page, false), nil)
	len0, size0 := b.Len(), b.Size()
	if _, err := b.Flush(a); !errors.Is(err, ErrArenaFull) {
		t.Fatalf("flush: %v, want ErrArenaFull", err)
	}
	if b.Len() != len0 || b.Size() != size0 {
		t.Fatalf("batch changed by ErrArenaFull: %d %d, was %d %d", b.Len(), b.Size(), len0, size0)
	}
	checkArenaEmpty(t, a)
	// The same batch flushes into an arena that fits it.
	big, err := NewArena(32 * pageSize())
	if err != nil {
		t.Fatal(err)
	}
	defer big.Close()
	codes, err := b.Flush(big)
	if err != nil || len(codes) != 3 {
		t.Fatalf("retry: %v %v", codes, err)
	}
	checkCalls(t, codes, nil)
	for _, c := range codes {
		c.Close()
	}
	checkArenaEmpty(t, big)
	// Flush of an empty batch.
	if codes, err := b.Flush(big); err != nil || len(codes) != 0 {
		t.Fatalf("empty flush: %v %v", codes, err)
	}
	// Nil and closed arenas.
	if _, err := b.Flush(nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil arena: %v", err)
	}
	dead, _ := NewArena(pageSize())
	dead.Close()
	if _, err := b.Flush(dead); !errors.Is(err, ErrClosed) {
		t.Fatalf("empty flush into closed arena: %v", err)
	}
}

func TestBatchArenaClosedAndDiscard(t *testing.T) {
	fs, runs := countingFinalizers()
	options := CodeOptions{ABI: abi.C, Finalizers: fs}
	tm := NewTemplate(returnBytes(5, 0), nil, nil, options, goregister.Frame{})
	a, err := NewArena(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	b := NewBatch()
	mustAdd(t, b, tm, nil)
	mustAdd(t, b, tm, nil)
	b.Discard()
	// The discarded shares are returned: one Bind and Close then runs them.
	c, err := tm.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if runs.Load() != 1 {
		t.Fatalf("after Discard, Bind and Close: finalizers ran %d times, want 1", runs.Load())
	}
	// Close with a queued batch: the flush fails and releases the shares.
	fs2, runs2 := countingFinalizers()
	tm2 := NewTemplate(returnBytes(5, 0), nil, nil, CodeOptions{ABI: abi.C, Finalizers: fs2}, goregister.Frame{})
	mustAdd(t, b, tm2, nil)
	a.Close()
	if _, err := b.Flush(a); !errors.Is(err, ErrClosed) {
		t.Fatalf("flush after Close: %v", err)
	}
	c2, err := tm2.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	c2.Close()
	if runs2.Load() != 1 || b.Len() != 0 || b.Size() != 0 {
		t.Fatalf("after failed flush: finalizers %d, Len %d, Size %d", runs2.Load(), b.Len(), b.Size())
	}
	// A successful flush hands the shares to the Codes.
	fs3, runs3 := countingFinalizers()
	tm3 := NewTemplate(returnBytes(5, 0), nil, nil, CodeOptions{ABI: abi.C, Finalizers: fs3}, goregister.Frame{})
	a3, err := NewArena(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer a3.Close()
	mustAdd(t, b, tm3, nil)
	mustAdd(t, b, tm3, nil)
	codes, err := b.Flush(a3)
	if err != nil {
		t.Fatal(err)
	}
	codes[0].Close()
	if runs3.Load() != 0 {
		t.Fatal("finalizers ran with one Code open")
	}
	codes[1].Close()
	if runs3.Load() != 1 {
		t.Fatalf("finalizers ran %d times after both Codes closed", runs3.Load())
	}
}

// Go-managed templates are registered at Flush, and their pages stay.
func TestBatchGoManaged(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("Go-managed code is not supported on darwin yet")
	}
	a, err := NewArena(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	body := returnBytes(42, 8)
	managed := NewTemplate(body, nil, nil, CodeOptions{ABI: abi.C, GoManaged: true}, goregister.Frame{Name: "batch.test", CodeBytes: len(body), SP: []goregister.SPPoint{{PC: 0, Delta: 0}}, PointerFree: true})
	b := NewBatch()
	mustAdd(t, b, returnTemplate(100, 0, false), nil)
	mustAdd(t, b, managed, nil)
	mustAdd(t, b, returnTemplate(102, 0, false), nil)
	codes, err := b.Flush(a)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := codes[1].Call(); err != nil || got != 42 {
		t.Fatalf("managed code = %d, %v", got, err)
	}
	codes[0].Close()
	codes[1].Close()
	codes[2].Close()
	a.mu.Lock()
	free := 0
	for _, r := range a.free {
		free += r.pages
	}
	retained := len(a.mem)/a.page != free
	a.mu.Unlock()
	if !retained {
		t.Fatal("pages of Go-managed code were released")
	}
}

// Sealed Codes run on several goroutines while later batches are filled,
// flushed and earlier Codes closed, and the arena is closed under them.
func TestBatchConcurrent(t *testing.T) {
	batchTest(t, 8<<20, func(t *testing.T, a *Arena) {
		type entry struct {
			c *Code
			k uintptr
		}
		const slots = 128
		var table [slots]atomic.Pointer[entry]
		var serial atomic.Uint32
		var stop atomic.Bool
		var callers sync.WaitGroup
		for g := 0; g < 4; g++ {
			callers.Add(1)
			go func() {
				defer callers.Done()
				r := rand.New(rand.NewPCG(uint64(g), 1))
				for !stop.Load() {
					e := table[r.IntN(slots)].Load()
					if e == nil {
						continue
					}
					got, err := e.c.Call()
					if err != nil && !errors.Is(err, ErrClosed) {
						t.Errorf("call: %v", err)
						return
					}
					if err == nil && got != e.k {
						t.Errorf("returned %d, want %d", got, e.k)
						return
					}
				}
			}()
		}
		var binders sync.WaitGroup
		for g := 0; g < 3; g++ {
			binders.Add(1)
			go func() {
				defer binders.Done()
				r := rand.New(rand.NewPCG(uint64(g), 2))
				b := NewBatch()
				for round := 0; round < 150; round++ {
					var ks []uintptr
					for n := 0; n < 1+r.IntN(24); n++ {
						k := uintptr(1 + serial.Add(1)%2000)
						if _, err := b.Add(returnTemplate(uint16(k), r.IntN(120), false), nil); err != nil {
							t.Errorf("Add: %v", err)
							return
						}
						ks = append(ks, k)
					}
					codes, err := b.Flush(a)
					if err != nil {
						t.Errorf("Flush: %v", err)
						return
					}
					for i, c := range codes {
						if old := table[r.IntN(slots)].Swap(&entry{c, ks[i]}); old != nil {
							old.c.Close()
						}
					}
				}
			}()
		}
		binders.Wait()
		stop.Store(true)
		callers.Wait()
		for i := range table {
			if e := table[i].Swap(nil); e != nil {
				e.c.Close()
			}
		}
	})
}

// Closing the arena while another goroutine flushes ends every Flush in
// success or ErrClosed, never a half-bound batch.
func TestBatchConcurrentArenaClose(t *testing.T) {
	for round := 0; round < 20; round++ {
		a, err := NewArena(1 << 20)
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		for g := 0; g < 3; g++ {
			group.Add(1)
			go func() {
				defer group.Done()
				b := NewBatch()
				for i := 0; i < 20; i++ {
					for n := 0; n < 5; n++ {
						mustAdd(t, b, returnTemplate(uint16(100+n), 0, false), nil)
					}
					codes, err := b.Flush(a)
					if err != nil {
						if !errors.Is(err, ErrClosed) {
							t.Errorf("Flush: %v", err)
						}
						return
					}
					checkCalls(t, codes, nil)
					for _, c := range codes {
						c.Close()
					}
				}
			}()
		}
		a.Close()
		group.Wait()
	}
}

// A batch larger than its first chunk and several later chunks keeps every
// template in order, and a second round after Flush or Discard starts clean.
func TestBatchManyChunks(t *testing.T) {
	batchTest(t, 8<<20, func(t *testing.T, a *Arena) {
		b := NewBatch()
		const n = batchFirst + 2<<batchShift + 37
		for round := 0; round < 3; round++ {
			for i := 0; i < n; i++ {
				if got := mustAdd(t, b, returnTemplate(uint16(100+i%1000), 0, false), nil); got != i {
					t.Fatalf("round %d: Add returned %d, want %d", round, got, i)
				}
			}
			if b.Len() != n {
				t.Fatalf("Len %d, want %d", b.Len(), n)
			}
			if round == 1 {
				b.Discard()
				if b.Len() != 0 || b.Size() != 0 {
					t.Fatalf("after Discard: %d %d", b.Len(), b.Size())
				}
				continue
			}
			codes, err := b.Flush(a)
			if err != nil || len(codes) != n {
				t.Fatalf("Flush: %d codes, %v", len(codes), err)
			}
			for i, c := range codes {
				if got, err := c.Call(); err != nil || got != uintptr(100+i%1000) {
					t.Fatalf("round %d code %d = %d, %v", round, i, got, err)
				}
				c.Close()
			}
		}
	})
}
