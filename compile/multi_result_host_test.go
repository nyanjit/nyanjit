//go:build (linux || (darwin && arm64)) && go1.26 && !go1.28 && !nyanjit_no_split_prologue

package compile_test

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"reflect"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irconform"
	"github.com/nyanjit/nyanjit/ir"
)

// Several result words at Go-ABI boundaries (R3 stage 3): Go callers of
// generated functions, Go calls from them, and calls between them, in the
// three pipelines.

type mrPipeline struct {
	name string
	tier compile.Tier
	ssa  bool
}

var mrPipelines = []mrPipeline{{"baseline", compile.TierBaseline, false}, {"optimized", compile.TierOptimized, false}, {"ssa", compile.TierOptimized, true}}

var (
	mrNative  = ir.NativeWidth
	mrI64     = abi.Word{Kind: abi.WordSigned, Bits: 64}
	mrU64     = abi.Word{Bits: 64}
	mrPtr     = abi.Word{Kind: abi.WordPointer, Bits: ir.NativeWidth}
	mrInt     = abi.Word{Kind: abi.WordSigned, Bits: ir.NativeWidth}
	mrUint    = abi.Word{Bits: ir.NativeWidth}
	mrF64     = abi.Word{Kind: abi.WordFloat, Bits: 64}
	mrF32     = abi.Word{Kind: abi.WordFloat, Bits: 32}
	mrManaged = compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
)

// mrSkip reports whether pipeline pl keeps one result word on this host:
// the SSA pipeline lowers several only on 64-bit targets.
func mrSkip(pl mrPipeline) bool { return pl.ssa && runtime.GOARCH == "386" }

// mrLower builds a function with build and lowers it in pipeline pl.
func mrLower(t *testing.T, pl mrPipeline, f compile.Func, build func(b *n.Builder)) (*compile.Unit, error) {
	t.Helper()
	if pl.ssa {
		compile.WithSSAPipeline(t)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: pl.tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return compile.Lower(target, p, f)
}

// mrBind lowers and binds a function with bindings and sets fptr to it.
func mrBind(t *testing.T, pl mrPipeline, bindings map[string]uint64, fptr any, build func(b *n.Builder)) {
	t.Helper()
	u, err := mrLower(t, pl, mrManaged, build)
	if err != nil {
		t.Fatal(err)
	}
	template, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := template.Bind(bindings)
	if err != nil {
		t.Fatal(err)
	}
	if err := code.Func(fptr); err != nil {
		t.Fatal(err)
	}
}

func mrAddress(fn any) uint64 { return uint64(reflect.ValueOf(fn).Pointer()) }

func mrPipelineRun(t *testing.T, run func(t *testing.T, pl mrPipeline)) {
	for _, pl := range mrPipelines {
		t.Run(pl.name, func(t *testing.T) {
			if mrSkip(pl) {
				t.Skip("the SSA pipeline keeps one result word on 386")
			}
			run(t, pl)
		})
	}
}

//go:noinline
func mrDivide(a, b int64) (int64, error) {
	if b == 0 {
		return -1, fmt.Errorf("divide %d by zero", a)
	}
	return a / b, nil
}

func TestMultiResultAcceptance(t *testing.T) {
	// An unused 32-bit parameter still lives in its ABI0 home on 386.
	// A 64-bit reload would include the following argument in the high half.
	t.Run("inferredIncoming", func(t *testing.T) {
		mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
			var f func(uint32, uint32) (uint64, uint32)
			mrBind(t, pl, nil, &f, func(b *n.Builder) {
				x, flag := b.ParamBits(32), b.ParamBits(32)
				wide := b.NewLabel()
				b.Branch(b.IsZero(flag), wide)
				b.Return(x, flag)
				b.Bind(wide)
				b.Return(b.Const(1<<40), flag)
			})
			if x, y := f(0x80000001, 0xabcdef01); x != 0x80000001 || y != 0xabcdef01 {
				t.Fatalf("narrow return: %#x, %#x", x, y)
			}
			if x, y := f(9, 0); x != 1<<40 || y != 0 {
				t.Fatalf("wide return: %#x, %#x", x, y)
			}
		})
	})
	// A return on the other path sets the ABI widths. Exercise 386 ABI0's
	// split 64-bit slot, whole word and shared half-word slots together.
	t.Run("inferredWidths", func(t *testing.T) {
		mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
			var f func(uint32) (uint64, uint32, uint16, uint8)
			mrBind(t, pl, nil, &f, func(b *n.Builder) {
				x := b.ParamBits(32)
				wide := b.NewLabel()
				b.Branch(b.IsZero(x), wide)
				y := b.Add(b.CastUnsigned(x, 8), b.ConstBits(8, 1))
				b.Return(y, y, y, b.ConstBits(8, 0x57))
				b.Bind(wide)
				b.Return(b.Const(0xfedcba9876543210), b.ConstBits(32, 0x12345678), b.ConstBits(16, 0x3456), b.ConstBits(8, 0x78))
			})
			for _, x := range []uint32{0, 0xabcdefff, 0xffff, 0x1234} {
				a, b, c, d := f(x)
				got := [4]uint64{a, uint64(b), uint64(c), uint64(d)}
				y := uint64(uint8(x + 1))
				want := [4]uint64{y, y, y, 0x57}
				if x == 0 {
					want = [4]uint64{0xfedcba9876543210, 0x12345678, 0x3456, 0x78}
				}
				if got != want {
					t.Fatalf("x %#x: got %x want %x", x, got, want)
				}
			}
		})
	})
	// nyancc's two reports: a Go-ABI function returning two 64-bit words,
	// and a Go call returning two.
	u := abi.Word{Bits: 64}
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		var fa func(uint64, uint64) (uint64, uint64)
		mrBind(t, pl, nil, &fa, func(b *n.Builder) {
			x, y := b.ParamWord(u), b.ParamWord(u)
			b.Results(u, u)
			b.Return(x, b.Add(x, y))
		})
		if lo, hi := fa(3, 4); lo != 3 || hi != 7 {
			t.Fatalf("A: (%d, %d)", lo, hi)
		}
		var fb func(uint64) uint64
		mrBind(t, pl, map[string]uint64{"pair": mrAddress(fa)}, &fb, func(b *n.Builder) {
			x := b.ParamWord(u)
			v := b.Call(abi.Go, b.CastNative(b.Symbol("pair")), abi.Signature{Params: []abi.Word{u, u}, Results: []abi.Word{u, u}}, x, b.Const(10))
			b.Return(b.Sub(v[1], v[0]))
		})
		if got := fb(5); got != 10 {
			t.Fatalf("B: %d", got)
		}
	})
}

