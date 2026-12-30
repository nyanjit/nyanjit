//go:build linux || (darwin && arm64)

package integration

import (
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/nyanjit/nyanjit"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/ir"
)

// Faulting accesses resumed by the test signal handler
// (compile/testdata/faulthandler), on every target: each case runs on an
// accessible address and on one whose access faults, at both tiers, in
// several contexts, sealed and streamed.

type faultCase struct {
	name  string
	build func(b *nyanjit.Builder)
	// args gives the case's arguments for an accessible (good) or a
	// faulting run, from the two pages.
	args func(good bool, page, guard uintptr) []uint64
	// want is the result.
	want func(good bool, args []uint64, page, guard uintptr) uint64
	// address is the fault address the handler must see, or 0.
	address func(page, guard uintptr) uintptr
	// vector cases need native vectors.
	vector bool
}

const (
	faultWord0 = 0x1122334455667788
	faultWord1 = 0x0102030405060708
)

// faultPressure live values cross the access in the pressure case, more
// than the allocatable registers, so some live in stack slots at the fault.
const faultPressure = 30

func plainArgs(good bool, page, guard uintptr) []uint64 {
	if good {
		return []uint64{uint64(page), 5, 7}
	}
	return []uint64{uint64(guard), 5, 7}
}

func guardAddress(page, guard uintptr) uintptr { return guard }

