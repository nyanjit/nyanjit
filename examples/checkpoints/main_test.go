//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package main

import (
	"strings"
	"testing"
)

func TestCheckpointsExample(t *testing.T) {
	requireForeign(t)

	var out strings.Builder
	if err := run(&out); err != nil {
		t.Fatal(err)
	}
	want := "[4 8 5 2 1 10]: sum of 1000/x = 2175\n" +
		"[4 8 5 0 1 10]: escaped from recursion depth 4: element 3 is zero\n" +
		"[0]: escaped from recursion depth 1: element 0 is zero\n"
	if got := out.String(); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