// TestMultiResultError calls a Go helper returning (int64, error) and
// returns its words to a Go caller, with nil and non-nil errors allocated on
// each call, while the collector runs.
func TestMultiResultError(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()
	defer func() { close(stop); wg.Wait() }()
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		var fn func(int64, int64) (int64, error)
		mrBind(t, pl, map[string]uint64{"divide": mrAddress(mrDivide)}, &fn, func(b *n.Builder) {
			x, y := b.ParamWord(mrI64), b.ParamWord(mrI64)
			b.Results(mrI64, mrPtr, mrPtr)
			v := b.Call(abi.Go, b.CastNative(b.Symbol("divide")), abi.Signature{Params: []abi.Word{mrI64, mrI64}, Results: []abi.Word{mrI64, mrPtr, mrPtr}}, x, y)
			b.Return(b.Add(v[0], b.Const(1)), v[1], v[2])
		})
		for i := range 2000 {
			a := int64(i*7 - 3000)
			d := int64(i % 5)
			got, err := fn(a, d)
			if d == 0 {
				if err == nil || got != 0 || err.Error() != fmt.Sprintf("divide %d by zero", a) {
					t.Fatalf("fn(%d, 0) = %d, %v", a, got, err)
				}
				continue
			}
			if err != nil || got != a/d+1 {
				t.Fatalf("fn(%d, %d) = %d, %v", a, d, got, err)
			}
		}
	})
}

var mrSentinel = errors.New("mr sentinel")

// TestMultiResultGlobalError returns a Go global error's two words, loaded
// in generated code, and a nil error as two zero words.
func TestMultiResultGlobalError(t *testing.T) {
	address := uintptr(unsafe.Pointer(&mrSentinel))
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		var fn func(uint64) (uint64, error)
		mrBind(t, pl, nil, &fn, func(b *n.Builder) {
			x := b.ParamWord(mrU64)
			b.Results(mrU64, mrPtr, mrPtr)
			fail := b.NewLabel()
			b.Branch(b.IsZero(x), fail)
			b.Return(x, b.ConstBits(mrNative, 0), b.ConstBits(mrNative, 0))
			b.Bind(fail)
			base := b.ConstNative(uint64(address))
			b.Return(b.Const(0), loadNative(b, base), loadNative(b, b.Add(base, b.ConstNative(uint64(unsafe.Sizeof(uintptr(0)))))))
		})
		if v, err := fn(9); v != 9 || err != nil {
			t.Fatalf("fn(9) = %d, %v", v, err)
		}
		if v, err := fn(0); v != 0 || err != mrSentinel {
			t.Fatalf("fn(0) = %d, %v", v, err)
		}
	})
}

//go:noinline
func mrMixed(x float64, n int64, y float32) (float64, int64, float32) {
	return x * 2, n + 1, y / 2
}

