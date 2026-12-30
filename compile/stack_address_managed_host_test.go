//go:build !nyanjit_no_goregister && ((linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package compile_test

import (
	"reflect"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// stackMoves counts the Go callee calls during which the goroutine stack
// moved, as &local in the callee's own frame shows.
var stackMoves atomic.Int64

//go:noinline
func stackRecurse(depth int, x uint64) uint64 {
	var pad [4]uint64
	pad[depth&3] = x
	if depth == 0 {
		runtime.GC()
		return x*3 + 1
	}
	r := stackRecurse(depth-1, x)
	runtime.KeepAlive(&pad)
	return r + pad[depth&3] - x
}

// stackMover grows the goroutine stack by 100,000 frames, collects garbage
// at the bottom and returns x*3+1.
//
//go:noinline
func stackMover(x uint64) uint64 {
	local := x
	before := uintptr(unsafe.Pointer(&local))
	r := stackRecurse(100_000, x)
	if uintptr(unsafe.Pointer(&local)) != before {
		stackMoves.Add(1)
	}
	return r + local - x
}

// stackShallow grows the stack less, for calls in a loop, and returns
// x*5+2.
//
//go:noinline
func stackShallow(x uint64) uint64 {
	local := x
	before := uintptr(unsafe.Pointer(&local))
	r := stackRecurse(3_000, x)
	if uintptr(unsafe.Pointer(&local)) != before {
		stackMoves.Add(1)
	}
	return (r-1)/3*5 + 2 + local - x
}

type stackAddressRecord struct {
	A, B uint64
	C    [3]uint64
}

// stackAddressManaged builds a Go-managed function whose stack areas (an
// array, a record and an address-taken local) are used before and after Go
// calls that move the stack. Every address is computed again after each
// call; a difference of two addresses of the record stays live across the
// calls and indexes it afterwards.
func stackAddressManaged[A any](mover, shallow uintptr) func(*n.Builder) {
	stackAddressWords := int(reflect.TypeFor[A]().Len())
	return func(b *n.Builder) {
		x := b.Param()
		// Vars come before the first terminating step.
		i, acc := b.Var(b.ConstNative(0)), b.Var(b.Const(0))
		arr := n.StackData[A](b)
		rec := n.StackData[stackAddressRecord](b)
		local := n.StackData[uint64](b)
		oob := b.NewLabel()
		for i := range stackAddressWords {
			arr.Index(b.ConstNative(uint64(i)), oob).Store(b.Add(x, b.Const(uint64(7*i))))
		}
		rec.At("A").Store(b.Mul(x, b.Const(3)))
		d := b.Sub(rec.At("C[2]").Addr(), rec.Addr())
		b.Store64(local.Addr(), x)
		r1 := b.CallGo(b.ConstNative(uint64(mover)), x)
		sum := b.Add(r1, rec.At("A").Load())
		for i := range stackAddressWords {
			sum = b.Add(sum, arr.Index(b.ConstNative(uint64(i)), oob).Load())
		}
		b.Store64(b.Add(rec.Addr(), d), sum)
		sum = b.Add(sum, b.Load64(local.Addr()))
		// A loop of calls, each reading an element before the call and
		// writing it after.
		loop := b.NewLabel()
		b.Jump(loop)
		b.Bind(loop)
		v := arr.Index(b.Get(i), oob).Load()
		c := b.CallGo(b.ConstNative(uint64(shallow)), v)
		b.Set(acc, b.Add(b.Get(acc), c))
		arr.Index(b.Get(i), oob).Store(c)
		b.Set(i, b.Add(b.Get(i), b.ConstNative(1)))
		b.Branch(b.CompareImmediate(b.Get(i), ir.BranchBelow, int64(stackAddressWords)), loop)
		r2 := b.CallGo(b.ConstNative(uint64(mover)), b.Add(sum, b.Get(acc)))
		result := b.Add(r2, b.Add(rec.At("C[2]").Load(), b.Load64(b.Add(rec.Addr(), d))))
		for i := range stackAddressWords {
			result = b.Add(result, arr.Index(b.ConstNative(uint64(i)), oob).Load())
		}
		b.Return(result)
		b.Bind(oob)
		b.Return(b.Const(0))
	}
}

func stackAddressWant(words int, x uint64) uint64 {
	a := make([]uint64, words)
	for i := range a {
		a[i] = x + uint64(7*i)
	}
	s := 3*x + 1 + 3*x
	for _, v := range a {
		s += v
	}
	c2 := s
	s += x
	acc := uint64(0)
	for i := range a {
		c := a[i]*5 + 2
		acc += c
		a[i] = c
	}
	result := 3*(s+acc) + 1 + 2*c2
	for _, v := range a {
		result += v
	}
	return result
}

// Stack areas in a Go-managed function keep their contents across Go calls
// that grow the goroutine stack by 100,000 frames and collect garbage, with
// GOGC=1 and allocating goroutines running, at both tiers and through the
// SSA pipeline; the callee sees the stack move.
func TestStackAddressManagedCalls(t *testing.T) {
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	stop := make(chan struct{})
	var churn sync.WaitGroup
	for range 2 {
		churn.Add(1)
		go func() {
			defer churn.Done()
			var keep [][]byte
			for {
				select {
				case <-stop:
					return
				default:
				}
				keep = append(keep, make([]byte, 4096))
				if len(keep) > 64 {
					keep = keep[:0]
				}
			}
		}()
	}
	defer func() {
		close(stop)
		churn.Wait()
	}()
	mover := reflect.ValueOf(stackMover).Pointer()
	shallow := reflect.ValueOf(stackShallow).Pointer()
	run := func(t *testing.T) {
		for name, f := range managedFuncs() {
			t.Run(name, func(t *testing.T) {
				// A ppc64le C entry saves every nonvolatile register: with
				// the Vars and calls here its frame needs over 700 bytes,
				// which its split prologue allows.
				if runtime.GOARCH == "ppc64le" && name == "C" && !compile.SplitPrologues {
					t.Skip("ppc64le managed C frame exceeds the managed-frame limit")
				}
				build, words := stackAddressManaged[[8]uint64](mover, shallow), 8
				codes, _ := managedTiers(t, f, build)
				for k, code := range codes {
					if code == nil {
						continue
					}
					before := stackMoves.Load()
					var wg sync.WaitGroup
					errs := make(chan error, 4)
					for g := range 2 {
						wg.Add(1)
						go func() {
							defer wg.Done()
							for _, x := range []uint64{1, 1000 + uint64(g), ^uint64(0) >> 9} {
								lo, hi, err := code.CallPair(execution.Words(x)...)
								if err != nil {
									errs <- err
									return
								}
								if got, want := execution.Wide(lo, hi), stackAddressWant(words, x); got != want {
									t.Errorf("tier %d: %#x: got %#x, want %#x", k, x, got, want)
								}
							}
						}()
					}
					wg.Wait()
					close(errs)
					for err := range errs {
						t.Fatal(err)
					}
					if stackMoves.Load() == before {
						t.Errorf("tier %d: the goroutine stack never moved during a call", k)
					}
					code.Close()
				}
			})
		}
	}
	t.Run("engine", run)
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		run(t)
	})
}
