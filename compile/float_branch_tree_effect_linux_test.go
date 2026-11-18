//go:build linux && (arm64 || amd64)

package compile_test

import (
	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
	"math"
	"runtime"
	"testing"
	"unsafe"
)

func TestFloatPredicateTreePreservesStore(t *testing.T) {
	b := n.NewBuilder()
	ptr, x, y := b.Param(), b.ParamBits(64), b.ParamBits(64)
	left := b.FComparePredicate(x, ir.FloatLess, y)
	b.Store64(ptr, b.Const(42))
	right := b.FComparePredicate(y, ir.FloatGreater, x)
	yes := b.NewLabel()
	b.Branch(left.Or(right), yes)
	b.Return(b.Const(0))
	b.Bind(yes)
	b.Return(b.Const(1))
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := unit.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	for _, pair := range [][2]float64{{0, 1}, {1, 0}, {math.NaN(), 0}} {
		cell := uint64(0)
		got, err := code.Call(uintptr(unsafe.Pointer(&cell)), uintptr(math.Float64bits(pair[0])), uintptr(math.Float64bits(pair[1])))
		runtime.KeepAlive(&cell)
		if err != nil || cell != 42 {
			t.Fatalf("inputs=%v result=%d err=%v store=%d", pair, got, err, cell)
		}
	}
}
