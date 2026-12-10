//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package nyanjit_test

import (
	"errors"
	"runtime"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestHintBothTiers hints around a store and a load through a bound
// Builder of each tier: the hints change no result or memory.
func TestHintBothTiers(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		b := nyanjit.NewBuilderFor(target, compile.Func{ABI: abi.C})
		buffer, x := b.ParamNative(), b.ParamNative()
		b.Hint(ir.HintSpinPause)
		b.Store64(buffer, b.CastUnsigned(x, 64))
		b.Hint(ir.HintNop)
		b.Hint(ir.HintSpinPause)
		b.Return(b.Add(b.CastNative(b.Load64(buffer)), x))
		unit, err := b.Lower()
		if err != nil {
			t.Fatalf("tier %d: %v", tier, err)
		}
		template, err := unit.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := template.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		var word [2]uintptr
		var pin runtime.Pinner
		pin.Pin(&word)
		got, err := code.Call(uintptr(unsafe.Pointer(&word[0])), 0x5a5a)
		pin.Unpin()
		code.Close()
		if err != nil || got != 0xb4b4 || word[0] != 0x5a5a {
			t.Errorf("tier %d: got %#x, %v; stored %#x", tier, got, err, word[0])
		}
	}
}

func TestHintBuilderErrors(t *testing.T) {
	for _, kind := range []ir.HintKind{0, 3} {
		b := nyanjit.NewBuilder()
		b.Hint(kind)
		b.Return(b.Const(0))
		if _, err := b.Finish(); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("kind %d: %v", kind, err)
		}
	}
}