// TestMultiResultFloats passes float, integer and float32 words in and out
// of a Go call, and returns them in another order, which takes other
// registers.
func TestMultiResultFloats(t *testing.T) {
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		var fn func(float64, int64, float32) (float32, int64, float64)
		mrBind(t, pl, map[string]uint64{"mixed": mrAddress(mrMixed)}, &fn, func(b *n.Builder) {
			x, k, y := b.ParamWord(mrF64), b.ParamWord(mrI64), b.ParamWord(mrF32)
			b.Results(mrF32, mrI64, mrF64)
			sig := abi.Signature{Params: []abi.Word{mrF64, mrI64, mrF32}, Results: []abi.Word{mrF64, mrI64, mrF32}}
			v := b.Call(abi.Go, b.CastNative(b.Symbol("mixed")), sig, x, k, y)
			b.Return(v[2], b.Mul(v[1], b.Const(3)), b.FAdd(v[0], b.ConstBits(64, math.Float64bits(0.5))))
		})
		for _, c := range []struct {
			x float64
			k int64
			y float32
		}{{1.25, 4, 3}, {-7.5, -2, 0.25}, {math.Inf(1), 0, -8}} {
			a, m, z := fn(c.x, c.k, c.y)
			if a != c.y/2 || m != (c.k+1)*3 || z != c.x*2+0.5 {
				t.Fatalf("fn(%v, %d, %v) = %v, %d, %v", c.x, c.k, c.y, a, m, z)
			}
		}
	})
}

type mrRecord struct {
	A int64
	B float64
	C int32
}

//go:noinline
func mrMakeRecord(a int64) (mrRecord, float32, int64) {
	return mrRecord{A: a, B: float64(a) / 4, C: int32(-a)}, float32(a) * 2, a + 100
}

