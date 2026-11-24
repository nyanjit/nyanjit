//go:build nyanjit_alloc_check

package compile

import (
	"errors"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

// The entry block reads its parameters where the ABI put them, and no edge
// restores them, so an edge into the entry block of a function with
// parameters breaks its entry record on every target.
func TestAllocationCheckEntryEdgeWithParameters(t *testing.T) {
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	head, done := b.NewLabel(), b.NewLabel()
	check(b.Bind(head))
	ptr := must(b.Param())
	at := must(b.Add(ptr, must(b.Const(8))))
	count := must(b.Sub(must(b.Load64(at)), must(b.Const(1))))
	check(b.Store64(at, count))
	zero, err := b.CompareImmediate(count, ir.BranchEqual, 0)
	check(err)
	check(b.Branch(zero, done))
	check(b.Jump(head))
	check(b.Bind(done))
	check(b.Return(must(b.Const(7))))
	p, err := b.Finish()
	check(err)
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "ppc64le", "loong64"} {
		target, err := NewTarget(TargetSpec{Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		_, err = Lower(target, p, Func{ABI: abi.C, Context: ContextExternal})
		if !errors.Is(err, errAllocationCheck) || !strings.Contains(err.Error(), "enters the entry block") {
			t.Errorf("%s: Lower = %v, want the entry-edge finding", arch, err)
		}
	}
}
