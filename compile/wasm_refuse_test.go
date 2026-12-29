package compile_test

import (
	"errors"
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestWasmRefusals checks that Wasm refuses, with ErrUnsupported, what
// its engine cannot run and what step 4c has yet to lower
// (.agents/docs/wasm-target-design.md, section 3), at both tiers.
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
		{"tail-extension", nil, func(s *compile.TargetSpec) { s.CPU = abi.CPUProfile{Extensions: []string{"tail-call"}} },
			func(b *n.Builder, x n.Value) { b.TailCallC(b.Symbol("leaf"), x) }},
		{"go-call", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.CallGo(b.Symbol("leaf"), x)) }},
		{"indirect", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.CallC(b.CastNative(x), x)) }},
		{"symbol-value", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.Add(b.Symbol("leaf"), b.CastNative(x))) }},
		{"symbol-store", nil, nil, func(b *n.Builder, x n.Value) {
			b.Store64(b.CastUnsigned(x, 64), b.CastUnsigned(b.Symbol("leaf"), 64))
			b.Return(x)
		}},
		{"syscall", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.Syscall(b.Const(1), x)) }},
		{"math-table", nil, nil, func(b *n.Builder, x n.Value) {
			b.Return(b.CastUnsigned(b.FSin(b.CastUnsigned(x, 64)), 32))
		}},
		{"math-cos", nil, nil, func(b *n.Builder, x n.Value) {
			b.Return(b.CastUnsigned(b.Intrinsic(intrinsic.FCos, b.CastUnsigned(x, 64)), 32))
		}},
		{"fma", nil, nil, func(b *n.Builder, x n.Value) {
			y := b.CastUnsigned(x, 64)
			b.Return(b.CastUnsigned(b.FMA(y, y, y), 32))
		}},
		{"vector", nil, nil, func(b *n.Builder, x n.Value) {
			v := b.Splat(ir.Vec(4, 32), b.CastUnsigned(x, 32))
			b.Return(b.ExtractLane(b.Add(v, v), 1))
		}},
		{"stack-area", nil, nil, nil},
		{"atomic", nil, nil, func(b *n.Builder, x n.Value) { b.Return(b.AtomicAdd(x, x)) }},
		{"fence", nil, nil, func(b *n.Builder, x n.Value) { b.Fence(); b.Return(x) }},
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
				if c.name == "stack-area" {
					q := p.Clone()
					q.StackAreas = []ir.StackArea{{Bytes: 32, Align: 8}}
					q.Instructions = append(q.Instructions[:len(q.Instructions):len(q.Instructions)], ir.Instruction{Op: ir.OpStackAddress})
					if p, err = ir.SealOwned(q); err != nil {
						t.Fatal(err)
					}
				}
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
	// A Stream is not lowered yet, at either tier.
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		if _, err := compile.NewStream(wasmTarget(t, tier), wasmFuncOptions()); !errors.Is(err, compile.ErrUnsupported) {
			t.Errorf("NewStream at tier %d: got %v, want ErrUnsupported", tier, err)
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
