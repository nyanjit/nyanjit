package compile_test

import (
	"errors"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestEBPFRefusals checks that eBPF refuses, with ErrUnsupported, what its
// VM cannot run (.agents/docs/ebpf-target-design.md, section 3).
func TestEBPFRefusals(t *testing.T) {
	cases := []struct {
		name  string
		f     func(*compile.Func)
		build func(b *n.Builder, x n.Value)
	}{
		{"go-abi", func(f *compile.Func) { f.ABI = abi.Go }, nil},
		{"managed", func(f *compile.Func) { f.Context = compile.ContextGoManaged }, nil},
		{"native", func(f *compile.Func) { f.Context = compile.ContextNative }, nil},
		{"harden", func(f *compile.Func) { f.Harden = true }, nil},
		{"fault", nil, func(b *n.Builder, x n.Value) {
			l := b.NewLabel()
			v := b.Load64(x)
			b.OnFault(l)
			b.Return(v)
			b.Bind(l)
			b.Return(b.Const(0))
		}},
		{"tail", nil, func(b *n.Builder, x n.Value) { b.TailCallC(b.Symbol("leaf"), x) }},
		{"go-call", nil, func(b *n.Builder, x n.Value) { b.Return(b.CallGo(b.Symbol("leaf"), x)) }},
		{"indirect", nil, func(b *n.Builder, x n.Value) { b.Return(b.CallC(b.CastNative(x), x)) }},
		{"syscall", nil, func(b *n.Builder, x n.Value) { b.Return(b.Syscall(b.Const(1), x)) }},
		{"math", nil, func(b *n.Builder, x n.Value) {
			b.Return(b.Intrinsic(intrinsic.FFloor, x))
		}},
		{"frame-address", nil, func(b *n.Builder, x n.Value) { b.Return(b.FrameAddress()) }},
		{"return-address", nil, func(b *n.Builder, x n.Value) { b.Return(b.ReturnAddress()) }},
		{"checkpoint", nil, func(b *n.Builder, x n.Value) { b.Return(b.Checkpoint(b.CastNative(x), b.CastNative(x))) }},
	}
	for _, path := range ebpfPaths {
		for _, c := range cases {
			t.Run(path.name+"/"+c.name, func(t *testing.T) {
				path.begin(t)
				build := func(b *n.Builder) {
					x := b.Param()
					if c.build != nil {
						c.build(b, x)
					} else {
						b.Return(x)
					}
				}
				b := n.NewBuilder()
				build(b)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				f := ebpfFuncOptions()
				if c.f != nil {
					c.f(&f)
				}
				if _, err = compile.Lower(path.target(t), p, f); !errors.Is(err, compile.ErrUnsupported) {
					t.Fatalf("got %v, want ErrUnsupported", err)
				}
				// A Stream refuses it too: the engine applies the same
				// refusals, and a TierOptimized recording lowers as Lower.
				if _, err := ebpfStream(t, path, f, build); !errors.Is(err, compile.ErrUnsupported) {
					t.Fatalf("Stream: got %v, want ErrUnsupported", err)
				}
			})
		}
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	// The unit of an accepted function has no frame or fault table.
	b := n.NewBuilder()
	b.Return(b.Param())
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, ebpfFuncOptions())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.FrameTable(); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("FrameTable: got %v, want ErrUnsupported", err)
	}
	if _, err := u.FaultTable(); !errors.Is(err, compile.ErrUnsupported) {
		t.Errorf("FaultTable: got %v, want ErrUnsupported", err)
	}
}

// TestEBPFBranchReach checks that a branch beyond cpu v3's 16-bit reach,
// which has no long form, is ErrBackendLimit.
func TestEBPFBranchReach(t *testing.T) {
	b := n.NewBuilder()
	x, y := b.Param(), b.Param()
	l := b.NewLabel()
	b.Branch(b.Compare(x, ir.BranchLess, y), l)
	v := x
	for i := range 40000 {
		v = b.Add(b.Mul(v, y), b.Const(uint64(i)*0x123456789))
	}
	b.Return(v)
	b.Bind(l)
	b.Return(y)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			if _, err := compile.Lower(path.target(t), p, ebpfFuncOptions()); !errors.Is(err, compile.ErrBackendLimit) {
				t.Fatalf("got %v, want ErrBackendLimit", err)
			}
		})
	}
}
