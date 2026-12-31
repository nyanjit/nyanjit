package compile_test

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestResultlessRun runs functions without a result on the host along
// every path, as C functions and as Go-managed ones: each call returns and
// its stores happen. Call, CallPair and CallResults still give the entry's
// one result word, of unspecified value.
func TestResultlessRun(t *testing.T) {
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}
	for _, f := range []compile.Func{
		{ABI: abi.C},
		{ABI: abi.C, Context: compile.ContextGoManaged, Stack: stack, AssumePointerFree: true},
		{ABI: abi.Go, Context: compile.ContextGoManaged, Stack: stack, AssumePointerFree: true},
	} {
		for _, path := range resultlessPaths {
			for _, shape := range resultlessShapes {
				t.Run(fmt.Sprintf("%v-%v/%s/%s", f.ABI, f.Context, path.name, shape.name), func(t *testing.T) {
					if path.ssa {
						compile.WithSSAPipeline(t)
					}
					u := resultlessUnit(t, runtime.GOARCH, path, f, shape, true)
					template, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := template.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					for _, initial := range []uint64{0, 5} {
						cell := new(uint64)
						*cell = initial
						address := uintptr(unsafe.Pointer(cell))
						var results [2]uintptr
						if _, err := code.Call(execution.Words(address)...); err != nil {
							t.Fatalf("context %v, %d: Call: %v", f.Context, initial, err)
						}
						if _, _, err := code.CallPair(execution.Words(address)...); err != nil {
							t.Fatalf("context %v, %d: CallPair: %v", f.Context, initial, err)
						}
						words := results[:unsafe.Sizeof(uint64(0))/unsafe.Sizeof(uintptr(0))]
						if err := code.CallResults(words, execution.Words(address)...); err != nil {
							t.Fatalf("context %v, %d: CallResults: %v", f.Context, initial, err)
						}
						runtime.KeepAlive(cell)
						// Three calls, each a store of the shape's value.
						want := initial
						for range 3 {
							switch {
							case shape.name != "branch":
								want += 3
							case want == 0:
								want = 7
							default:
								want++
							}
						}
						if *cell != want {
							t.Errorf("context %v, %d: stored %d, want %d", f.Context, initial, *cell, want)
						}
					}
				})
			}
		}
	}
}
