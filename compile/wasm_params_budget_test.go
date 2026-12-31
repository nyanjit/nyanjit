package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// TestWasmSameParamsBudget takes sameParams past its budget (wasmSameBudget):
// no parameter shares a local, and the body is the one every parameter
// with a local of its own gives, nyanheft's reproducer at 10 branches with
// 59 locals and 599 bytes; within the budget it has one local.
func TestWasmSameParamsBudget(t *testing.T) {
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	x, y := must(b.ParamBits(64)), must(b.ParamBits(64))
	v := must(b.Mul(x, y))
	for i := range 10 {
		l := b.NewLabel()
		p, err := b.Compare(x, ir.BranchEqual, must(b.ConstBits(64, uint64(i))))
		if err != nil {
			t.Fatal(err)
		}
		if err := b.Branch(p, l); err != nil {
			t.Fatal(err)
		}
		if err := b.Store64(y, x); err != nil {
			t.Fatal(err)
		}
		if err := b.Bind(l); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Return(v); err != nil {
		t.Fatal(err)
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target, err := NewTarget(TargetSpec{Architecture: "wasm"})
	if err != nil {
		t.Fatal(err)
	}
	lower := func() (locals, bytes int) {
		u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal, SkipDeadVarInitializers: true})
		if err != nil {
			t.Fatal(err)
		}
		return len(u.wasm.body.locals), len(u.wasm.code)
	}
	if locals, bytes := lower(); locals != 1 || bytes != 255 {
		t.Errorf("within the budget: %d locals and %d bytes, want 1 and 255", locals, bytes)
	}
	defer func(budget func(int, int) int) { wasmSameBudget = budget }(wasmSameBudget)
	for _, budget := range []int{0, 5} {
		wasmSameBudget = func(int, int) int { return budget }
		if locals, bytes := lower(); locals != 59 || bytes != 599 {
			t.Errorf("budget %d: %d locals and %d bytes, want 59 and 599", budget, locals, bytes)
		}
	}
}
