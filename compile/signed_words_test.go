package compile_test

import (
	"regexp"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// signExtensions matches each target's sign-extension instructions in a
// listing: movsx; on 386 also the SAR of a SHL/SAR pair; SBFM; riscv64's
// SRAI pair half and ADDIW; loong64's EXT.W.B/H and SLLI.W; ppc64le's
// EXTSB/H/W.
var signExtensions = map[string]*regexp.Regexp{
	"amd64":   regexp.MustCompile(`\bmovsx\b`),
	"386":     regexp.MustCompile(`\bmovsx\b|\bsar E\w+, (?:24|16)\b`),
	"arm64":   regexp.MustCompile(`\bsbfm\b|\bsxt[bhw]\b`),
	"riscv64": regexp.MustCompile(`\bsrai x\d+, x\d+, (?:56|48)\b|\baddiw x\d+, x\d+, 0\b`),
	"loong64": regexp.MustCompile(`\bext\.w\.[bh]\b|\bslli\.w r\d+, r\d+, 0\b`),
	"ppc64le": regexp.MustCompile(`\bexts[bhw]\.?\s`),
}

// signedListing lowers build for arch at tier (through the SSA pipeline when
// the caller set it) and returns the listing.
func signedListing(t *testing.T, arch string, tier compile.Tier, f compile.Func, build func(b *n.Builder)) string {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilderFor(target, f)
	build(b)
	u, err := b.Lower()
	if err != nil {
		t.Fatalf("%s: %v", arch, err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestSignedWordListing checks where WordSigned words change code, on six
// targets at both tiers and through the SSA pipeline: a C call sign-extends
// its WordSigned 8- and 16-bit arguments on amd64, 386, riscv64 and loong64
// (whose 32-bit ones are extended whatever their kind) and its 8-, 16- and
// 32-bit ones on ppc64le, and none on arm64; a C entry sign-extends a
// narrow WordSigned result, unless compiled with Func.ZeroExtendedNarrow;
// a Go call's and a Go entry's code is the same for either kind.
func TestSignedWordListing(t *testing.T) {
	arguments := map[string]int{"amd64": 2, "386": 2, "arm64": 0, "riscv64": 2, "loong64": 2, "ppc64le": 3}
	external := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	managed := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true}
	word := func(kind abi.WordKind, w uint8) abi.Word { return abi.Word{Kind: kind, Bits: w} }
	call := func(flavor abi.Flavor, kind abi.WordKind) func(b *n.Builder) {
		return func(b *n.Builder) {
			x := b.Param()
			// No adjacent narrow arguments: 386 Go calls refuse them.
			sig := abi.Signature{Params: []abi.Word{word(kind, 8), word(kind, 32), word(kind, 16)}, Results: []abi.Word{word(kind, 16)}}
			r := b.Call(flavor, b.ConstNative(0x1000), sig, b.CastUnsigned(x, 8), b.CastUnsigned(x, 32), b.CastUnsigned(x, 16))[0]
			b.Return(b.CastUnsigned(r, 64))
		}
	}
	result := func(kind abi.WordKind) func(b *n.Builder) {
		return func(b *n.Builder) {
			x := b.Param()
			b.Results(word(kind, 16))
			b.Return(b.Add(b.CastUnsigned(x, 16), b.ConstBits(16, 3)))
		}
	}
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		count := func(listing string) int { return len(signExtensions[arch].FindAllString(listing, -1)) }
		run := func(t *testing.T, tier compile.Tier) {
			signed, unsigned := signedListing(t, arch, tier, external, call(abi.C, abi.WordSigned)), signedListing(t, arch, tier, external, call(abi.C, abi.WordUnsigned))
			if d := count(signed) - count(unsigned); d != arguments[arch] {
				t.Errorf("C call: %d more sign extensions with WordSigned arguments, want %d:\n%s\nunsigned:\n%s", d, arguments[arch], signed, unsigned)
			}
			if arch == "arm64" && signed != unsigned {
				t.Errorf("C call: WordSigned arguments change arm64 code:\n%s\nunsigned:\n%s", signed, unsigned)
			}
			if signed, unsigned := signedListing(t, arch, tier, managed, call(abi.Go, abi.WordSigned)), signedListing(t, arch, tier, managed, call(abi.Go, abi.WordUnsigned)); signed != unsigned {
				t.Errorf("Go call: WordSigned words change code:\n%s\nunsigned:\n%s", signed, unsigned)
			}
			signed, unsigned = signedListing(t, arch, tier, compile.Func{ABI: abi.C}, result(abi.WordSigned)), signedListing(t, arch, tier, compile.Func{ABI: abi.C}, result(abi.WordUnsigned))
			if d := count(signed) - count(unsigned); d != 1 {
				t.Errorf("C entry: %d more sign extensions with a WordSigned result, want 1:\n%s\nunsigned:\n%s", d, signed, unsigned)
			}
			promised := compile.Func{ABI: abi.C, ZeroExtendedNarrow: true}
			if signed, unsigned := signedListing(t, arch, tier, promised, result(abi.WordSigned)), signedListing(t, arch, tier, promised, result(abi.WordUnsigned)); signed != unsigned {
				t.Errorf("ZeroExtendedNarrow C entry: a WordSigned result changes code:\n%s\nunsigned:\n%s", signed, unsigned)
			}
			// A 32-bit WordUnsigned C result: riscv64 and loong64 extend it
			// from bit 31, unless ZeroExtendedNarrow.
			word32 := func(b *n.Builder) {
				x := b.Param()
				b.Results(abi.Word{Bits: 32})
				b.Return(b.Add(b.CastUnsigned(x, 32), b.ConstBits(32, 3)))
			}
			plain, zero := signedListing(t, arch, tier, compile.Func{ABI: abi.C}, word32), signedListing(t, arch, tier, promised, word32)
			want32 := 0
			if arch == "riscv64" || arch == "loong64" {
				want32 = 1
			}
			if d := count(plain) - count(zero); d != want32 || want32 == 0 && plain != zero {
				t.Errorf("C entry: %d more sign extensions of a 32-bit WordUnsigned result, want %d:\n%s\nZeroExtendedNarrow:\n%s", d, want32, plain, zero)
			}
			// Two returns of a call's result: both extend it.
			var counts [2]int
			for k, kind := range []abi.WordKind{abi.WordSigned, abi.WordUnsigned} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				b := builder.NewBuilder()
				buildSignedEntry(t, b, kind)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, p, external)
				if err != nil {
					t.Fatal(err)
				}
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				counts[k] = count(l)
			}
			if d := counts[0] - counts[1]; d != arguments[arch]+2 {
				t.Errorf("two returns: %d more sign extensions with WordSigned words, want %d", d, arguments[arch]+2)
			}
			goEntry := compile.Func{ABI: abi.Go}
			if signed, unsigned := signedListing(t, arch, tier, goEntry, result(abi.WordSigned)), signedListing(t, arch, tier, goEntry, result(abi.WordUnsigned)); signed != unsigned {
				t.Errorf("Go entry: a WordSigned result changes code:\n%s\nunsigned:\n%s", signed, unsigned)
			}
		}
		t.Run(arch, func(t *testing.T) {
			t.Run("baseline", func(t *testing.T) { run(t, compile.TierBaseline) })
			t.Run("optimized", func(t *testing.T) { run(t, compile.TierOptimized) })
			t.Run("ssa", func(t *testing.T) {
				compile.WithSSAPipeline(t)
				run(t, compile.TierOptimized)
			})
		})
	}
}

