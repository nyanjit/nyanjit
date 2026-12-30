//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package compile_test

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// mappingPerms returns the /proc/self/maps permissions of the mapping
// containing addr, or "" if none does.
func mappingPerms(t *testing.T, addr uintptr) string {
	t.Helper()
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		var start, end uintptr
		var perms string
		if _, err := fmt.Sscanf(lines.Text(), "%x-%x %s", &start, &end, &perms); err == nil && start <= addr && addr < end {
			return perms
		}
	}
	return ""
}

func TestArenaReusesPages(t *testing.T) {
	page := uintptr(os.Getpagesize())
	tmpl := addTemplate(t, 1, compile.Func{ABI: abi.C})
	arena, err := execution.NewArena(2 * int(page))
	if err != nil {
		t.Fatal(err)
	}
	defer arena.Close()
	first, err := tmpl.BindIn(arena, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := tmpl.BindIn(arena, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	a, b := entryOf(t, first), entryOf(t, second)
	if b-a != page {
		t.Fatalf("bindings at %#x and %#x, want one page apart", a, b)
	}
	if got := mappingPerms(t, a); got != "r-xp" {
		t.Fatalf("bound page has permissions %q", got)
	}
	if _, err := tmpl.BindIn(arena, nil); !errors.Is(err, execution.ErrArenaFull) {
		t.Fatalf("third binding: got %v, want ErrArenaFull", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if got := mappingPerms(t, a); got != "---p" {
		t.Fatalf("released page has permissions %q", got)
	}
	// The released page is reused, and the new code runs rather than the old.
	other := addTemplate(t, 100, compile.Func{ABI: abi.C})
	third, err := other.BindIn(arena, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer third.Close()
	if entryOf(t, third) != a {
		t.Fatalf("reused binding at %#x, want %#x", entryOf(t, third), a)
	}
	if got := callOne(t, third, 5); got != 105 {
		t.Fatalf("reused page returned %d, want 105", got)
	}
	if got := callOne(t, second, 5); got != 6 {
		t.Fatalf("neighbour returned %d, want 6", got)
	}
}

func TestArenaCloseWaitsForBoundCode(t *testing.T) {
	// A hardened entry sits up to 4 KiB into its pages.
	tmpl := addTemplate(t, 2, compile.Func{ABI: abi.C, Harden: true})
	arena, err := execution.NewArena(2 * os.Getpagesize())
	if err != nil {
		t.Fatal(err)
	}
	code, err := tmpl.BindIn(arena, nil)
	if err != nil {
		t.Fatal(err)
	}
	entry := entryOf(t, code)
	if err := arena.Close(); err != nil {
		t.Fatal(err)
	}
	if err := arena.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := tmpl.BindIn(arena, nil); !errors.Is(err, execution.ErrClosed) {
		t.Fatalf("binding in a closed arena: got %v, want ErrClosed", err)
	}
	if got := callOne(t, code, 40); got != 42 {
		t.Fatalf("got %d, want 42", got)
	}
	if err := code.Close(); err != nil {
		t.Fatal(err)
	}
	if got := mappingPerms(t, entry); got != "" {
		t.Fatalf("arena range still mapped (%s) after its last code closed", got)
	}
}
