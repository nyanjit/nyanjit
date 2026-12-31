package compile_test

import (
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// nyanccBodyListing lowers build for architecture at tier as nyancc lowers
// a C function body (its internal/backend/nyanjit CompileBody) and returns
// the listing.
func nyanccBodyListing(t *testing.T, architecture string, tier compile.Tier, build func(*n.Builder)) string {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: architecture, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, SkipDeadVarInitializers: true, SkipStackAreaZeroing: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		t.Fatal(err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return l
}
