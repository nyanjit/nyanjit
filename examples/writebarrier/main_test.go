package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
)

// TestWriteBarrierExample runs in builds with -tags nyanjit_go_write_barrier
// on linux/amd64 and linux/arm64 with Go 1.26 or 1.27, and skips elsewhere.
func TestWriteBarrierExample(t *testing.T) {
	var out strings.Builder
	err := run(&out, 10000, 100, false)
	if errors.Is(err, compile.ErrUnsupported) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, "during 0 GC cycles") {
		t.Errorf("no collection overlapped the reversals:\n%s", text)
	}
	for _, want := range []string{"reversed 10000 nodes 100 times", "every node intact, 0 cleanups ran", "10000 of 10000 cleanups ran"} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
	t.Log(text)
}
