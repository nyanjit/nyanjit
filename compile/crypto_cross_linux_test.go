package compile_test

import (
	"errors"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func TestCryptoCross(t *testing.T) {
	// Keep each operation live in its own program. A failure on the first
	// instruction of a combined program would mask missing guards on the rest.
	for _, id := range []intrinsic.ID{
		intrinsic.CRC32C, intrinsic.SHA1NextE, intrinsic.SHA1Msg1, intrinsic.SHA1Msg2,
		intrinsic.SHA256Rounds2, intrinsic.SHA256Msg1, intrinsic.SHA256Msg2,
		intrinsic.SHA1C, intrinsic.SHA1P, intrinsic.SHA1M, intrinsic.SHA1H, intrinsic.SHA1SU0, intrinsic.SHA1SU1,
		intrinsic.SHA256H, intrinsic.SHA256H2, intrinsic.SHA256SU0, intrinsic.SHA256SU1,
		intrinsic.SHA1Rounds4(0), intrinsic.SHA1Rounds4(1), intrinsic.SHA1Rounds4(2), intrinsic.SHA1Rounds4(3),
	} {
		build := func(b *n.Builder) {
			if id == intrinsic.CRC32C {
				b.Return(b.Intrinsic(id, b.ParamBits(32), b.ParamBits(64)))
				return
			}
			ptr := b.ParamNative()
			x := b.VLoad(ir.Vec(4, 32), ptr)
			args := []n.Value{x, x}
			switch id {
			case intrinsic.SHA1H:
				args = args[:1]
			case intrinsic.SHA1C, intrinsic.SHA1P, intrinsic.SHA1M, intrinsic.SHA1SU0, intrinsic.SHA256Rounds2, intrinsic.SHA256H, intrinsic.SHA256H2, intrinsic.SHA256SU1:
				args = append(args, x)
			}
			b.VStore(ptr, b.Intrinsic(id, args...))
			b.Return(b.ConstBits(32, 0))
		}
		b := n.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(id, err)
		}
		for _, arch := range []string{"arm64", "amd64", "386", "loong64", "ppc64le", "riscv64"} {
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				spec := compile.TargetSpec{Architecture: arch, Tier: tier}
				if arch == "arm64" {
					spec.CPU.Extensions = []string{"crc32", "sha1", "sha2"}
				}
				if arch == "amd64" {
					spec.CPU.Extensions = []string{"sse4.2", "sha"}
				}
				target, err := compile.NewTarget(spec)
				if err != nil {
					t.Fatal(err)
				}
				f := compile.Func{CheckSegments: true}
				for _, bound := range []bool{false, true} {
					var u *compile.Unit
					if bound {
						b := n.NewBuilderFor(target, f)
						build(b)
						u, err = b.Lower()
					} else {
						u, err = compile.Lower(target, p, f)
					}
					if compile.CryptoLowering {
						if err != nil || u == nil {
							t.Fatalf("%s %s tier %d bound %t: %v", id, arch, tier, bound, err)
						}
					} else if u != nil || !errors.Is(err, compile.ErrUnsupported) || errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "nyanjit_crypto") || strings.Contains(err.Error(), "native execution") {
						t.Errorf("%s %s tier %d bound %t: unit=%t err=%v", id, arch, tier, bound, u != nil, err)
					}
				}
			}
		}
	}
	checkCryptoListings(t)
}

// TestCryptoRefusalInLoop checks that a bound Builder reports the
// Stream's refusal of a crypto operation in a loop block, not the
// failure of a later operation that could no longer append: SHA256H and
// AESE without -tags nyanjit_crypto, and AESE on arm64 without aes.
func TestCryptoRefusalInLoop(t *testing.T) {
	for _, id := range []intrinsic.ID{intrinsic.SHA256H, intrinsic.AESE} {
		if id == intrinsic.SHA256H && compile.CryptoLowering {
			continue
		}
		typ := ir.Vec(4, 32)
		if id == intrinsic.AESE {
			typ = ir.Vec(16, 8)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier, CPU: abi.CPUProfile{Extensions: []string{"sha2"}}})
			if err != nil {
				t.Fatal(err)
			}
			b := n.NewBuilderFor(target, compile.Func{CheckSegments: true, Context: compile.ContextExternal})
			ptr := b.ParamNative()
			v, i := b.Var(b.VLoad(typ, ptr)), b.Var(b.ConstNative(0))
			l := b.NewLabel()
			b.Bind(l)
			args := []n.Value{b.Get(v), b.Get(v), b.Get(v)}
			if id == intrinsic.AESE {
				args = args[:2]
			}
			b.Set(v, b.Intrinsic(id, args...))
			next := b.Add(b.Get(i), b.ConstNative(1))
			b.Set(i, next)
			b.Branch(b.CompareImmediate(next, ir.BranchNotEqual, 4), l)
			b.VStore(ptr, b.Get(v))
			b.Return(b.ConstNative(0))
			u, err := b.Lower()
			// Without the tag every crypto ID gets the tag's error.
			want := "nyanjit_crypto"
			if compile.CryptoLowering {
				want = "aes"
			}
			if u != nil || !errors.Is(err, compile.ErrUnsupported) || errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), want) {
				t.Errorf("%v tier %d: unit %t, %v", id, tier, u != nil, err)
			}
		}
	}
}
