//go:build linux && (amd64 || arm64 || riscv64 || loong64 || ppc64le || 386)

package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

func TestRotatingLabelValues(t *testing.T) {
	requireForeign(t)
	compile.WithSSAPipeline(t)
	const width = 40
	target, err := compile.NewTarget(compile.TargetSpec{Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, rotatingLabels(t, width, 3), compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	for i := range width + 1 {
		got := callWide(t, code, uint32(i))
		if want := uint64(i%width+1) * 0x100000001; got != want {
			t.Fatalf("rotation %d: got %#x, want %#x", i, got, want)
		}
	}
}
