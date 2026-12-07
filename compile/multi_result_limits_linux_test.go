//go:build linux && go1.27 && !go1.28 && !nyanjit_no_split_prologue

package compile_test

import (
	"errors"
	"math"
	"reflect"
	"runtime"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
)

//go:noinline
func mrInts7() (a, b, c, d, e, f, g uint64) { return 1, 2, 3, 4, 5, 6, 7 }

//go:noinline
func mrInts9() (a, b, c, d, e, f, g, h, i uint64) { return 1, 2, 3, 4, 5, 6, 7, 8, 9 }

//go:noinline
func mrInts12() (a, b, c, d, e, f, g, h, i, j, k, l uint64) {
	return 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12
}

//go:noinline
func mrInts16() (a, b, c, d, e, f, g, h, i, j, k, l, m, o, p, q uint64) {
	return 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16
}

//go:noinline
func mrFloats8() (a, b, c, d, e, f, g, h float64) { return 1.5, 2.5, 3.5, 4.5, 5.5, 6.5, 7.5, 8.5 }

// mrIntHelper returns the Go function of the most integer results this
// target returns in registers, and their count.
func mrIntHelper() (any, int) {
	switch runtime.GOARCH {
	case "amd64":
		return mrInts7, 7
	case "arm64", "riscv64", "386":
		return mrInts9, 9
	case "ppc64le":
		return mrInts12, 12
	}
	return mrInts16, 16
}

// TestMultiResultLimits calls a Go function of the most integer results
// the target's Go register ABI returns (and on 386 its ABI0 limit), and of
// eight float results, and returns as many from generated functions: every
// register of the sequences, and an epilogue that keeps them all. One more
// result word is ErrBackendLimit.
func TestMultiResultLimits(t *testing.T) {
	helper, count := mrIntHelper()
	mrPipelineRun(t, func(t *testing.T, pl mrPipeline) {
		ints := make([]abi.Word, count)
		for k := range ints {
			ints[k] = mrU64
		}
		var sum func() uint64
		mrBind(t, pl, map[string]uint64{"ints": mrAddress(helper)}, &sum, func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("ints")), abi.Signature{Results: ints})
			total := b.Const(0)
			for k, x := range v {
				total = b.Add(total, b.Mul(x, b.Const(uint64(k+1))))
			}
			b.Return(total)
		})
		want := uint64(0)
		for k := range count {
			want += uint64((k + 1) * (k + 1))
		}
		if got := sum(); got != want {
			t.Fatalf("sum of %d results = %d, want %d", count, got, want)
		}
		// The same shape, returned.
		fptr := reflect.New(reflect.TypeOf(helper))
		mrBind(t, pl, nil, fptr.Interface(), func(b *n.Builder) {
			values := make([]n.Value, count)
			for k := range values {
				values[k] = b.Const(uint64(3*k + 1))
			}
			b.Results(ints...)
			b.Return(values...)
		})
		for k, r := range fptr.Elem().Call(nil) {
			if r.Uint() != uint64(3*k+1) {
				t.Fatalf("result %d = %d", k, r.Uint())
			}
		}
		floats := make([]abi.Word, 8)
		for k := range floats {
			floats[k] = mrF64
		}
		var fsum func() float64
		mrBind(t, pl, map[string]uint64{"floats": mrAddress(mrFloats8)}, &fsum, func(b *n.Builder) {
			v := b.Call(abi.Go, b.CastNative(b.Symbol("floats")), abi.Signature{Results: floats})
			total := b.ConstBits(64, 0)
			for _, x := range v {
				total = b.FAdd(b.FAdd(total, x), x)
			}
			b.Results(mrF64)
			b.Return(total)
		})
		if got := fsum(); got != 2*(1.5+2.5+3.5+4.5+5.5+6.5+7.5+8.5) {
			t.Fatalf("float sum = %v", got)
		}
		var f8 func() (float64, float64, float64, float64, float64, float64, float64, float64)
		mrBind(t, pl, nil, &f8, func(b *n.Builder) {
			values := make([]n.Value, 8)
			for k := range values {
				values[k] = b.ConstBits(64, math.Float64bits(float64(k)+0.25))
			}
			b.Results(floats...)
			b.Return(values...)
		})
		for k, r := range reflect.ValueOf(f8).Call(nil) {
			if r.Float() != float64(k)+0.25 {
				t.Fatalf("float result %d = %v", k, r.Float())
			}
		}
		// One word more than fits.
		_, err := mrLower(t, pl, mrManaged, func(b *n.Builder) {
			b.Results(append(ints, mrU64)...)
			values := make([]n.Value, count+1)
			for k := range values {
				values[k] = b.Const(0)
			}
			b.Return(values...)
		})
		if !errors.Is(err, compile.ErrBackendLimit) {
			t.Fatalf("%d results: %v", count+1, err)
		}
	})
}
