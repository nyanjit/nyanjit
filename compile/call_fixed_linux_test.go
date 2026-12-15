//go:build !nyanjit_no_goregister && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
)

// BenchmarkCodeCallFixed is BenchmarkCodeCall through Call1 … Call4.
func BenchmarkCodeCallFixed(b *testing.B) {
	callSkip(b)
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			b.Run(fmt.Sprintf("%s/%d/fixed", callKinds[kind].name, arity), func(b *testing.B) {
				c := callEntry(b, kind, arity)
				var r uintptr
				var err error
				b.ReportAllocs()
				b.ResetTimer()
				switch arity {
				case 0:
					for range b.N {
						r, err = c.Call()
					}
				case 1:
					for i := range b.N {
						r, err = c.Call1(uintptr(i))
					}
				case 2:
					for i := range b.N {
						r, err = c.Call2(uintptr(i), 2)
					}
				case 3:
					for i := range b.N {
						r, err = c.Call3(uintptr(i), 2, 3)
					}
				case 4:
					for i := range b.N {
						r, err = c.Call4(uintptr(i), 2, 3, 4)
					}
				}
				if err != nil {
					b.Fatal(err)
				}
				callSink = r
			})
		}
	}
}

// callFixedBy calls c with args through Call1 … Call4 (Call for none).
func callFixedBy(c *execution.Code, args ...uintptr) (uintptr, error) {
	switch len(args) {
	case 1:
		return c.Call1(args[0])
	case 2:
		return c.Call2(args[0], args[1])
	case 3:
		return c.Call3(args[0], args[1], args[2])
	case 4:
		return c.Call4(args[0], args[1], args[2], args[3])
	}
	return c.Call(args...)
}

// TestCallFixedMatchesCall checks Call1 … Call4 against Call for every entry
// kind and for the arity errors.
func TestCallFixedMatchesCall(t *testing.T) {
	requireForeign(t)
	for kind := range callKinds {
		for arity := 0; arity <= 4; arity++ {
			c := callEntry(t, kind, arity)
			args := []uintptr{11, 200, 3000, 40000}[:arity]
			want, err := c.Call(args...)
			if err != nil {
				t.Fatal(err)
			}
			got, err := callFixedBy(c, args...)
			if err != nil || got != want {
				t.Fatalf("%s/%d: fixed = %d, %v; Call = %d", callKinds[kind].name, arity, got, err, want)
			}
			// Every other arity is ErrArity.
			for other := 1; other <= 4; other++ {
				if other == arity {
					continue
				}
				if _, err := callFixedBy(c, make([]uintptr, other)...); err != execution.ErrArity {
					t.Fatalf("%s/%d: Call%d = %v, want ErrArity", callKinds[kind].name, arity, other, err)
				}
			}
		}
	}
}

// TestCallFixedNil: Call1 … Call4 of a nil Code return ErrClosed, as Call.
func TestCallFixedNil(t *testing.T) {
	var c *execution.Code
	for arity := 1; arity <= 4; arity++ {
		if _, err := callFixedBy(c, make([]uintptr, arity)...); err != execution.ErrClosed {
			t.Errorf("Call%d of nil = %v, want ErrClosed", arity, err)
		}
	}
}
