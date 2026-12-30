//go:build ((linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)) || (darwin && arm64)) && go1.26 && !go1.28 && !nyanjit_no_split_prologue && !nyanjit_no_goregister

package compile_test

import (
	"math"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// CallResults of every result shape, on Code and on Callee, against a Go
// oracle (the function body is computed again in Go from the argument
// values) and, where they take it, Code.Call and CallPair.

var crUnmanaged = compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: crUnmanagedBytes}}

// crUnmanagedBytes is the stack an unmanaged entry may use: 240 bytes on
// 386, 640 elsewhere (the frame of sixteen integer results needs more than
// 240).
var crUnmanagedBytes = map[bool]int{true: 240, false: 640}[runtime.GOARCH == "386"]

var (
	crI8  = abi.Word{Kind: abi.WordSigned, Bits: 8}
	crU8  = abi.Word{Bits: 8}
	crI16 = abi.Word{Kind: abi.WordSigned, Bits: 16}
	crU16 = abi.Word{Bits: 16}
	crI32 = abi.Word{Kind: abi.WordSigned, Bits: 32}
	crU32 = abi.Word{Bits: 32}
)

// crValue is a raw argument: its bits, as the oracle and Words see them.
type crValue struct {
	w    abi.Word
	bits uint64
}

func (v crValue) word() any {
	switch {
	case v.w.Kind == abi.WordFloat && v.w.Bits == 32:
		return uint32(v.bits)
	case v.w.Kind == abi.WordFloat:
		return v.bits
	case v.w.Kind == abi.WordPointer:
		return uintptr(v.bits)
	}
	switch v.w.Bits {
	case 8:
		return uint8(v.bits)
	case 16:
		return uint16(v.bits)
	case 32:
		return uint32(v.bits)
	}
	return v.bits
}

// crExpect is the result word the function computes for v: an integer plus
// one, a float doubled, a pointer unchanged.
func crExpect(v crValue) uint64 {
	switch {
	case v.w.Kind == abi.WordFloat && v.w.Bits == 32:
		f := math.Float32frombits(uint32(v.bits))
		return uint64(math.Float32bits(f + f))
	case v.w.Kind == abi.WordFloat:
		f := math.Float64frombits(v.bits)
		return math.Float64bits(f + f)
	case v.w.Kind == abi.WordPointer:
		return v.bits
	}
	x := v.bits + 1
	if v.w.Bits < 64 {
		x &= 1<<v.w.Bits - 1
		if v.w.Kind == abi.WordSigned {
			x = uint64(int64(x<<(64-v.w.Bits)) >> (64 - v.w.Bits))
		}
	}
	return x
}

// crNative splits a result word of the oracle into the native words
// CallResults stores: sign or zero extended to the native word, two words
// for a 64-bit one on 386.
func crNative(w abi.Word, x uint64) []uintptr {
	if strconv.IntSize == 32 && w.Bits == 64 {
		return []uintptr{uintptr(uint32(x)), uintptr(x >> 32)}
	}
	if w.Kind == abi.WordFloat && w.Bits == 32 {
		return []uintptr{uintptr(uint32(x))}
	}
	if w.Kind != abi.WordFloat && w.Kind != abi.WordPointer && w.Bits < 64 {
		if w.Kind == abi.WordSigned {
			x = uint64(int64(x<<(64-w.Bits)) >> (64 - w.Bits))
		} else {
			x &= 1<<w.Bits - 1
		}
	}
	return []uintptr{uintptr(x)}
}

type crShape struct {
	name   string
	params []abi.Word
	order  []int // result j is the transform of parameter order[j]
}

var crShapes = []crShape{
	{"mixed5", []abi.Word{mrU64, mrF64, crI8, mrF32, mrPtr}, []int{3, 4, 2, 1, 0}},
	{"ints6", []abi.Word{mrU64, crI32, crU16, crI8, mrU64, crU8}, []int{5, 4, 3, 2, 1, 0, 0}},
	{"floats", []abi.Word{mrF64, mrF32, mrF64, mrF32, mrF64, mrF32}, []int{5, 4, 3, 2, 1, 0, 0, 3}},
	{"two", []abi.Word{mrU64, mrF32}, []int{1, 0}},
	{"narrow", []abi.Word{crI8, crU8, crI16, crU16, crI32, crU32}, []int{5, 4, 3, 2, 1, 0}},
	{"ptrs", []abi.Word{mrPtr, mrI64, mrPtr, mrF64}, []int{2, 3, 0, 1}},
}

// crManyInts is a shape of n integer results (the most each host's Go ABI
// returns in registers is crIntResults), taken from six parameters.
func crManyInts(n int) (params []abi.Word, order []int) {
	params = []abi.Word{mrU64, crI32, crU16, crI8, mrPtr, crU8}
	for i := range n {
		order = append(order, (i*5+1)%len(params))
	}
	return params, order
}

// crIntResults is the number of integer result registers nyanjit uses for a
// Go entry of several results on a host (abi.goIntegerResults; 9 words on
// 386's result area).
var crIntResults = map[string]int{"amd64": 7, "arm64": 9, "riscv64": 9, "ppc64le": 12, "loong64": 16, "386": 9}

