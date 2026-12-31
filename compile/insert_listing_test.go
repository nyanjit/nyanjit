package compile_test

import (
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// nyanccFieldStore is nyancc's whole-access bit-field store (2026-12-31):
// the field's part of v, k bits at bit s of the W-bit word at p+offset,
// merged at R bits with a keep mask cut to W bits. A nonzero shr selects a
// later access, whose part is And(ShiftRight(w, shr), mask) at bit 0.
func nyanccFieldStore(b *n.Builder, p, v n.Value, offset uint64, W, R, s, k, shr uint8) {
	w := b.CastUnsigned(v, R)
	mask := (uint64(1)<<k - 1) << s
	var part n.Value
	if shr != 0 {
		part = b.And(b.ShiftRight(w, shr), b.ConstBits(R, mask))
	} else {
		part = w
		if s != 0 {
			part = b.ShiftLeft(w, s)
		}
		part = b.And(part, b.ConstBits(R, mask))
	}
	at := p
	if offset != 0 {
		at = b.Add(p, b.Const(offset))
	}
	prev := b.CastUnsigned(b.LoadBits(at, W), R)
	x := b.Or(b.And(prev, b.ConstBits(R, ^mask&(uint64(1)<<W-1))), part)
	b.StoreBits(at, b.CastUnsigned(x, W))
}

func insertListing(t *testing.T, arch string, tier compile.Tier, p *ir.SealedProgram) []string {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier, Architecture: arch})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
	if err != nil {
		t.Fatal(err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(l), "\n") {
		line = strings.TrimSpace(line)
		if i := strings.IndexAny(line, " :"); i >= 0 {
			line = strings.TrimSpace(strings.TrimPrefix(line[i:], ":"))
		}
		lines = append(lines, line)
	}
	return lines
}

// TestInsertListings fixes the listings of nyancc's bit-field stores on the
// three targets with an insert, at both tiers. The narrowing cast before
// each store (bstrpick.d, rldicl) is the store's, not the insert's; arm64's
// narrow stores read past it.
func TestInsertListings(t *testing.T) {
	type want map[string]string
	cases := []struct {
		name  string
		build func(b *n.Builder, p, v n.Value)
		want  want
	}{
		{"byte W8 R32 s4 k4", func(b *n.Builder, p, v n.Value) { nyanccFieldStore(b, p, v, 0, 8, 32, 4, 4, 0) }, want{
			"arm64":   "ldrb W2, [X0]|bfi W2, W1, #4, #4|strb W2, [X0]|ret",
			"loong64": "bstrpick.d r5, r5, 31, 0|ld.bu r6, 0(r4)|bstrins.d r6, r5, 7, 4|bstrpick.d r5, r6, 7, 0|st.b r5, 0(r4)|jirl r0, r1, 0",
			"ppc64le": "rldicl r4, r4, 0, 32|lbz r5, 0(r3)|rldimi r5, r4, 4, 56|rldicl r4, r5, 0, 56|stb r4, 0(r3)|blr",
		}},
		{"two accesses, the later by ShiftRight", func(b *n.Builder, p, v n.Value) {
			nyanccFieldStore(b, p, v, 0, 16, 32, 4, 12, 0)
			nyanccFieldStore(b, p, v, 2, 8, 32, 0, 4, 12)
		}, want{
			"arm64":   "ubfm X1, X1, #0, #31|ldrh W2, [X0]|bfi W2, W1, #4, #12|strh W2, [X0]|lsr W1, W1, #12|ldrb W2, [X0, #2]|bfxil W2, W1, #0, #4|strb W2, [X0, #2]|ret",
			"loong64": "bstrpick.d r5, r5, 31, 0|ld.hu r6, 0(r4)|bstrins.d r6, r5, 15, 4|bstrpick.d r6, r6, 15, 0|st.h r6, 0(r4)|srli.d r5, r5, 12|ld.bu r6, 2(r4)|bstrins.d r6, r5, 3, 0|bstrpick.d r5, r6, 7, 0|st.b r5, 2(r4)|jirl r0, r1, 0",
			"ppc64le": "rldicl r4, r4, 0, 32|lhz r5, 0(r3)|rldimi r5, r4, 4, 48|rldicl r5, r5, 0, 48|sth r5, 0(r3)|rldicl r4, r4, 52, 12|lbz r5, 2(r3)|rldimi r5, r4, 0, 60|rldicl r4, r5, 0, 56|stb r4, 2(r3)|blr",
		}},
	}
	for _, c := range cases {
		b := n.NewBuilder()
		p := b.ParamBits(64)
		v := b.ParamBits(32)
		c.build(b, p, v)
		b.Results()
		b.Return()
		prog, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		for _, arch := range []string{"arm64", "loong64", "ppc64le"} {
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				got := strings.Join(insertListing(t, arch, tier, prog), "|")
				if w := c.want[arch]; got != w {
					t.Errorf("%s %s tier %d:\n got %s\nwant %s", c.name, arch, tier, got, w)
				}
			}
		}
	}
}
