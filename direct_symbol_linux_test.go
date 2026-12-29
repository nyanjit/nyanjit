package nyanjit_test

import (
	"encoding/binary"
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func TestPCRelativeSymbols(t *testing.T) {
	requireForeign(t)

	for arch, enc := range map[string]machine.RelocationEncoding{"arm64": machine.RelocARM64Branch26, "amd64": machine.RelocAMD64PCRel32, "386": machine.Reloc386PCRel32} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, PCRelativeSymbols: true}
			bad := f
			bad.Context = compile.ContextForeign
			if _, err := compile.NewStream(target, bad); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Fatal(err)
			}
			if arch == "amd64" {
				// AL must still carry the XMM count before CALL rel32.
				b := nyanjit.NewBuilderFor(target, f)
				arg := b.Param()
				sig := abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}, Results: []abi.Word{{Bits: 64}}}
				result := b.Call(abi.C, b.Symbol("typed"), sig, arg)
				if len(result) != 1 {
					t.Fatalf("typed call returned %d values", len(result))
				}
				b.Return(result[0])
				u, err := b.Lower()
				if err != nil {
					t.Fatal(err)
				}
				tmpl, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				rels := tmpl.Relocations()
				if len(rels) != 1 || rels[0].Encoding != enc || rels[0].Symbol != "typed" {
					t.Fatalf("typed call relocations: %+v", rels)
				}
				raw, err := tmpl.Bytes(execution.Symbols{"typed": 4096})
				if err != nil {
					t.Fatal(err)
				}
				off := rels[0].Offset
				if off < 6 || off+4 > len(raw) || raw[off-6] != 0xb8 || binary.LittleEndian.Uint32(raw[off-5:]) != 1 || raw[off-1] != 0xe8 {
					t.Fatalf("want MOV EAX,1 then CALL at offset %d in %x", off-1, raw)
				}
			}
			// The vector shapes pass their argument through a vector add,
			// which the optimized tier lowers through the SSA pipeline.
			for _, shape := range []string{"direct", "off", "slot", "tail", "vector", "vector tail"} {
				vector := strings.HasPrefix(shape, "vector")
				tail := strings.HasSuffix(shape, "tail")
				if shape == "tail" && arch != "arm64" {
					continue
				}
				f.PCRelativeSymbols = shape != "off"
				b := nyanjit.NewBuilderFor(target, f)
				a := b.ParamNative()
				if vector {
					x := b.Splat(ir.Vec(4, 32), b.CastUnsigned(a, 32))
					a = b.CastNative(b.ExtractLane(b.Add(x, x), 1))
				}
				fn := b.Symbol("mix")
				if shape == "slot" {
					if arch == "386" {
						fn = b.CastNative(b.Load32(fn))
					} else {
						fn = b.Load64(fn)
					}
				}
				if tail {
					b.TailCallC(fn, a)
				} else {
					b.Return(b.CastNative(b.CallC(fn, a)))
				}
				unit, err := b.Lower()
				if err != nil {
					t.Fatalf("%s %d %s: %v", arch, tier, shape, err)
				}
				listing, err := unit.Listing()
				if err != nil {
					t.Fatal(err)
				}
				tpl, err := unit.Template()
				if err != nil {
					t.Fatal(err)
				}
				rel := tpl.Relocations()
				if len(rel) != 1 || rel[0].Symbol != "mix" {
					t.Fatalf("%s: %+v\n%s", arch, rel, listing)
				}
				// amd64 and 386 have no direct tail call: the exit loads the
				// symbol into the call-target register.
				if shape == "off" || shape == "slot" || tail && arch != "arm64" {
					if rel[0].Encoding == enc {
						t.Fatal(listing)
					}
					continue
				}
				if rel[0].Encoding != enc || !strings.Contains(listing, "<mix>") {
					t.Fatalf("%s: %+v\n%s", arch, rel, listing)
				}
				t.Logf("%s %d %s\n%s", arch, tier, shape, listing)
				if _, err := tpl.Bind(nil); !errors.Is(err, execution.ErrInvalidCodeOptions) {
					t.Fatal(err)
				}
				bindings := execution.Symbols{"mix": 4096}
				if _, err := tpl.BindIn(nil, bindings); !errors.Is(err, execution.ErrInvalidCodeOptions) {
					t.Fatalf("BindIn: %v", err)
				}
				if _, err := tpl.Bytes(nil); !errors.Is(err, machine.ErrUnboundSymbol) {
					t.Fatalf("unbound Bytes: %v", err)
				}
				raw, err := tpl.Bytes(bindings)
				if err != nil {
					t.Fatal(err)
				}
				off := rel[0].Offset
				want := uint32(0)
				if arch == "arm64" {
					want = 0x94000000
					if tail {
						want = 0x14000000
					}
				} else if raw[off-1] != 0xe8 {
					t.Fatal(listing)
				}
				if binary.LittleEndian.Uint32(raw[off:]) != want {
					t.Fatal("patched object placeholder")
				}
				linked, err := tpl.LinkAt(bindings, 2048)
				if err != nil {
					t.Fatal(err)
				}
				if arch == "arm64" {
					want |= uint32(2048-off) / 4
				} else {
					want = uint32(2048 - off - 4)
				}
				if binary.LittleEndian.Uint32(linked[off:]) != want {
					t.Fatal("wrong displacement")
				}
				if runtime.GOARCH != arch {
					continue
				}
				// Place caller and callee in one image. The common slide cancels.
				leaf := nyanjit.NewBuilderFor(target, f)
				leaf.Return(leaf.Add(leaf.ParamNative(), leaf.ConstNative(17)))
				lu, err := leaf.Lower()
				if err != nil {
					t.Fatal(err)
				}
				lt, err := lu.Template()
				if err != nil {
					t.Fatal(err)
				}
				body, err := lt.Bytes(nil)
				if err != nil {
					t.Fatal(err)
				}
				image, err := tpl.LinkAt(execution.Symbols{"mix": uint64(len(raw))}, 0)
				if err != nil {
					t.Fatal(err)
				}
				width := uint8(64)
				if arch == "386" {
					width = 32
				}
				code, err := execution.NewCode(append(image, body...), execution.CodeOptions{Foreign: true, StackBytes: 4096, Signature: abi.Signature{Params: []abi.Word{{Kind: abi.WordUnsigned, Bits: width}}}}, nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call(25)
				code.Close()
				wantResult := uintptr(42)
				if vector {
					wantResult = 2*25 + 17
				}
				if err != nil || got != wantResult {
					t.Fatalf("%s %d %s: %d %v", arch, tier, shape, got, err)
				}
			}
		}
	}
}
