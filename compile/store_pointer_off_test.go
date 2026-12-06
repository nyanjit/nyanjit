//go:build !(nyanjit_go_write_barrier && !nyanjit_no_goregister && linux && (amd64 || arm64) && go1.27 && !go1.28)

package compile_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestStorePointerNeedsTag checks that a build without the
// nyanjit_go_write_barrier tag (or on a host or Go release it does not
// cover) refuses OpStorePointer on every target, tier and front end with
// ErrUnsupported, naming the tag; the IR still validates it.
func TestStorePointerNeedsTag(t *testing.T) {
	t.Run("engine", storePointerNeedsTag)
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		storePointerNeedsTag(t)
	})
	e := compile.NewEmitter()
	fragment := &ir.Program{Result: 3, Instructions: []ir.Instruction{
		{Op: ir.OpConst, Imm: 0x1000}, {Op: ir.OpConst, Imm: 0}, {Op: ir.OpStorePointer, A: 0, B: 1}, {Op: ir.OpConst, Imm: 7},
	}}
	if err := e.AppendProgram(fragment); err != nil {
		t.Fatal(err)
	}
	if err := e.Exit(); err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}}
	if _, err := e.EmitAssembly(target, f); !errors.Is(err, compile.ErrUnsupported) || !strings.Contains(err.Error(), "nyanjit_go_write_barrier") {
		t.Fatalf("Emitter: %v", err)
	}
}

func storePointerNeedsTag(t *testing.T) {
	f := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}}
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		bits := uint8(64)
		if arch == "386" {
			bits = 32
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			p := &ir.Program{Arity: 2, Result: 0, Instructions: []ir.Instruction{
				{Op: ir.OpParam, Bits: bits}, {Op: ir.OpParam}, {Op: ir.OpStorePointer, A: 0, B: 1},
			}}
			if err := p.Validate(); err != nil {
				t.Fatal(err)
			}
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier, Architecture: arch})
			if err != nil {
				t.Fatal(err)
			}
			_, err = compile.Lower(target, p, f)
			if !errors.Is(err, compile.ErrUnsupported) || !strings.Contains(err.Error(), "nyanjit_go_write_barrier") {
				t.Errorf("%s tier %v: Lower: %v", arch, tier, err)
			}
			s, err := compile.NewStream(target, f)
			if err != nil {
				t.Fatal(err)
			}
			b := builder.NewSegmentBuilder(s.Segment)
			address, _ := b.ParamNative()
			value, _ := b.Param()
			if err := b.StorePointer(address, value); err != nil {
				t.Fatal(err)
			}
			err = b.Return(address)
			if err == nil {
				err = b.End()
			}
			if err == nil {
				_, err = s.Unit()
			}
			if !errors.Is(err, compile.ErrUnsupported) {
				t.Errorf("%s tier %v: Stream: %v", arch, tier, err)
			}
		}
	}
}