// TestMultiResultAggregates passes strings, slices, interfaces and structs
// by value: their words in Go's register order.
func TestMultiResultAggregates(t *testing.T) {
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		var str func(string) (string, int)
		mrBind(t, pl, nil, &str, func(b *n.Builder) {
			// A string's length is a WordUnsigned word (WordsOf).
			p, l := b.ParamWord(mrPtr), b.ParamWord(mrUint)
			b.Results(mrPtr, mrUint, mrInt)
			b.Return(p, b.Sub(l, b.ConstBits(mrNative, 1)), l)
		})
		if s, k := str("hello"); s != "hell" || k != 5 {
			t.Fatalf("str = %q, %d", s, k)
		}
		var slice func([]byte) ([]byte, uint)
		mrBind(t, pl, nil, &slice, func(b *n.Builder) {
			p, l, c := b.ParamWord(mrPtr), b.ParamWord(mrUint), b.ParamWord(mrUint)
			b.Results(mrPtr, mrUint, mrUint, mrUint)
			b.Return(p, b.Sub(l, b.ConstBits(mrNative, 1)), c, l)
		})
		buf := make([]byte, 6, 16)
		buf[0] = 42
		if out, k := slice(buf); len(out) != 5 || cap(out) != 16 || out[0] != 42 || k != 6 || &out[0] != &buf[0] {
			t.Fatalf("slice = %v (cap %d), %d", out, cap(out), k)
		}
		var iface func(any) (any, any)
		mrBind(t, pl, nil, &iface, func(b *n.Builder) {
			tp, data := b.ParamWord(mrPtr), b.ParamWord(mrPtr)
			b.Results(mrPtr, mrPtr, mrPtr, mrPtr)
			b.Return(b.ConstBits(mrNative, 0), b.ConstBits(mrNative, 0), tp, data)
		})
		if a, c := iface(&mrRecord{A: 3}); a != nil || c.(*mrRecord).A != 3 {
			t.Fatalf("iface = %v, %v", a, c)
		}
		var record func(int64) (int64, mrRecord, float32)
		mrBind(t, pl, map[string]uint64{"make": mrAddress(mrMakeRecord)}, &record, func(b *n.Builder) {
			x := b.ParamWord(mrI64)
			i32 := abi.Word{Kind: abi.WordSigned, Bits: 32}
			sig := abi.Signature{Params: []abi.Word{mrI64}, Results: []abi.Word{mrI64, mrF64, i32, mrF32, mrI64}}
			v := b.Call(abi.Go, b.CastNative(b.Symbol("make")), sig, x)
			b.Results(mrI64, mrI64, mrF64, i32, mrF32)
			b.Return(v[4], v[0], v[1], v[2], v[3])
		})
		if k, r, f := record(12); k != 112 || r != (mrRecord{12, 3, -12}) || f != 24 {
			t.Fatalf("record = %d, %+v, %v", k, r, f)
		}
	})
	// Types with no word form, and bools, are no Func signature.
	u, err := mrLower(t, mrPipelines[0], mrManaged, func(b *n.Builder) {
		b.ParamWord(mrI64)
		b.ParamWord(mrI64)
		b.Return(b.Const(0))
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
	var array func([2]int64) uint64
	var flag func(bool, int64) uint64
	var signed func(int64, uint64) uint64
	for _, fptr := range []any{&array, &flag, &signed} {
		if err := code.Func(fptr); !errors.Is(err, execution.ErrSignature) {
			t.Errorf("Func(%T) = %v", fptr, err)
		}
	}
	var ok func(int64, int64) uint64
	if err := code.Func(&ok); err != nil {
		t.Fatal(err)
	}
}

// TestMultiResultBindGroup calls between generated functions of several
// results, and Bind refuses a call whose signature differs in a count or a
// kind.
func TestMultiResultBindGroup(t *testing.T) {
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		lower := func(build func(b *n.Builder)) *execution.Template {
			u, err := mrLower(t, pl, mrManaged, build)
			if err != nil {
				t.Fatal(err)
			}
			template, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			return template
		}
		// split(x, depth) = (x/2, x%2, depth) through depth recursive calls.
		split := lower(func(b *n.Builder) {
			x, depth := b.ParamWord(mrU64), b.ParamWord(mrU64)
			b.Results(mrU64, mrU64, mrI64)
			deeper := b.NewLabel()
			b.Branch(b.Compare(depth, ir.BranchNotEqual, b.Const(0)), deeper)
			b.Return(b.ShiftRight(x, 1), b.And(x, b.Const(1)), b.Const(0))
			b.Bind(deeper)
			sig := abi.Signature{Params: []abi.Word{mrU64, mrU64}, Results: []abi.Word{mrU64, mrU64, mrI64}}
			v := b.Call(abi.Go, b.CastNative(b.Symbol("split")), sig, x, b.Sub(depth, b.Const(1)))
			b.Return(v[0], v[1], b.Add(v[2], b.Const(1)))
		})
		caller := func(results []abi.Word) *execution.Template {
			return lower(func(b *n.Builder) {
				x := b.ParamWord(mrU64)
				v := b.Call(abi.Go, b.CastNative(b.Symbol("split")), abi.Signature{Params: []abi.Word{mrU64, mrU64}, Results: results}, x, b.Const(50))
				if len(v) == 3 && results[1].Bits == 64 {
					b.Return(b.Add(b.Mul(v[0], b.Const(1000)), b.Add(b.Mul(v[1], b.Const(100)), v[2])))
				} else {
					b.Return(v[0])
				}
			})
		}
		codes, err := execution.BindGroup([]execution.Member{{Name: "split", Template: split}, {Name: "use", Template: caller([]abi.Word{mrU64, mrU64, mrI64})}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		var use func(uint64) uint64
		if err := codes[1].Func(&use); err != nil {
			t.Fatal(err)
		}
		if got := use(37); got != 18*1000+100+50 {
			t.Fatalf("use(37) = %d", got)
		}
		if _, err := codes[0].Call(execution.Words(uint64(1), uint64(0))...); !errors.Is(err, execution.ErrResultWidth) {
			t.Fatalf("Call of split: %v", err)
		}
		for name, results := range map[string][]abi.Word{
			"count": {mrU64, mrU64},
			"kind":  {mrU64, mrI64, mrI64},
			"width": {mrU64, {Bits: 32}, mrI64},
		} {
			if _, err := execution.BindGroup([]execution.Member{{Name: "split", Template: split}, {Name: "use", Template: caller(results)}}, nil); err == nil || !strings.Contains(err.Error(), "signature") {
				t.Errorf("%s mismatch: %v", name, err)
			}
		}
	})
}

//go:noinline
func mrPointerHelper(x int64) (*mrRecord, int64) { return &mrRecord{A: x}, x + 1 }

//go:noinline
func mrConsume(p *mrRecord) int64 { return p.A }

// TestMultiResultPointerRules lowers the pointer-liveness rules: a Go
// pointer from a Go call may not live across a call, be stored without the
// write barrier, reach C or return at a word that is not a WordPointer.
func TestMultiResultPointerRules(t *testing.T) {
	helper := abi.Signature{Params: []abi.Word{mrI64}, Results: []abi.Word{mrPtr, mrI64}}
	consume := abi.Signature{Params: []abi.Word{mrPtr}, Results: []abi.Word{mrI64}}
	cases := []struct {
		name   string
		build  func(b *n.Builder)
		reject string
	}{
		{"returned", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			b.Results(mrPtr, mrI64)
			b.Return(v[0], v[1])
		}, ""},
		{"passed on", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			r := b.Call(abi.Go, b.CastNative(b.Symbol("consume")), consume, v[0])
			b.Return(b.Add(r[0], v[1]))
		}, ""},
		{"live across a call", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			r := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, v[1])
			b.Results(mrPtr, mrI64)
			b.Return(v[0], r[1])
		}, "live across the call"},
		{"interior pointer across a call", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			inner := b.Add(v[0], b.ConstNative(8))
			b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, v[1])
			b.Return(b.LoadBits(inner, 64))
		}, "live across the call"},
		{"plain store", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			storeNative(b, b.ConstNative(uint64(uintptr(unsafe.Pointer(&mrSlot)))), v[0])
			b.Return(v[1])
		}, "plain store"},
		{"passed to C", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			b.Return(b.CallC(b.CastNative(b.Symbol("cfn")), v[0]))
		}, "C call"},
		{"returned as an integer", func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("helper")), helper, b.ParamWord(mrI64))
			b.Results(mrUint, mrI64)
			b.Return(v[0], v[1])
		}, "not a WordPointer"},
	}
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		for _, c := range cases {
			_, err := mrLower(t, pl, mrManaged, c.build)
			switch {
			case c.reject == "" && err != nil:
				t.Errorf("%s: %v", c.name, err)
			case c.reject != "" && (!errors.Is(err, compile.ErrUnsupported) || !strings.Contains(err.Error(), c.reject)):
				t.Errorf("%s: %v, want ErrUnsupported naming %q", c.name, err, c.reject)
			}
		}
		// A generated callee that keeps its pointer parameter across a
		// call lowers, and a Go caller (Func's wrapper) roots it; Bind
		// refuses it as a generated caller's CallGo target.
		u, err := mrLower(t, pl, mrManaged, func(b *n.Builder) {
			p := b.ParamWord(mrPtr)
			b.CallGo(b.CastNative(b.Symbol("gc")))
			b.Return(b.LoadBits(p, 64))
		})
		if err != nil {
			t.Fatal(err)
		}
		callee, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		u, err = mrLower(t, pl, mrManaged, func(b *n.Builder) {
			b.Return(b.Call(abi.Go, b.CastNative(b.Symbol("keeper")), abi.Signature{Params: []abi.Word{mrPtr}, Results: []abi.Word{mrU64}}, b.ParamWord(mrPtr))[0])
		})
		if err != nil {
			t.Fatal(err)
		}
		caller, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		gc := mrAddress(runtime.GC)
		_, err = execution.BindGroup([]execution.Member{{Name: "keeper", Template: callee}, {Name: "use", Template: caller}}, map[string]uint64{"gc": gc})
		if err == nil || !strings.Contains(err.Error(), "pointer parameter live across a call") {
			t.Fatalf("BindGroup of a pointer-keeping callee: %v", err)
		}
		code, err := callee.Bind(map[string]uint64{"gc": gc})
		if err != nil {
			t.Fatal(err)
		}
		var keep func(*int64) uint64
		if err := code.Func(&keep); err != nil {
			t.Fatal(err)
		}
		v := new(int64)
		*v = 77
		if got := keep(v); got != 77 {
			t.Fatalf("keep = %d", got)
		}
	})
}