var crValues = []uint64{0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0xffff, 0x7fffffff, 0xffffffff, 0x123456789abcdef0, ^uint64(0), 0x7ff0000000000001}

func crBuild(b *n.Builder, params []abi.Word, order []int) {
	vals := make([]n.Value, len(params))
	for i, w := range params {
		vals[i] = b.ParamWord(w)
	}
	var results []abi.Word
	var out []n.Value
	for _, k := range order {
		w := params[k]
		results = append(results, w)
		switch {
		case w.Kind == abi.WordFloat:
			out = append(out, b.FAdd(vals[k], vals[k]))
		case w.Kind == abi.WordPointer:
			out = append(out, vals[k])
		default:
			out = append(out, b.Add(vals[k], b.ConstBits(w.Bits, 1)))
		}
	}
	b.Results(results...)
	b.Return(out...)
}

func crBind(t *testing.T, pl mrPipeline, f compile.Func, params []abi.Word, order []int) *execution.Code {
	t.Helper()
	u, err := mrLower(t, pl, f, func(b *n.Builder) { crBuild(b, params, order) })
	if err != nil {
		t.Fatal(err)
	}
	template, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := template.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// TestCallResultsShapes: Go entries of 2 to 8 results of mixed integer,
// float, narrow and pointer words, managed and unmanaged, through
// Code.CallResults and Callee.CallResults, against the Go oracle.
func TestCallResultsShapes(t *testing.T) {
	shapes := slices.Clone(crShapes)
	for _, n := range []int{9, 12, 16} {
		if n <= crIntResults[runtime.GOARCH] {
			params, order := crManyInts(n)
			shapes = append(shapes, crShape{"ints" + strconv.Itoa(n), params, order})
		}
	}
	for _, shape := range shapes {
		for _, ctx := range []struct {
			name string
			f    compile.Func
		}{{"managed", mrManaged}, {"unmanaged", crUnmanaged}} {
			t.Run(shape.name+"/"+ctx.name, func(t *testing.T) {
				mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
					code := crBind(t, pl, ctx.f, shape.params, shape.order)
					defer code.Close()
					e, err := code.Callee()
					if err != nil {
						t.Fatal(err)
					}
					defer e.Release()
					for _, seed := range crValues {
						args := make([]crValue, len(shape.params))
						var words []any
						for i, w := range shape.params {
							args[i] = crValue{w, seed*uint64(i+1) ^ uint64(i)<<3}
							if w.Kind == abi.WordFloat && w.Bits == 32 {
								args[i].bits = uint64(uint32(args[i].bits))
							}
							if w.Kind == abi.WordPointer && strconv.IntSize == 32 {
								args[i].bits = uint64(uint32(args[i].bits))
							}
							words = append(words, args[i].word())
						}
						raw := execution.Words(words...)
						var want []uintptr
						for _, k := range shape.order {
							want = append(want, crNative(shape.params[k], crExpect(args[k]))...)
						}
						got := make([]uintptr, len(want))
						if err := code.CallResults(got, raw...); err != nil {
							t.Fatal(err)
						}
						viaCallee := make([]uintptr, len(want))
						if err := e.CallResults(viaCallee, raw...); err != nil {
							t.Fatal(err)
						}
						for i := range want {
							if got[i] != want[i] || viaCallee[i] != want[i] {
								t.Fatalf("seed %#x word %d: Code %#x, Callee %#x, want %#x", seed, i, got[i], viaCallee[i], want[i])
							}
						}
						if err := e.CallResults(got[:len(got)-1], raw...); err != execution.ErrResultWidth {
							t.Fatalf("short results: %v", err)
						}
						if err := e.CallResults(got, raw[:len(raw)-1]...); err != execution.ErrArity {
							t.Fatalf("short args: %v", err)
						}
						if _, err := e.Call(raw...); err != execution.ErrResultWidth {
							t.Fatalf("Call of several results: %v", err)
						}
					}
				})
			})
		}
	}
}

// TestCallResultsNoAllocs: Code.CallResults and Callee.CallResults of a Go
// entry of several results allocate nothing (the first through a
// non-uintptrescapes view: Callee), and Code.CallResults only for its own
// escaping slice.
func TestCallResultsNoAllocs(t *testing.T) {
	shape := crShapes[0]
	code := crBind(t, mrPipelines[0], mrManaged, shape.params, shape.order)
	defer code.Close()
	e, err := code.Callee()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Release()
	raw := execution.Words(uint64(1), uint64(math.Float64bits(1)), uint8(2), uint32(0x3f800000), uintptr(5))
	results := make([]uintptr, 5)
	if strconv.IntSize == 32 {
		raw = execution.Words(uint64(1), uint64(math.Float64bits(1)), uint8(2), uint32(0x3f800000), uintptr(5))
		results = make([]uintptr, 7)
	}
	if got := testing.AllocsPerRun(1000, func() { _ = e.CallResults(results, raw...) }); got != 0 {
		t.Errorf("Callee.CallResults: %v allocations", got)
	}
	if got := testing.AllocsPerRun(1000, func() { _ = e.CallResults(results, 1, 2, 3, 4, 5) }); got != 0 {
		t.Errorf("Callee.CallResults literal: %v allocations", got)
	}
	if got := testing.AllocsPerRun(1000, func() { _ = code.CallResults(results, raw...) }); got > 1 {
		t.Errorf("Code.CallResults: %v allocations; want at most its escaping slice", got)
	}
}