// buildSignedEntry builds f(x) that calls a C function with x's low 8, 32
// and 16 bits as words of kind and returns its 16-bit result, plus 1 when
// it is odd, as a word of kind, over two blocks.
func buildSignedEntry(t *testing.T, b *builder.Builder, kind abi.WordKind) {
	t.Helper()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	word := func(w uint8) abi.Word { return abi.Word{Kind: kind, Bits: w} }
	x := must(b.Param())
	if err := b.Results(word(16)); err != nil {
		t.Fatal(err)
	}
	sig := abi.Signature{Params: []abi.Word{word(8), word(32), word(16)}, Results: []abi.Word{word(16)}}
	r, err := b.Call(abi.C, must(b.ConstNative(0x1000)), sig, must(b.CastUnsigned(x, 8)), must(b.CastUnsigned(x, 32)), must(b.CastUnsigned(x, 16)))
	if err != nil {
		t.Fatal(err)
	}
	odd := b.NewLabel()
	predicate, err := b.Compare(must(b.And(r[0], must(b.ConstBits(16, 1)))), ir.BranchNotEqual, must(b.ConstBits(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Branch(predicate, odd); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(r[0]); err != nil {
		t.Fatal(err)
	}
	if err := b.Bind(odd); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(must(b.Add(r[0], must(b.ConstBits(16, 1))))); err != nil {
		t.Fatal(err)
	}
}

// TestStreamSignedWords streams an entry with WordSigned call arguments and
// a WordSigned result at both tiers: the code equals Lower's, which extends
// them (it differs from the WordUnsigned entry's).
func TestStreamSignedWords(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, check := range []bool{false, true} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}, CheckSegments: check}
				var listings [2]string
				for k, kind := range []abi.WordKind{abi.WordSigned, abi.WordUnsigned} {
					whole := builder.NewBuilder()
					buildSignedEntry(t, whole, kind)
					program, err := whole.Finish()
					if err != nil {
						t.Fatal(err)
					}
					lowered, err := compile.Lower(target, program, f)
					if err != nil {
						t.Fatalf("%s/%d: Lower: %v", arch, tier, err)
					}
					stream, err := compile.NewStream(target, f)
					if err != nil {
						t.Fatal(err)
					}
					segments := builder.NewSegmentBuilder(stream.Segment)
					buildSignedEntry(t, segments, kind)
					if err := segments.End(); err != nil {
						t.Fatalf("%s/%d: End: %v", arch, tier, err)
					}
					streamed, err := stream.Unit()
					if err != nil {
						t.Fatalf("%s/%d: Unit: %v", arch, tier, err)
					}
					want, err := lowered.Listing()
					if err != nil {
						t.Fatal(err)
					}
					got, err := streamed.Listing()
					if err != nil {
						t.Fatal(err)
					}
					if got != want {
						t.Errorf("%s/%d check=%v kind %d: streamed code differs from Lower's:\n%s\nwant:\n%s", arch, tier, check, kind, got, want)
					}
					listings[k] = got
				}
				if listings[0] == listings[1] {
					t.Errorf("%s/%d: WordSigned words change no code:\n%s", arch, tier, listings[0])
				}
			}
		}
	}
}