var mrSlot uintptr

var mrFinalized atomic.Int64

// mrBox is a heap object whose finalizer counts its collection.
type mrBox struct {
	magic uint64
	id    int64
	pad   [6]uint64
}

const mrMagic = 0x5ca1ab1e0ddba11

//go:noinline
func mrNewBox(id int64) (*mrBox, int64) {
	b := &mrBox{magic: mrMagic, id: id}
	runtime.SetFinalizer(b, func(*mrBox) { mrFinalized.Add(1) })
	return b, id * 2
}

const mrChildEnv = "NYANJIT_MR_CHILD"

// TestMultiResultGC returns Go pointers from a Go call through generated
// code in a child process under GOGC=1 and GODEBUG=gccheckmark=1, which
// verifies every mark phase, with the collector running concurrently.
func TestMultiResultGC(t *testing.T) {
	if os.Getenv(mrChildEnv) != "" {
		t.Skip("child")
	}
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMultiResultGCChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), mrChildEnv+"=1", "GOGC=1", "GODEBUG=gccheckmark=1,clobberfree=1")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("child: %v\n%s", err, out)
	}
}

func TestMultiResultGCChild(t *testing.T) {
	if os.Getenv(mrChildEnv) == "" {
		t.Skip("parent")
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()
	defer func() { close(stop); wg.Wait() }()
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		var fn func(int64) (int64, *mrBox)
		mrBind(t, pl, map[string]uint64{"box": mrAddress(mrNewBox)}, &fn, func(b *n.Builder) {
			x := b.ParamWord(mrI64)
			v := b.Call(abi.Go, b.CastNative(b.Symbol("box")), abi.Signature{Params: []abi.Word{mrI64}, Results: []abi.Word{mrPtr, mrI64}}, x)
			b.Results(mrI64, mrPtr)
			b.Return(v[1], v[0])
		})
		var keep []*mrBox
		for i := range int64(3000) {
			k, box := fn(i)
			if k != 2*i || box.magic != mrMagic || box.id != i {
				t.Fatalf("fn(%d) = %d, %+v", i, k, box)
			}
			if i%10 == 0 {
				keep = append(keep, box)
			}
		}
		runtime.GC()
		for i, box := range keep {
			if box.magic != mrMagic || box.id != int64(10*i) {
				t.Fatalf("kept box %d: %+v", i, box)
			}
		}
	})
	runtime.GC()
	runtime.GC()
	if mrFinalized.Load() == 0 {
		t.Fatal("no box was collected")
	}
}

