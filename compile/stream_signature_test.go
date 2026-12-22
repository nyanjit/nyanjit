package compile_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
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
	t.Run("word comparison", checkWordCompareSignature)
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

// TestStreamRejectsLateSignature checks that entry metadata is confined to
// the first segment and describes the entry.
func TestStreamRejectsLateSignature(t *testing.T) {
	testStreamEntryMetadata(t)
	t.Run("recording", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		testStreamEntryMetadata(t)
	})
}

func testStreamEntryMetadata(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, check := range []bool{false, true} {
			for _, tc := range []struct {
				name, rule                string
				types, signature, noLabel bool
			}{
				{name: "late types", types: true, rule: "ParameterTypes on segment 1"},
				{name: "late signature", signature: true, rule: "Signature on segment 1"},
				{name: "types before signature", types: true, signature: true, rule: "ParameterTypes on segment 1"},
				{name: "label before metadata", noLabel: true, types: true, signature: true, rule: "segment 1 binds no label"},
				{name: "parameter width"},
			} {
				if tc.rule == "" && tier == compile.TierBaseline && !check {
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
					index++
					if index == 1 && tc.rule == "" {
						seg.Signature.Params = []abi.Word{{Kind: abi.WordFloat, Bits: 32}, {Bits: 64}, {Kind: abi.WordFloat, Bits: 32}}
					}
					if index != 2 || tc.rule == "" {
						return stream.Segment(seg)
					}
					wantIndex := -1
					if tc.noLabel {
						seg.Labels = nil
						wantIndex = seg.Base
					}
					if tc.types {
						seg.ParameterTypes = []reflect.Type{reflect.TypeOf((*int)(nil))}
					}
					if tc.signature {
						seg.Signature = abi.Signature{Results: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}}
					}
					err := stream.Segment(seg)
					var detail *ir.ValidationError
					if !errors.Is(err, compile.ErrInvalidFunction) || !errors.As(err, &detail) || detail.Index != wantIndex || detail.Rule != tc.rule {
						t.Errorf("tier %d check=%v %s: got %v, want index %d rule %q", tier, check, tc.name, err, wantIndex, tc.rule)
					}
					return err
				})
				buildFloatEntryLenient(segments)
				err = segments.End()
				if tc.rule != "" && index < 2 {
					t.Errorf("tier %d check=%v %s: second segment never reached: %v", tier, check, tc.name, err)
				}
				if err == nil {
					_, err = stream.Unit()
				}
				if !errors.Is(err, compile.ErrInvalidFunction) && !errors.Is(err, ir.ErrInvalidProgram) {
					t.Errorf("%d check=%v %s: %v, want an invalid function", tier, check, tc.name, err)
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

// Comparing a sign extension with zero can use a word compare. Its result
// still has the width specified by the source, including at the ABI boundary.
func checkWordCompareSignature(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "loong64", "ppc64le", "riscv64"} {
		t.Run(arch, func(t *testing.T) { checkWordCompareTarget(t, arch) })
	}
}

func checkWordCompareTarget(t *testing.T, arch string) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, CheckSegments: true}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, labels := range [][]ir.Label{nil, {0}} {
			for _, tc := range []struct {
				name   string
				bits   uint8
				words  []abi.Word
				parts  []int
				reject bool
			}{
				{"inferred", 64, nil, nil, false},
				{"explicit", 64, []abi.Word{{Bits: 64}}, nil, false},
				{"word", 32, []abi.Word{{Bits: 32}}, nil, false},
				{"wrong", 64, []abi.Word{{Bits: 32}}, nil, true},
				{"pair inferred", 64, nil, []int{3, 2}, false},
				{"pair explicit", 64, []abi.Word{{Bits: 64}, {Bits: 64}}, []int{3, 2}, false},
			} {
				if len(tc.parts) != 0 && arch != "arm64" {
					continue
				}
				seg := ir.Segment{Labels: labels, Signature: abi.Signature{Results: tc.words}, Code: []ir.Instruction{
					{Op: ir.OpParam, Bits: 32},
					{Op: ir.OpSignExtend, A: 0, Imm: 32, Bits: 64},
					{Op: ir.OpConst, Bits: 64},
					{Op: ir.OpCompare, A: 1, B: 2, Bits: 64, Imm: uint64(ir.BranchEqual)},
				}, Step: ir.ControlStep{Arity: 1, End: 4, Term: ir.TermReturn, Result: 3, ResultParts: tc.parts}}
				if tc.bits == 32 {
					seg.Code[2].Bits = 32
					seg.Code[3].A, seg.Code[3].Bits = 0, 32
				}
				sealed := compile.SealSegmentsAt([]ir.Segment{copySegment(&seg)}, 64)
				s, err := compile.NewStream(target, f)
				if err != nil {
					t.Fatal(err)
				}
				var u *compile.Unit
				if err = s.Segment(&seg); err == nil {
					u, err = s.Unit()
				}
				if tc.reject {
					if !errors.Is(sealed, compile.ErrInvalidFunction) || !errors.Is(err, compile.ErrInvalidFunction) {
						t.Errorf("tier %v labels %v %s: Seal %v, Stream %v", tier, labels, tc.name, sealed, err)
					}
					continue
				}
				if sealed != nil || err != nil {
					t.Errorf("tier %v labels %v %s: Seal %v, Stream %v", tier, labels, tc.name, sealed, err)
					continue
				}
				words := u.Report().Signature().Results
				if len(words) != max(1, len(tc.parts)) || words[0].Bits != tc.bits {
					t.Errorf("tier %v labels %v %s: results %v", tier, labels, tc.name, words)
				}
				if arch == "arm64" && tier == compile.TierBaseline && tc.name == "inferred" {
					listing, err := u.Listing()
					if err != nil || !strings.Contains(listing, "cmp W") {
						t.Errorf("lost word comparison: %v\n%s", err, listing)
					}
				}
			}
		}
	}
}