// TestCallResultsWorkspace: a Go entry of several results that needs a
// workspace gets one per call (the old reflection path refused it).
func TestCallResultsWorkspace(t *testing.T) {
	f := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackNoUse}}
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		u, err := mrLower(t, pl, f, func(b *n.Builder) {
			x := b.ParamWord(mrU64)
			var live []n.Value
			for i := range 48 {
				live = append(live, b.Mul(x, b.Const(uint64(i*7+3))))
			}
			sum := live[0]
			for _, v := range live[1:] {
				sum = b.Add(sum, v)
			}
			b.Results(mrU64, mrU64)
			b.Return(sum, b.Add(sum, b.Const(1)))
		})
		if err != nil {
			t.Fatal(err)
		}
		template, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := template.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer code.Close()
		var k uint64
		for i := range 48 {
			k += uint64(i*7 + 3)
		}
		results := make([]uintptr, 64/strconv.IntSize*2)
		for _, x := range []uint64{1, 5, 1 << 40} {
			if err := code.CallResults(results, execution.Words(x)...); err != nil {
				t.Fatal(err)
			}
			lo, hi := results[:len(results)/2], results[len(results)/2:]
			got := [2]uint64{execution.Wide(lo[0], lo[len(lo)-1]), execution.Wide(hi[0], hi[len(hi)-1])}
			if want := x * k; got[0] != want || got[1] != want+1 {
				t.Fatalf("x=%d: %#x %#x, want %#x", x, got[0], got[1], want)
			}
		}
	})
}

// TestCallResultsPairs: the two-word C result and a 64-bit result on
// every host, through CallResults against CallPair and Call.
func TestCallResultsPairs(t *testing.T) {
	// A one-word 64-bit result: two native words on 386.
	code := callEntry(t, 2, 1)
	e, err := code.Callee()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Release()
	r := make([]uintptr, 1)
	if err := e.CallResults(r, 41); err != nil || r[0] != 48 {
		t.Fatalf("one word: %v %v", r, err)
	}
	// A two-word C result (128-bit, 64-bit hosts).
	if strconv.IntSize != 64 {
		return
	}
	u := abi.Word{Bits: 64}
	b := n.NewBuilder()
	x := b.ParamWord(u)
	b.Results(u, u)
	b.Return(x, b.Add(x, b.Const(9)))
	prog, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, ctx := range []compile.Context{compile.ContextNative, compile.ContextGoManaged} {
		c, err := n.Compile(prog, compile.TargetSpec{}, compile.Func{ABI: abi.C, Context: ctx, AssumePointerFree: true,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}})
		if err != nil {
			t.Fatal(err)
		}
		ce, err := c.Callee()
		if err != nil {
			t.Fatal(err)
		}
		lo, hi, err := c.CallPair(30)
		if err != nil || lo != 30 || hi != 39 {
			t.Fatalf("CallPair %d %d %v", lo, hi, err)
		}
		res := make([]uintptr, 2)
		for _, f := range []func() error{func() error { return c.CallResults(res, 30) }, func() error { return ce.CallResults(res, 30) }} {
			res[0], res[1] = 0, 0
			if err := f(); err != nil || res[0] != lo || res[1] != hi {
				t.Fatalf("CallResults %v %v", res, err)
			}
		}
		if _, err := ce.Call(30); err != execution.ErrResultWidth {
			t.Fatalf("Call of a pair: %v", err)
		}
		ce.Release()
		c.Close()
	}
}

// TestCallResultsPanic: a Go panic under CallResults of a Go-managed entry of
// several results unwinds through the trampoline; the Code stays usable (the
// low words are compared: callPanicker returns a native word, so on 386 the
// high word of its 64-bit slot is not defined).
func TestCallResultsPanic(t *testing.T) {
	code := callManaged(t, "results-panic", func(b *n.Builder) {
		x := b.ParamNative()
		v := b.CallGo(b.ConstNative(uint64(reflect.ValueOf(callPanicker).Pointer())), x)
		b.Results(mrU64, mrU64)
		b.Return(v, b.Add(v, b.Const(1)))
	})
	e := mustCallee(t, code)
	defer e.Release()
	results := make([]uintptr, 64/strconv.IntSize*2)
	for range 3 {
		func() {
			defer func() {
				if v := recover(); v != "boom" {
					t.Fatalf("recovered %v", v)
				}
			}()
			e.CallResults(results, 13)
			t.Fatal("no panic")
		}()
		if err := e.CallResults(results, 4); err != nil || results[0] != 5 || results[len(results)/2] != 6 {
			t.Fatalf("after the panic: %v, %v", results, err)
		}
	}
}