// TestMultiResultCPair returns a 128-bit C result through OpCallResult: a
// C call of a generated function that returns one, from a C entry.
func TestMultiResultCPair(t *testing.T) {
	if strconv.IntSize != 64 {
		t.Skip("128-bit C results are for 64-bit targets")
	}
	pair := abi.Signature{Params: []abi.Word{mrU64}, Results: []abi.Word{mrU64, mrU64}}
	for _, pl := range mrPipelines {
		t.Run(pl.name, func(t *testing.T) {
			native := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
			u, err := mrLower(t, pl, native, func(b *n.Builder) {
				x := b.ParamWord(mrU64)
				b.Results(mrU64, mrU64)
				b.Return(b.Add(x, b.Const(1)), b.Sub(x, b.Const(1)))
			})
			if err != nil {
				t.Fatal(err)
			}
			template, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			callee, err := template.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer callee.Close()
			entry, err := callee.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			external := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: native.Stack}
			u, err = mrLower(t, pl, external, func(b *n.Builder) {
				x := b.ParamWord(mrU64)
				v := b.Call(abi.C, b.ConstNative(uint64(entry)), pair, x)
				b.Results(mrU64, mrU64)
				b.Return(v[1], v[0])
			})
			if err != nil {
				t.Fatal(err)
			}
			report := u.Report()
			if len(report.ResultLocations()) != 2 {
				t.Fatalf("result locations %+v", report.ResultLocations())
			}
			listing, err := u.Listing()
			if err != nil || listing == "" {
				t.Fatalf("listing: %v", err)
			}
		})
	}
}

//go:noinline
func mrPacked(a, b uint8, c int64, s string) (int8, uint8) {
	return int8(a) - int8(len(s)), b + uint8(c)
}

//go:noinline
func mrWide() (uint64, uint64) { return 1, 0xffff_ffff_ff12 }

// TestMultiResultPacked passes adjacent narrow words, which Go's ABI0 packs
// on 386 (Go's own H(a, b uint8, c int64, s string) (int8, uint8)), through
// a Go call and through a generated entry, and reads a narrow result whose
// register holds more than its width: the result is its low bits,
// zero-extended.
func TestMultiResultPacked(t *testing.T) {
	u8 := abi.Word{Bits: 8}
	i8 := abi.Word{Kind: abi.WordSigned, Bits: 8}
	text := "abc"
	data := uintptr(unsafe.Pointer(unsafe.StringData(text)))
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		if pl.ssa && runtime.GOARCH == "386" {
			t.Skip("packed 386 words are the engine's")
		}
		var fn func(uint8, uint8, int64) (int8, uint8, uint64)
		mrBind(t, pl, map[string]uint64{"packed": mrAddress(mrPacked), "wide": mrAddress(mrWide)}, &fn, func(b *n.Builder) {
			a, c, d := b.ParamWord(u8), b.ParamWord(u8), b.ParamWord(mrI64)
			sig := abi.Signature{Params: []abi.Word{u8, u8, mrI64, mrPtr, mrUint}, Results: []abi.Word{i8, u8}}
			v := b.Call(abi.Go, b.CastNative(b.Symbol("packed")), sig, a, c, d, b.ConstNative(uint64(data)), b.ConstNative(3))
			// The Go function returns 0xffff_ffff_ff12 in its second
			// register; this call declares it 8 bits wide.
			w := b.Call(abi.Go, b.CastNative(b.Symbol("wide")), abi.Signature{Results: []abi.Word{mrU64, u8}})
			b.Results(i8, u8, mrU64)
			b.Return(v[0], v[1], b.Add(b.CastUnsigned(w[1], 64), w[0]))
		})
		runtime.KeepAlive(text)
		for _, c := range [][3]int64{{10, 20, 30}, {0, 255, 1}, {200, 7, -7}} {
			a, b, k := fn(uint8(c[0]), uint8(c[1]), c[2])
			wa, wb := mrPacked(uint8(c[0]), uint8(c[1]), c[2], text)
			if a != wa || b != wb || k != 0x13 {
				t.Fatalf("fn(%v) = %d, %d, %#x; want %d, %d, 0x13", c, a, b, k, wa, wb)
			}
		}
	})
}

