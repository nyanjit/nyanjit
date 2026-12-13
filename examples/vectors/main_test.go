//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
)

func TestVectorsExample(t *testing.T) {
	var out strings.Builder
	if err := run(&out); err != nil { // run checks y against Go
		t.Fatal(err)
	}
	text := out.String()
	auto, off, ok := strings.Cut(text, "VectorsOff:")
	if !ok || !strings.Contains(auto, "y = [-21 82 191 306 427 554 687 826 971 1122 1279 1442 1611 1786 1967 2154 2347 2546 2751]") {
		t.Fatalf("unexpected output:\n%s", text)
	}
	if strings.Contains(off, "Native") || strings.Contains(off, "Expanded") || strings.Contains(off, "vector instructions") {
		t.Errorf("VectorsOff lowered natively:\n%s", off)
	}
	host, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	// The engine lowers this loop's vectors natively on these targets.
	engine := runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" || runtime.GOARCH == "loong64" || runtime.GOARCH == "ppc64le"
	if allocationCheck {
		// The allocation checker splits this loop into scalar lanes.
		if !strings.Contains(auto, "OpVLoad  8 x 16-bit lanes: Scalarized") || strings.Contains(auto, "vector instructions") {
			t.Errorf("unexpected checker lowering:\n%s", auto)
		}
	} else if engine && host.Vectors().PreferredBits != 0 && (!strings.Contains(auto, "OpVLoad  8 x 16-bit lanes: Native") || !strings.Contains(auto, "vector instructions")) {
		t.Errorf("the host has SIMD, but the loads are not native:\n%s", auto)
	}
	t.Log(text)
}