var faultCases = []faultCase{
	{name: "load", build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x, y := b.Add(a, b.Const(1)), b.Mul(c, b.Const(3))
		h := b.NewLabel()
		v := b.Load64(addr)
		b.OnFault(h)
		b.Return(b.Add(v, b.Add(x, y)))
		b.Bind(h)
		b.Return(b.Add(b.Mul(x, b.Const(1000)), y))
	}, args: plainArgs, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return faultWord0 + args[1] + 1 + 3*args[2]
		}
		return (args[1]+1)*1000 + 3*args[2]
	}, address: guardAddress},
	{name: "store", build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x, y := b.Add(a, b.Const(1)), b.Mul(c, b.Const(3))
		h := b.NewLabel()
		b.Store64(b.Add(addr, b.ConstNative(8)), x)
		b.OnFault(h)
		b.Return(b.Load64(b.Add(addr, b.ConstNative(8))))
		b.Bind(h)
		b.Return(b.Add(b.Mul(y, b.Const(7)), x))
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page), 5, 7}
		}
		return []uint64{uint64(guard - 8), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return args[1] + 1
		}
		return 21*args[2] + args[1] + 1
	}, address: guardAddress},
	{name: "narrow", build: func(b *nyanjit.Builder) {
		// Every narrow width, loads and stores, each guarded.
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x := b.Add(a, c)
		h := b.NewLabel()
		v8 := b.Load8(addr)
		b.OnFault(h)
		v16 := b.Load16(b.Add(addr, b.ConstNative(2)))
		b.OnFault(h)
		v32 := b.Load32(b.Add(addr, b.ConstNative(4)))
		b.OnFault(h)
		b.Store8(b.Add(addr, b.ConstNative(16)), b.CastUnsigned(x, 8))
		b.OnFault(h)
		b.Store16(b.Add(addr, b.ConstNative(18)), b.CastUnsigned(x, 16))
		b.OnFault(h)
		b.Store32(b.Add(addr, b.ConstNative(20)), b.CastUnsigned(x, 32))
		b.OnFault(h)
		s := b.Add(b.CastUnsigned(v8, 64), b.CastUnsigned(v16, 64))
		b.Return(b.Add(s, b.Add(b.CastUnsigned(v32, 64), b.Load64(b.Add(addr, b.ConstNative(16))))))
		b.Bind(h)
		b.Return(b.Mul(x, b.Const(11)))
	}, args: plainArgs, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		x := args[1] + args[2]
		if good {
			stored := x&0xff | 0x77<<8 | (x&0xffff)<<16 | (x&0xffffffff)<<32
			return 0x88 + 0x5566 + 0x11223344 + stored
		}
		return 11 * x
	}, address: guardAddress},
	{name: "crossing", build: func(b *nyanjit.Builder) {
		// A 32-bit load whose last bytes lie in the inaccessible page.
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x := b.Add(a, c)
		h := b.NewLabel()
		v := b.Load32(addr)
		b.OnFault(h)
		b.Return(b.Add(b.CastUnsigned(v, 64), x))
		b.Bind(h)
		b.Return(b.Sub(x, b.Const(1)))
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page), 5, 7}
		}
		return []uint64{uint64(guard - 2), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return 0x55667788 + args[1] + args[2]
		}
		return args[1] + args[2] - 1
	}},
	{name: "legalized", build: func(b *nyanjit.Builder) {
		// The crossing load in a function whose vector operation sends it
		// through vector legalization, whose narrow fallback would split
		// the unaligned load on riscv64, loong64 and ppc64le.
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x := b.Add(b.ExtractLane(b.Splat(ir.Vec(2, 64), a), 1), c)
		h := b.NewLabel()
		v := b.Load32(addr)
		b.OnFault(h)
		b.Return(b.Add(b.CastUnsigned(v, 64), x))
		b.Bind(h)
		b.Return(b.Sub(x, b.Const(1)))
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page + 1), 5, 7}
		}
		return []uint64{uint64(guard - 2), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return 0x44556677 + args[1] + args[2]
		}
		return args[1] + args[2] - 1
	}},
	{name: "pressure", build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		var live [faultPressure]nyanjit.Value
		for k := range live {
			live[k] = b.Add(b.Mul(a, b.Const(uint64(k+2))), c)
		}
		h := b.NewLabel()
		v := b.Load64(addr)
		b.OnFault(h)
		sum := v
		for k := range live {
			sum = b.Add(sum, live[k])
		}
		b.Return(sum)
		b.Bind(h)
		sum = b.Const(0)
		for k := range live {
			sum = b.Add(b.Mul(sum, b.Const(3)), live[k])
		}
		b.Return(sum)
	}, args: plainArgs, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		a, c := args[1], args[2]
		sum := uint64(0)
		if good {
			sum = faultWord0
			for k := range faultPressure {
				sum += a*uint64(k+2) + c
			}
			return sum
		}
		for k := range faultPressure {
			sum = sum*3 + a*uint64(k+2) + c
		}
		return sum
	}, address: guardAddress},
	{name: "var", build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		v := b.Var(a)
		b.Set(v, b.Add(b.Get(v), c))
		h := b.NewLabel()
		x := b.Load64(addr)
		b.OnFault(h)
		b.Set(v, b.Add(b.Get(v), x))
		b.Return(b.Get(v))
		b.Bind(h)
		b.Return(b.Mul(b.Get(v), b.Const(5)))
	}, args: plainArgs, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return args[1] + args[2] + faultWord0
		}
		return (args[1] + args[2]) * 5
	}, address: guardAddress},
	{name: "vector", vector: true, build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x := b.Add(a, c)
		h := b.NewLabel()
		v := b.VLoad(ir.Vec(2, 64), addr)
		b.OnFault(h)
		b.Return(b.Add(b.ExtractLane(v, 1), x))
		b.Bind(h)
		b.Return(b.Sub(x, b.Const(9)))
	}, args: plainArgs, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return faultWord1 + args[1] + args[2]
		}
		return args[1] + args[2] - 9
	}, address: guardAddress},
	{name: "vstore", vector: true, build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x := b.Add(a, c)
		h := b.NewLabel()
		v := b.VLoad(ir.Vec(2, 64), b.Sub(addr, b.ConstNative(16)))
		b.VStore(addr, v)
		b.OnFault(h)
		b.Return(b.Add(b.Load64(addr), x))
		b.Bind(h)
		b.Return(b.Mul(x, b.Const(13)))
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page + 16), 5, 7}
		}
		return []uint64{uint64(guard), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return faultWord0 + args[1] + args[2]
		}
		return (args[1] + args[2]) * 13
	}, address: guardAddress},
	{name: "shared", build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		x := b.Add(a, b.Const(2))
		h := b.NewLabel()
		v := b.Load64(b.Sub(addr, b.ConstNative(8)))
		b.OnFault(h)
		w := b.Load64(addr)
		b.OnFault(h)
		b.Return(b.Add(b.Add(v, w), b.Add(x, c)))
		b.Bind(h)
		b.Return(b.Mul(x, c))
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page + 8), 5, 7}
		}
		return []uint64{uint64(guard), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		if good {
			return faultWord0 + faultWord1 + args[1] + 2 + args[2]
		}
		return (args[1] + 2) * args[2]
	}, address: guardAddress},
	{name: "loop", build: func(b *nyanjit.Builder) {
		addr, n, c := b.ParamNative(), b.Param(), b.Param()
		i, acc := b.Var(b.Const(0)), b.Var(c)
		head, done, h := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(head)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		v := b.Load64(b.Add(addr, b.CastNative(b.Mul(b.Get(i), b.Const(8)))))
		b.OnFault(h)
		b.Set(acc, b.Add(b.Get(acc), v))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(head)
		b.Bind(done)
		b.Return(b.Get(acc))
		b.Bind(h)
		b.Return(b.Add(b.Mul(b.Get(i), b.Const(1000003)), b.Get(acc)))
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page), 512, 7}
		}
		return []uint64{uint64(page), 600, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		// Words 0 to 2 hold faultWord0, faultWord1 and faultWord0, the
		// others their index.
		sum := args[2] + 511*512/2 - 3 + 2*faultWord0 + faultWord1
		if good {
			return sum
		}
		return 512*1000003 + sum
	}, address: guardAddress},
	{name: "stub", build: func(b *nyanjit.Builder) {
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		var live [20]nyanjit.Value
		for k := range live {
			live[k] = b.Add(b.Mul(a, b.Const(uint64(k+2))), c)
		}
		h := b.NewLabel()
		v := b.Load64(b.Sub(addr, b.ConstNative(8)))
		b.OnFault(h)
		var extra [12]nyanjit.Value
		for k := range extra {
			extra[k] = b.Mul(v, b.Const(uint64(k+5)))
		}
		w := b.Load64(addr)
		b.OnFault(h)
		sum := w
		for k := range extra {
			sum = b.Add(sum, extra[k])
		}
		for k := range live {
			sum = b.Add(sum, live[k])
		}
		b.Return(sum)
		b.Bind(h)
		sum = b.Const(0)
		for k := range live {
			sum = b.Add(b.Mul(sum, b.Const(3)), live[k])
		}
		b.Return(sum)
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page + 8), 5, 7}
		}
		return []uint64{uint64(guard), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		a, c := args[1], args[2]
		sum := uint64(0)
		if good {
			sum = faultWord1
			for k := range 12 {
				sum += faultWord0 * uint64(k+5)
			}
			for k := range 20 {
				sum += a*uint64(k+2) + c
			}
			return sum
		}
		for k := range 20 {
			sum = sum*3 + a*uint64(k+2) + c
		}
		return sum
	}, address: guardAddress},
	{name: "address", build: func(b *nyanjit.Builder) {
		// The handler reads the fault address, and its edges move values.
		addr, a, c := b.ParamNative(), b.Param(), b.Param()
		var live [12]nyanjit.Value
		for k := range live {
			live[k] = b.Add(b.Mul(a, b.Const(uint64(k+2))), c)
		}
		h := b.NewLabel()
		v := b.Load64(b.Sub(addr, b.ConstNative(8)))
		b.OnFault(h)
		var extra [12]nyanjit.Value
		for k := range extra {
			extra[k] = b.Mul(v, b.Const(uint64(k+5)))
		}
		w := b.Load64(addr)
		b.OnFault(h)
		sum := w
		for k := range extra {
			sum = b.Add(sum, extra[k])
		}
		b.Return(sum)
		b.Bind(h)
		fa := b.FaultAddress()
		sum = b.CastUnsigned(fa, 64)
		for k := range live {
			sum = b.Add(b.Mul(sum, b.Const(3)), live[k])
		}
		b.Return(sum)
	}, args: func(good bool, page, guard uintptr) []uint64 {
		if good {
			return []uint64{uint64(page + 8), 5, 7}
		}
		return []uint64{uint64(guard), 5, 7}
	}, want: func(good bool, args []uint64, page, guard uintptr) uint64 {
		a, c := args[1], args[2]
		if good {
			sum := uint64(faultWord1)
			for k := range 12 {
				sum += faultWord0 * uint64(k+5)
			}
			return sum
		}
		sum := uint64(guard)
		for k := range 12 {
			sum = sum*3 + a*uint64(k+2) + c
		}
		return sum
	}, address: guardAddress},
}

