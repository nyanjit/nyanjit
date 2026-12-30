//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
)

// addTemplate returns a template for x+k.
func addTemplate(t *testing.T, k uint64, fn compile.Func) *execution.Template {
	t.Helper()
	b := n.NewBuilder()
	b.Return(b.Add(b.Param(), b.Const(k)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, fn)
	if err != nil {
		t.Fatal(err)
	}
	tmpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

func entryOf(t *testing.T, code *execution.Code) uintptr {
	t.Helper()
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func callOne(t *testing.T, code *execution.Code, x uint64) uint64 {
	t.Helper()
	lo, hi, err := code.CallPair(execution.Words(x)...)
	if err != nil {
		t.Fatal(err)
	}
	return execution.Wide(lo, hi)
}

func TestArenaConcurrentBindings(t *testing.T) {
	tmpl := addTemplate(t, 3, compile.Func{ABI: abi.C})
	arena, err := execution.NewArena(8 * os.Getpagesize())
	if err != nil {
		t.Fatal(err)
	}
	defer arena.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for g := range 16 {
		wg.Go(func() {
			for i := range 50 {
				code, err := tmpl.BindIn(arena, nil)
				if errors.Is(err, execution.ErrArenaFull) {
					continue
				}
				if err != nil {
					errs <- err
					return
				}
				x := uint64(g*1000 + i)
				lo, hi, err := code.CallPair(execution.Words(x)...)
				if err == nil && execution.Wide(lo, hi) != x+3 {
					err = fmt.Errorf("got %d, want %d", execution.Wide(lo, hi), x+3)
				}
				if cerr := code.Close(); err == nil {
					err = cerr
				}
				if err != nil {
					errs <- err
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	// Every page came back: the whole arena fits one binding per page again.
	var codes []*execution.Code
	for range 8 {
		code, err := tmpl.BindIn(arena, nil)
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, code)
	}
	for _, code := range codes {
		code.Close()
	}
}

func TestArenaKeepsManagedPages(t *testing.T) {
	if !goregister.Supported() {
		t.Skip("Go-managed entries need goregister")
	}
	managed := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true}
	tmpl := addTemplate(t, 4, managed)
	arena, err := execution.NewArena(1)
	if err != nil {
		t.Fatal(err)
	}
	defer arena.Close()
	code, err := tmpl.BindIn(arena, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := callOne(t, code, 1); got != 5 {
		t.Fatalf("got %d, want 5", got)
	}
	code.Close()
	// The runtime keeps the registered text, so its page is never reused.
	if _, err := tmpl.BindIn(arena, nil); !errors.Is(err, execution.ErrArenaFull) {
		t.Fatalf("binding after closing managed code: got %v, want ErrArenaFull", err)
	}
}

func TestArenaRejectsBadSize(t *testing.T) {
	for _, size := range []int{0, -1, int(^uint(0) >> 1)} {
		if _, err := execution.NewArena(size); !errors.Is(err, execution.ErrInvalidCodeOptions) {
			t.Errorf("NewArena(%d): got %v, want ErrInvalidCodeOptions", size, err)
		}
	}
	// A nil arena is Bind.
	code, err := addTemplate(t, 5, compile.Func{ABI: abi.C}).BindIn(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	if got := callOne(t, code, 1); got != 6 {
		t.Fatalf("got %d, want 6", got)
	}
}
