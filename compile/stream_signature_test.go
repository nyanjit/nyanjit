package compile_test

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// buildFloatEntry builds f(x float64, n uint64, y float32) float64, which
// returns x - n when x < y as binary64 and x + n otherwise, over two blocks.
func buildFloatEntry(t *testing.T, b *builder.Builder) {
	t.Helper()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}
	x := must(b.ParamWord(f64))
	n := must(b.Param())
	y := must(b.ParamWord(abi.Word{Kind: abi.WordFloat, Bits: 32}))
	if err := b.Results(f64); err != nil {
		t.Fatal(err)
	}
	wide := must(b.FConvert(y, 64))
	m := must(b.FFromUnsigned(n, 64))
	less := b.NewLabel()
	predicate, err := b.FComparePredicate(x, ir.FloatLess, wide)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Branch(predicate, less); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(must(b.FAdd(x, m))); err != nil {
		t.Fatal(err)
	}
	if err := b.Bind(less); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(must(b.FSub(x, m))); err != nil {
		t.Fatal(err)
	}
}

// TestStreamCarriesEntrySignature streams a float entry at both tiers and
// checks the code and report equal Lower's of the finished program.
func TestStreamCarriesEntrySignature(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, check := range []bool{false, true} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}, CheckSegments: check}
				whole := builder.NewBuilder()
				buildFloatEntry(t, whole)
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
				buildFloatEntry(t, segments)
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
					t.Errorf("%s/%d check=%v: streamed code differs from Lower's:\n%s\nwant:\n%s", arch, tier, check, got, want)
				}
				sig := abi.Signature{
					Params:  []abi.Word{{Kind: abi.WordFloat, Bits: 64}, {Bits: 64}, {Kind: abi.WordFloat, Bits: 32}},
					Results: []abi.Word{{Kind: abi.WordFloat, Bits: 64}},
				}
				if !streamed.Report().Signature().Equal(sig) || !lowered.Report().Signature().Equal(sig) {
					t.Errorf("%s/%d: report signatures %+v and %+v, want %+v", arch, tier, streamed.Report().Signature(), lowered.Report().Signature(), sig)
				}
			}
		}
	}
}

// TestStreamRejectsLateSignature rejects a Signature on a segment other than
// the first, and a first-segment Signature that does not describe the entry.
func TestStreamRejectsLateSignature(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, check := range []bool{false, true} {
			for name, edit := range map[string]func(index int, seg *ir.Segment){
				"later segment": func(index int, seg *ir.Segment) {
					if index == 1 {
						seg.Signature = abi.Signature{Results: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}}
					}
				},
				"parameter width": func(index int, seg *ir.Segment) {
					if index == 0 {
						seg.Signature.Params = []abi.Word{{Kind: abi.WordFloat, Bits: 32}, {Bits: 64}, {Kind: abi.WordFloat, Bits: 32}}
					}
				},
			} {
				if name == "parameter width" && tier == compile.TierBaseline && !check {
					continue // the engine checks only what it relies on
				}
				target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				stream, err := compile.NewStream(target, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}, CheckSegments: check})
				if err != nil {
					t.Fatal(err)
				}
				index := 0
				segments := builder.NewSegmentBuilder(func(seg *ir.Segment) error {
					edit(index, seg)
					index++
					return stream.Segment(seg)
				})
				buildFloatEntryLenient(segments)
				err = segments.End()
				if err == nil {
					_, err = stream.Unit()
				}
				if !errors.Is(err, compile.ErrInvalidFunction) && !errors.Is(err, ir.ErrInvalidProgram) {
					t.Errorf("%d check=%v %s: %v, want an invalid function", tier, check, name, err)
				}
			}
		}
	}
}

// buildFloatEntryLenient is buildFloatEntry without failing on the errors
// the stream reports.
func buildFloatEntryLenient(b *builder.Builder) {
	f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}
	x, _ := b.ParamWord(f64)
	n, _ := b.Param()
	y, _ := b.ParamWord(abi.Word{Kind: abi.WordFloat, Bits: 32})
	_ = b.Results(f64)
	wide, _ := b.FConvert(y, 64)
	m, _ := b.FFromUnsigned(n, 64)
	less := b.NewLabel()
	predicate, _ := b.FComparePredicate(x, ir.FloatLess, wide)
	_ = b.Branch(predicate, less)
	sum, _ := b.FAdd(x, m)
	_ = b.Return(sum)
	_ = b.Bind(less)
	difference, _ := b.FSub(x, m)
	_ = b.Return(difference)
}
