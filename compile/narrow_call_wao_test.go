package compile_test

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

//go:embed testdata/narrow-call/f1055.json
var narrowCallWao1055 []byte

func TestNarrowCallARM64BranchOnly(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has arm64 W-form branches on narrow call results (TODO.md)
	var p ir.Program
	if err := json.Unmarshal(narrowCallWao1055, &p); err != nil {
		t.Fatal(err)
	}
	tg, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(tg, &p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}})
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`(?m)\bblr X16\n[0-9a-f]+\s+cbz W0,`)
	if got := len(pattern.FindAllStringIndex(listing, -1)); got != 2 {
		t.Errorf("got %d call/word-branch pairs, want 2:\n%s", got, listing)
	}
}
