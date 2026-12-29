package compile_test

import (
	"errors"
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestWasmRefusals checks that Wasm refuses, with ErrUnsupported, what
// its engine cannot run (.agents/docs/wasm-target-design.md, section 3),
// tail calls without the "tail-call" extension, and memory64, at both
// tiers.
func TestWasmRefusals(t *testing.T) {
	cases := []struct {
		name  string
		f     func(*compile.Func)
		spec  func(*compile.TargetSpec)
		build func(b *n.Builder, x n.Value)
	}{
		{"go-abi", func(f *compile.Func) { f.ABI = abi.Go }, nil, nil},
		{"managed", func(f *compile.Func) { f.Context = compile.ContextGoManaged }, nil, nil},
		{"native", func(f *compile.Func) { f.Context = compile.ContextNative }, nil, nil},
		{"foreign", func(f *compile.Func) { f.Context = compile.ContextForeign }, nil, nil},
		{"harden", func(f *compile.Func) { f.Harden = true }, nil, nil},
		{"memory64", nil, func(s *compile.TargetSpec) { s.CPU = abi.CPUProfile{Extensions: []string{"memory64"}} }, nil},
		{"fault", nil, nil, func(b *n.Builder, x n.Value) {
			l := b.NewLabel()
			v := b.Load64(x)
			b.OnFault(l)
			b.Return(v)
			b.Bind(l)
			b.Return(b.Const(0))
		}},
		{"tail", nil, nil, func(b *n.Builder, x n.Value) { b.TailCallC(b.Symbol("leaf"), x) }},
		{"go-call", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.CallGo(b.Symbol("leaf"), x)) }},
		{"syscall", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.Syscall(b.Const(1), x)) }},
		{"frame-address", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.FrameAddress()) }},
		{"return-address", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.ReturnAddress()) }},
		{"checkpoint", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.Checkpoint(b.CastNative(x), b.CastNative(x))) }},
		{"store-pointer", func(f *compile.Func) { f.Context = compile.ContextGoManaged }, nil, func(b *n.Builder, x n.Value) {
			b.StorePointer(b.CastNative(x), b.CastNative(x))
			b.Return(x)
		}},
	}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("%d/%s", tier, c.name), func(t *testing.T) {
				b := n.NewBuilder()
				x := b.Param()
				if c.build != nil {
					c.build(b, x)
				} else {
					b.Return(x)
				}
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				f := wasmFuncOptions()
				if c.f != nil {
					c.f(&f)
				}
				spec := compile.TargetSpec{Architecture: "wasm", Tier: tier}
				if c.spec != nil {
					c.spec(&spec)
				}
				target, err := compile.NewTarget(spec)
				if err != nil {
					t.Fatal(err)
				}
				_, err = compile.Lower(target, p, f)
				if !errors.Is(err, compile.ErrUnsupported) {
					t.Fatalf("got %v, want ErrUnsupported", err)
				}
			})
		}
	}
	// A Stream refuses the same at Unit, at either tier.
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		b := n.NewBuilderFor(wasmTarget(t, tier), wasmFuncOptions())
		x := b.Param()
		b.Return(b.Syscall(b.Const(1), x))
		if _, err := b.Lower(); !errors.Is(err, compile.ErrUnsupported) {
			t.Errorf("a Stream's system call at tier %d: got %v, want ErrUnsupported", tier, err)
		}
	}
	// The unit of an accepted function has no frame or fault table, no
	// register scopes, and its template does not bind; LoopAlignment is
	// ignored.
	b := n.NewBuilder()
	x := b.Param()
	b.Return(b.CallC(b.Symbol("leaf"), x))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", LoopAlignment: 64})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, wasmFuncOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.FrameTable(); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("FrameTable: got %v, want ErrUnsupported", err)
	}
	if _, err := u.FaultTable(); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("FaultTable: got %v, want ErrUnsupported", err)
	}
	if _, err := u.RegisterScopes(); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("RegisterScopes: got %v, want ErrUnsupported", err)
	}
	tpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.Bind(execution.Symbols{"leaf": 0x1000}); err == nil {
		t.Error("Bind: a Wasm template bound")
	}
	if _, err := tpl.Bytes(nil); err != nil {
		t.Errorf("Bytes: %v", err)
	}
	if len(tpl.Relocations()) != 1 {
		t.Errorf("relocations %+v, want the call's", tpl.Relocations())
	}
}
