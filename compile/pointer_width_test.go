package compile_test

import (
	"errors"
	"strconv"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

type pointerWidthRecord struct{ A, B uint64 }

// TestWordPointerWidth checks the WordPointer width rule in every pipeline:
// a fixed WordPointer word of other than the target's pointer width is an
// invalid function, at an entry or a call; a native one is the target's.
// A Data view's parameter is a native word, and the program's
// HostPointerBits binds it to the width of the process that built it.
func TestWordPointerWidth(t *testing.T) {
	p64 := abi.Word{Kind: abi.WordPointer, Bits: 64}
	p32 := abi.Word{Kind: abi.WordPointer, Bits: 32}
	u := abi.Word{Bits: 64}
	managed := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
	cases := []struct {
		name, arch string
		build      func(b *n.Builder)
		valid      bool
	}{
		{"64-bit parameter on 386", "386", func(b *n.Builder) { b.Return(b.CastUnsigned(b.ParamWord(p64), 64)) }, false},
		{"32-bit parameter on amd64", "amd64", func(b *n.Builder) { b.Return(b.CastUnsigned(b.ParamWord(p32), 64)) }, false},
		{"64-bit result on 386", "386", func(b *n.Builder) {
			b.Results(p64)
			b.Return(b.ParamWord(u))
		}, false},
		{"64-bit call word on 386", "386", func(b *n.Builder) {
			v := b.Call(abi.Go, b.ConstNative(0x1000), abi.Signature{Params: []abi.Word{u}, Results: []abi.Word{p64}}, b.ParamWord(u))
			b.Return(v[0])
		}, false},
		{"pointer-width words", "386", func(b *n.Builder) {
			v := b.Call(abi.Go, b.ConstNative(0x1000), abi.Signature{Params: []abi.Word{p32}, Results: []abi.Word{p32}}, b.ParamWord(p32))
			b.Results(p32)
			b.Return(v[0])
		}, true},
		{"native pointer words on 386", "386", func(b *n.Builder) {
			pn := abi.Word{Kind: abi.WordPointer, Bits: ir.NativeWidth}
			v := b.Call(abi.Go, b.ConstNative(0x1000), abi.Signature{Params: []abi.Word{pn}, Results: []abi.Word{pn}}, b.ParamWord(pn))
			b.Results(pn)
			b.Return(v[0])
		}, true},
		// A PointerParam embeds this host's layouts (HostPointerBits), so
		// it lowers for 386 only when built by a 32-bit process.
		{"PointerParam from this host on 386", "386", func(b *n.Builder) {
			d := n.PointerParam[pointerWidthRecord](b)
			b.Return(d.Field("B"))
		}, strconv.IntSize == 32},
		{"PointerParam from this host on amd64", "amd64", func(b *n.Builder) {
			d := n.PointerParam[pointerWidthRecord](b)
			b.Return(d.Field("B"))
		}, strconv.IntSize == 64},
	}
	pipelines := []struct {
		name string
		tier compile.Tier
		ssa  bool
	}{{"baseline", compile.TierBaseline, false}, {"optimized", compile.TierOptimized, false}, {"ssa", compile.TierOptimized, true}}
	for _, pl := range pipelines {
		for _, c := range cases {
			t.Run(pl.name+"/"+c.name, func(t *testing.T) {
				if pl.ssa {
					compile.WithSSAPipeline(t)
				}
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: pl.tier})
				if err != nil {
					t.Fatal(err)
				}
				b := n.NewBuilder()
				c.build(b)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				_, err = compile.Lower(target, p, managed)
				switch {
				case c.valid && err != nil:
					t.Fatalf("lower: %v", err)
				case !c.valid && !errors.Is(err, compile.ErrInvalidFunction):
					t.Fatalf("lower: %v, want ErrInvalidFunction", err)
				}
			})
		}
	}
}
