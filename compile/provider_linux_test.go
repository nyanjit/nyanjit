//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64) && !cgo && !nyanjit_no_fakecgo

package compile_test

import (
	"os"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
)

// Check libc's view, independent of the environment cached by package syscall.
func TestCgoHookEnvironment(t *testing.T) {
	getenv, err := dlMappedSymbol("getenv")
	if err != nil {
		t.Fatal(err)
	}
	const key = "NYANJIT_TEST_CGO_HOOK"
	name := append([]byte(key), 0)
	read := func() uintptr { return execution.CallForeign(getenv, execution.Words(&name[0])) }
	t.Setenv(key, "value")
	if read() == 0 {
		t.Fatal("libc missed setenv")
	}
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	if read() != 0 {
		t.Fatal("libc missed unsetenv")
	}
}

// A pthread with no Go TLS must borrow an M to call back into Go.
func TestCgoHookPthread(t *testing.T) {
	create, err := dlMappedSymbol("pthread_create")
	if err != nil {
		t.Fatal(err)
	}
	join, err := dlMappedSymbol("pthread_join")
	if err != nil {
		t.Fatal(err)
	}
	callback, err := execution.RegisterForeignCallback(func(x uintptr) uintptr { return x + 7 })
	if err != nil {
		t.Fatal(err)
	}
	var thread, result uintptr
	if status := execution.CallForeign(create, execution.Words(&thread, uintptr(0), callback, uintptr(35))); status != 0 {
		t.Fatalf("pthread_create: %d", status)
	}
	if status := execution.CallForeign(join, execution.Words(thread, &result)); status != 0 {
		t.Fatalf("pthread_join: %d", status)
	}
	if result != 42 {
		t.Fatalf("thread returned %d", result)
	}
}