// faultSink keeps the Go fault's load.
var faultSink byte

// faultVectors reports whether the target lowers 128-bit vectors natively,
// which a faulting vector access needs.
func faultVectors() bool {
	switch runtime.GOARCH {
	case "arm64", "amd64", "loong64", "ppc64le":
		return true
	}
	return false
}

// faultFuncs are the contexts the cases run in.
func faultFuncs() []compile.Func {
	return []compile.Func{
		{ABI: abi.C},
		{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 2048}},
		{ABI: abi.Go},
	}
}

// resetFaultPage writes the page's known words.
func resetFaultPage(mem []byte) {
	for k := range 512 {
		binary.LittleEndian.PutUint64(mem[8*k:], uint64(k))
	}
	binary.LittleEndian.PutUint64(mem, faultWord0)
	binary.LittleEndian.PutUint64(mem[8:], faultWord1)
	binary.LittleEndian.PutUint64(mem[16:], faultWord0)
}

// callFault calls code with args and returns its 64-bit result.
func callFault(code *execution.Code, args []uint64) (uint64, error) {
	// The first argument is the native address.
	words := []any{uintptr(args[0])}
	for _, a := range args[1:] {
		words = append(words, a)
	}
	if unsafe.Sizeof(uintptr(0)) == 4 {
		lo, hi, err := code.CallPair(execution.Words(words...)...)
		return uint64(lo) | uint64(hi)<<32, err
	}
	got, err := code.Call(execution.Words(words...)...)
	return uint64(got), err
}

