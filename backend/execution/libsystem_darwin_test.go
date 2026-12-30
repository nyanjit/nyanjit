//go:build darwin && arm64 && !cgo && nyanjit_no_fakecgo

package execution

import (
	"errors"
	"syscall"
	"testing"
)

// TestLibSystemPath checks the darwin build without a cgo runtime: C calls
// go through the libSystem call path, and callbacks, which need
// runtime.cgocall's M state, are refused.
func TestLibSystemPath(t *testing.T) {
	getpid, err := dlFind("getpid")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := CallForeign(getpid, nil), uintptr(syscall.Getpid()); got != want {
		t.Fatalf("getpid through CallForeign = %d, want %d", got, want)
	}
	if _, err := RegisterForeignCallback(func(x uintptr) uintptr { return x }); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("RegisterForeignCallback: %v; want ErrUnsupported", err)
	}
}
