package compile_test

import (
	"fmt"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// atomicOrderListing lowers body for architecture at tier, with the CPU
// extensions given, and returns the listing in lower case.
func atomicOrderListing(t *testing.T, architecture string, tier compile.Tier, extensions []string, body func(b *n.Builder, address, value n.Value)) string {
	t.Helper()
	b := n.NewBuilder()
	address, value := b.ParamBits(ir.NativeWidth), b.ParamBits(32)
	body(b, address, value)
	input := finishCrossAssembly(t, b)
	spec := compile.TargetSpec{Architecture: architecture, Tier: tier}
	if extensions != nil {
		spec.CPU = abi.CPUProfile{Extensions: extensions}
	}
	target, err := compile.NewTarget(spec)
	if err != nil {
		t.Fatal(err)
	}
	unit, err := compile.Lower(target, input, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	text, err := unit.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return strings.ToLower(text)
}

// TestAtomicOrderListings checks the one-way orders' forms on every target
// at both tiers: what each must contain, and the sequentially consistent
// instructions it must not.
func TestAtomicOrderListings(t *testing.T) {
	load := func(order ir.MemoryOrder) func(b *n.Builder, address, value n.Value) {
		return func(b *n.Builder, address, _ n.Value) {
			b.Return(b.CastUnsigned(b.AtomicLoadOrder(address, 32, order), 64))
		}
	}
	store := func(order ir.MemoryOrder) func(b *n.Builder, address, value n.Value) {
		return func(b *n.Builder, address, value n.Value) {
			b.AtomicStoreOrder(address, value, order)
			b.Return(b.Const(0))
		}
	}
	fence := func(order ir.MemoryOrder) func(b *n.Builder, address, value n.Value) {
		return func(b *n.Builder, address, value n.Value) {
			b.Store32(address, value)
			b.FenceOrder(order)
			b.Return(b.CastUnsigned(b.Load32(address), 64))
		}
	}
	acquire, release, storeStore := ir.MemoryOrderAcquire, ir.MemoryOrderRelease, ir.MemoryOrderStoreStore
	cases := []struct {
		architecture string
		extensions   []string
		name         string
		body         func(b *n.Builder, address, value n.Value)
		want, not    []string
	}{
		{"arm64", nil, "acquire", load(acquire), []string{"ldar "}, []string{"ldapr"}},
		{"arm64", []string{"lrcpc"}, "acquire", load(acquire), []string{"ldapr "}, []string{"ldar "}},
		{"arm64", []string{"lrcpc"}, "sequential", load(ir.MemoryOrderSequential), []string{"ldar "}, []string{"ldapr"}},
		{"arm64", nil, "release", store(release), []string{"stlr "}, []string{"dmb"}},
		{"arm64", nil, "fence acquire", fence(acquire), []string{"dmb ishld"}, []string{"dmb ish\n"}},
		{"arm64", nil, "fence store", fence(storeStore), []string{"dmb ishst"}, []string{"dmb ish\n"}},
		{"amd64", nil, "acquire", load(acquire), []string{"mov"}, []string{"xchg", "fence"}},
		{"amd64", nil, "release", store(release), []string{"mov dword ptr"}, []string{"xchg", "fence"}},
		{"amd64", nil, "fence acquire", fence(acquire), nil, []string{"fence"}},
		{"amd64", nil, "fence store", fence(storeStore), nil, []string{"fence"}},
		{"386", nil, "release", store(release), []string{"mov dword ptr"}, []string{"xchg", "fence"}},
		{"386", nil, "fence acquire", fence(acquire), nil, []string{"fence"}},
		{"386", nil, "fence store", fence(storeStore), nil, []string{"fence"}},
		{"riscv64", nil, "acquire", load(acquire), []string{"fence r, rw"}, []string{"fence rw, rw"}},
		{"riscv64", nil, "release", store(release), []string{"fence rw, w"}, []string{"fence rw, rw"}},
		{"riscv64", nil, "fence acquire", fence(acquire), []string{"fence r, rw"}, []string{"fence rw, rw"}},
		{"riscv64", nil, "fence store", fence(storeStore), []string{"fence w, w"}, []string{"fence rw, rw"}},
		{"ppc64le", nil, "acquire", load(acquire), []string{"isync"}, []string{"\tsync", " sync", "lwsync"}},
		{"ppc64le", nil, "release", store(release), []string{"lwsync"}, []string{"\tsync", " sync"}},
		{"ppc64le", nil, "fence acquire", fence(acquire), []string{"lwsync"}, []string{"\tsync", " sync"}},
		{"ppc64le", nil, "fence store", fence(storeStore), []string{"lwsync"}, []string{"\tsync", " sync"}},
		{"loong64", nil, "acquire", load(acquire), []string{"dbar 0x14"}, []string{"dbar 0\n"}},
		{"loong64", nil, "release", store(release), []string{"dbar 0x12"}, []string{"dbar 0\n"}},
		{"loong64", nil, "fence acquire", fence(acquire), []string{"dbar 0x14"}, []string{"dbar 0\n"}},
		{"loong64", nil, "fence store", fence(storeStore), []string{"dbar 0x1a"}, []string{"dbar 0\n"}},
	}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("tier%d/%s%v/%s", tier, c.architecture, c.extensions, c.name), func(t *testing.T) {
				text := atomicOrderListing(t, c.architecture, tier, c.extensions, c.body) + "\n"
				for _, w := range c.want {
					if !strings.Contains(text, w) {
						t.Errorf("listing lacks %q:\n%s", w, text)
					}
				}
				for _, w := range c.not {
					if strings.Contains(text, w) {
						t.Errorf("listing has %q:\n%s", w, text)
					}
				}
			})
		}
	}
}

// TestAtomicOrderRejected checks that the builders and validation refuse an
// order an operation does not take.
func TestAtomicOrderRejected(t *testing.T) {
	cases := []struct {
		name string
		body func(b *n.Builder, address, value n.Value)
	}{
		{"load release", func(b *n.Builder, address, _ n.Value) { b.AtomicLoadOrder(address, 32, ir.MemoryOrderRelease) }},
		{"load store-store", func(b *n.Builder, address, _ n.Value) { b.AtomicLoadOrder(address, 32, ir.MemoryOrderStoreStore) }},
		{"store acquire", func(b *n.Builder, address, value n.Value) { b.AtomicStoreOrder(address, value, ir.MemoryOrderAcquire) }},
		{"store store-store", func(b *n.Builder, address, value n.Value) {
			b.AtomicStoreOrder(address, value, ir.MemoryOrderStoreStore)
		}},
		{"fence release", func(b *n.Builder, _, _ n.Value) { b.FenceOrder(ir.MemoryOrderRelease) }},
		{"fence undefined", func(b *n.Builder, _, _ n.Value) { b.FenceOrder(4) }},
	}
	for _, c := range cases {
		b := n.NewBuilder()
		address, value := b.ParamBits(ir.NativeWidth), b.ParamBits(32)
		c.body(b, address, value)
		b.Return(b.Const(0))
		if _, err := testFinishRaw(b); err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
}