// TestMultiResultLeafFunc exposes an unmanaged Go-ABI leaf of several
// results through LeafFunc, which follows Func's signature rules.
func TestMultiResultLeafFunc(t *testing.T) {
	for _, pl := range mrPipelines {
		t.Run(pl.name, func(t *testing.T) {
			if mrSkip(pl) {
				t.Skip("the SSA pipeline keeps one result word on 386")
			}
			leaf := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 10}}
			u, err := mrLower(t, pl, leaf, func(b *n.Builder) {
				x, y := b.ParamWord(mrI64), b.ParamWord(mrF64)
				b.Results(mrF64, mrI64, mrI64)
				b.Return(b.FAdd(y, y), b.Sub(x, b.Const(1)), b.Add(x, b.Const(1)))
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
			var fn func(int64, float64) (float64, int64, int64)
			lease, err := code.LeafFunc(&fn)
			if err != nil {
				t.Fatal(err)
			}
			if a, b, c := fn(10, 1.25); a != 2.5 || b != 9 || c != 11 {
				t.Fatalf("leaf = %v, %d, %d", a, b, c)
			}
			runtime.KeepAlive(lease)
			var wrong func(int64, float64) (float64, int64)
			if _, err := code.LeafFunc(&wrong); !errors.Is(err, execution.ErrSignature) {
				t.Fatalf("LeafFunc of two results for three: %v", err)
			}
		})
	}
}

// TestMultiResultCallResults reads every result word of a Go entry through
// Code.CallResults: integer, float and narrow signed words (extended by
// kind), 64-bit words as two native words on 386; and one-word and C pair
// entries through Call's path. A results slice of another length is
// ErrResultWidth.
func TestMultiResultCallResults(t *testing.T) {
	i8 := abi.Word{Kind: abi.WordSigned, Bits: 8}
	u16 := abi.Word{Bits: 16}
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		u, err := mrLower(t, pl, mrManaged, func(b *n.Builder) {
			x, f, y := b.ParamWord(mrI64), b.ParamWord(mrF32), b.ParamWord(i8)
			b.Results(i8, mrI64, u16, mrF32, mrF64)
			b.Return(y, b.Add(x, b.Const(1)), b.ConstBits(16, 0xfffe), b.FAdd(f, f), b.ConstBits(64, math.Float64bits(-2.5)))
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
		args := execution.Words(int64(-7), math.Float32bits(1.5), uint8(0x80))
		words := 5
		if strconv.IntSize == 32 {
			words = 7
		}
		results := make([]uintptr, words)
		if err := code.CallResults(results, args...); err != nil {
			t.Fatal(err)
		}
		k := 0
		next := func(wide bool) uint64 {
			x := uint64(results[k])
			k++
			if wide && strconv.IntSize == 32 {
				x |= uint64(results[k]) << 32
				k++
			}
			return x
		}
		if got := next(false); got != uint64(^uint(0)&^0x7f) {
			t.Errorf("int8 result %#x, want -128 sign-extended", got)
		}
		if got := int64(next(true)); got != -6 {
			t.Errorf("int64 result %d", got)
		}
		if got := next(false); got != 0xfffe {
			t.Errorf("uint16 result %#x", got)
		}
		if got := math.Float32frombits(uint32(next(false))); got != 3 {
			t.Errorf("float32 result %v", got)
		}
		if got := math.Float64frombits(next(true)); got != -2.5 {
			t.Errorf("float64 result %v", got)
		}
		if err := code.CallResults(make([]uintptr, words-1), args...); !errors.Is(err, execution.ErrResultWidth) {
			t.Errorf("short results: %v", err)
		}
		if _, err := code.Call(args...); !errors.Is(err, execution.ErrResultWidth) {
			t.Errorf("Call: %v", err)
		}
		// One result word takes Call's path.
		u, err = mrLower(t, pl, mrManaged, func(b *n.Builder) {
			b.Results(i8)
			b.Return(b.ParamWord(i8))
		})
		if err != nil {
			t.Fatal(err)
		}
		if template, err = u.Template(); err != nil {
			t.Fatal(err)
		}
		if code, err = template.Bind(nil); err != nil {
			t.Fatal(err)
		}
		one := make([]uintptr, 1)
		if err := code.CallResults(one, execution.Words(uint8(0xff))...); err != nil || one[0] != ^uintptr(0) {
			t.Errorf("one result: %#x, %v", one[0], err)
		}
	})
}

// TestMultiResultConformanceSSA runs irconform's multi-result cases, which
// its own tests run in the engine, through the SSA pipeline.
func TestMultiResultConformanceSSA(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("the SSA pipeline keeps one result word on 386")
	}
	compile.WithSSAPipeline(t)
	target, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, c := range irconform.Cases() {
		if strings.HasPrefix(c.Name, "multi/") {
			skipped := false
			t.Run(c.Name, func(t *testing.T) {
				defer func() { skipped = t.Skipped() }()
				irconform.Check(t, target, c)
			})
			if skipped {
				t.Errorf("%s skipped", c.Name)
			}
			ran++
		}
	}
	if ran == 0 {
		t.Fatal("no multi-result case")
	}
}