// lowerFaultCase builds c sealed or streamed, for target and f.
func lowerFaultCase(target compile.Target, f compile.Func, c *faultCase, stream bool) (*compile.Unit, error) {
	if stream {
		b := nyanjit.NewBuilderFor(target, f)
		c.build(b)
		return b.Lower()
	}
	b := nyanjit.NewBuilder()
	c.build(b)
	p, err := b.Finish()
	if err != nil {
		return nil, err
	}
	return compile.Lower(target, p, f)
}

func TestFaultAccess(t *testing.T) {
	requireForeign(t)

	h := faulthandler.Install(t)
	defer h.Report(t)
	mem, page, guard := faulthandler.Pages(t)
	var loadCode *execution.Code
	var loadRemove func()
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for fi, f := range faultFuncs() {
			for _, stream := range []bool{false, true} {
				for ci := range faultCases {
					c := &faultCases[ci]
					name := fmt.Sprintf("%v/f%d/stream=%v/%s", tier, fi, stream, c.name)
					unit, err := lowerFaultCase(target, f, c, stream)
					// A TierBaseline Stream scalarizes vectors lane by lane,
					// which splits the access.
					if c.vector && (!faultVectors() || stream && tier == compile.TierBaseline || faultAllocationCheck) {
						if !errors.Is(err, compile.ErrUnsupported) {
							t.Errorf("%s: got %v, want ErrUnsupported for a split vector access", name, err)
						}
						continue
					}
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					table, err := unit.FaultTable()
					if err != nil || len(table.Entries) == 0 {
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
					entry, err := code.EntryAddress()
					if err != nil {
						t.Fatal(err)
					}
					remove := h.Add(t, table, entry)
					for _, good := range []bool{true, false} {
						resetFaultPage(mem)
						args := c.args(good, page, guard)
						before := h.Resumes()
						got, err := callFault(code, args)
						resumed := h.Resumes() - before
						if want := c.want(good, args, page, guard); err != nil || got != want {
							t.Errorf("%s(good %v) = %#x, %v; want %#x", name, good, got, err, want)
						}
						switch {
						case good && resumed != 0:
							t.Errorf("%s: %d resumes on the accessible address", name, resumed)
						case !good && resumed != 1:
							t.Errorf("%s: %d resumes on the faulting address", name, resumed)
						case !good && c.address != nil && uintptr(h.LastAddress()) != c.address(page, guard):
							t.Errorf("%s: fault address %#x, want %#x", name, h.LastAddress(), c.address(page, guard))
						}
						if !good && resumed == 1 {
							h.Note(t, faulthandler.Guard, name)
						}
					}
					if c.name == "load" && tier == compile.TierBaseline && fi == 1 && !stream {
						loadCode, loadRemove = code, remove
						continue
					}
					remove()
					code.Close()
				}
			}
		}
	}
	// Concurrent faults on several threads.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range 2000 {
				a := uint64(g*10000 + k)
				got, err := callFault(loadCode, []uint64{uint64(guard), a, 3})
				if err != nil || got != (a+1)*1000+9 {
					t.Errorf("goroutine %d: got %#x, %v", g, got, err)
					return
				}
			}
		}()
	}
	wg.Wait()
	loadRemove()
	loadCode.Close()
	// A fault elsewhere reaches Go's handler: a panic under SetPanicOnFault.
	old := debug.SetPanicOnFault(true)
	defer debug.SetPanicOnFault(old)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Go's fault did not panic")
			}
		}()
		faultSink = mem[4096]
	}()
}

// checkFaultFrames checks that the frame table is defined at every access
// and fault target, where it is available.
func checkFaultFrames(t *testing.T, name string, unit *compile.Unit, table compile.FaultTable, f compile.Func) {
	t.Helper()
	ft, err := unit.FrameTable()
	if err != nil {
		if f.Context == compile.ContextForeign {
			t.Errorf("%s: FrameTable: %v", name, err)
		}
		return
	}
	row := func(at int) compile.FrameRow {
		r := ft.Rows[0]
		for _, x := range ft.Rows {
			if x.Offset <= at {
				r = x
			}
		}
		return r
	}
	for _, e := range table.Entries {
		if e.Start >= e.End || e.End > ft.CodeBytes || e.Target >= ft.CodeBytes {
			t.Errorf("%s: entry %+v outside the code (%d bytes)", name, e, ft.CodeBytes)
		}
		for _, at := range []int{e.Start, e.End - 1, e.Target} {
			if row(at).Undefined {
				t.Errorf("%s: no frame row at %d of entry %+v", name, at, e)
			}
		}
	}
	for k := 1; k < len(table.Entries); k++ {
		if table.Entries[k].Start < table.Entries[k-1].End {
			t.Errorf("%s: entries overlap: %+v", name, table.Entries)
		}
	}
}