// TestMultiResultCallResultsNaN passes a signaling NaN float32 through a
// Go entry of several results: Code.CallResults moves float32 words as
// bits, without the float64 round trip that quiets them.
func TestMultiResultCallResultsNaN(t *testing.T) {
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		u, err := mrLower(t, pl, mrManaged, func(b *n.Builder) {
			f, x := b.ParamWord(mrF32), b.ParamWord(mrU64)
			b.Results(mrF32, mrU64)
			b.Return(f, x)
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
		results := make([]uintptr, 64/strconv.IntSize+1)
		if err := code.CallResults(results, execution.Words(uint32(0x7f800001), uint64(5))...); err != nil {
			t.Fatal(err)
		}
		if uint32(results[0]) != 0x7f800001 {
			t.Errorf("float32 result %#x, want the signaling NaN 0x7f800001", results[0])
		}
	})
}

// Each position of an inferred result signature takes the widest value
// across both arms. On 386 the widths also determine the ABI0 offsets.
func TestMultiResultInferredWidths(t *testing.T) {
	b := n.NewBuilder()
	x := b.ParamBits(32)
	wide := b.NewLabel()
	b.Branch(b.IsZero(x), wide)
	narrow := b.CastUnsigned(x, 8)
	b.Return(narrow, narrow, narrow, b.ConstBits(8, 0x57), x)
	b.Bind(wide)
	b.Return(b.ConstBits(64, 0xfedcba9876543210), b.ConstBits(32, 0x12345678), b.ConstBits(16, 0x3456), b.ConstBits(8, 0x78), x)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		if pl.ssa {
			compile.WithSSAPipeline(t)
		}
		target, err := compile.NewTarget(compile.TargetSpec{Tier: pl.tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, stream := range []bool{false, true} {
			var u *compile.Unit
			if stream {
				f := mrManaged
				f.CheckSegments = true
				u, err = streamUnit(target, p, f)
			} else {
				u, err = compile.Lower(target, p, mrManaged)
			}
			if err != nil {
				t.Fatalf("stream %v: %v", stream, err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			var fn func(uint32) (uint64, uint32, uint16, uint8, uint32)
			if err := code.Func(&fn); err != nil {
				t.Fatal(err)
			}
			for _, x := range []uint32{0, 0xabcdefff} {
				a, b, c, d, e := fn(x)
				got := [5]uint64{a, uint64(b), uint64(c), uint64(d), uint64(e)}
				want := [5]uint64{0xff, 0xff, 0xff, 0x57, uint64(x)}
				if x == 0 {
					want = [5]uint64{0xfedcba9876543210, 0x12345678, 0x3456, 0x78, 0}
				}
				if got != want {
					t.Errorf("stream %v x %#x: got %x want %x", stream, x, got, want)
				}
			}
		}
	})
}

func TestMultiResultInferredCPair(t *testing.T) {
	if strconv.IntSize != 64 {
		t.Skip("128-bit C results require a 64-bit target")
	}
	for _, pl := range mrPipelines {
		t.Run(pl.name, func(t *testing.T) {
			native := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			u, err := mrLower(t, pl, native, func(b *n.Builder) {
				x := b.ParamBits(64)
				other := b.NewLabel()
				b.Branch(b.IsZero(x), other)
				b.Return(b.CastUnsigned(x, 8), x)
				b.Bind(other)
				b.Return(b.Const(123), b.ConstBits(32, 0xaabbccdd))
			})
			if err != nil {
				t.Fatal(err)
			}
			tmpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tmpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			for _, tc := range []struct{ x, lo, hi uintptr }{{0, 123, 0xaabbccdd}, {0x12ff, 255, 0x12ff}} {
				lo, hi, err := code.CallPair(tc.x)
				if err != nil || lo != tc.lo || hi != tc.hi {
					t.Errorf("x=%x: got (%x,%x), %v, want (%x,%x)", tc.x, lo, hi, err, tc.lo, tc.hi)
				}
			}
		})
	}
}

// The second inferred half stays narrow even after joining both arms.
func TestMultiResultShortCPair(t *testing.T) {
	for _, pl := range mrPipelines {
		t.Run(pl.name, func(t *testing.T) {
			native := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			_, err := mrLower(t, pl, native, func(b *n.Builder) {
				x := b.ParamBits(64)
				other := b.NewLabel()
				b.Branch(b.IsZero(x), other)
				b.Return(x, b.CastUnsigned(x, 8))
				b.Bind(other)
				b.Return(b.Const(123), b.ConstBits(32, 1))
			})
			if !errors.Is(err, compile.ErrBackendLimit) {
				t.Fatalf("short C pair: %v, want ErrBackendLimit", err)
			}
		})
	}
}
