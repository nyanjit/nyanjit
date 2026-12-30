package compile_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// wasmRoundingSpecials are the operands of TestWasmRounding at width w:
// signed zeros, infinities, quiet and signaling NaNs of both signs, the
// halfway cases, the values just below and above them, the last
// fractional values and the integers beyond them, and subnormals.
func wasmRoundingSpecials(w uint8) []uint64 {
	values := []float64{0, math.Copysign(0, -1), math.Inf(1), math.Inf(-1),
		0.5, -0.5, 1.5, -1.5, 2.5, -2.5, 3.5, -3.5, 0.25, -0.75, 1, -1, 7, -7,
		math.Nextafter(0.5, 0), math.Nextafter(0.5, 1), -math.Nextafter(0.5, 0), math.Nextafter(1.5, 2),
		1e300, -1e300, math.MaxFloat64, -math.MaxFloat64, 5e-324, -5e-324, 2.2250738585072014e-308, 123456.789, -98765.4321}
	var bits []uint64
	if w == 32 {
		for _, v := range values {
			bits = append(bits, uint64(math.Float32bits(float32(v))))
		}
		// 2^23 - 0.5, 2^23 + 1, 2^24 + 2 and their negatives, the largest
		// finite value, the smallest subnormal; then NaNs.
		for _, v := range []float32{8388607.5, -8388607.5, 8388609, -8388609, 16777218, 4194303.5, -4194304.5} {
			bits = append(bits, uint64(math.Float32bits(v)))
		}
		return append(bits, 0x7f7fffff, 0xff7fffff, 1, 0x80000001, 0x7fc00000, 0xffc00000, 0x7fa00005, 0xff800001, 0x7fffffff)
	}
	for _, v := range values {
		bits = append(bits, math.Float64bits(v))
	}
	// 2^52 - 0.5, 2^52 + 1, 2^53 + 2, 2^62 and negatives; then NaNs.
	for _, v := range []float64{4503599627370495.5, -4503599627370495.5, 4503599627370497, -4503599627370497, 9007199254740994, 2251799813685247.5, -2251799813685248.5, 1 << 62} {
		bits = append(bits, math.Float64bits(v))
	}
	return append(bits, 0x7ff8000000000000, 0xfff8000000000000, 0x7ff4000000000005, 0xfff0000000000001, 0x7fffffffffffffff, 0x7ff8dead0000beef)
}

// wasmRoundingOperations are the rounding functions and FCopySign, and the
// Wasm instruction each must be (empty for FRound, which keeps its
// recipe).
var wasmRoundingOperations = []struct {
	name, want string
	f          func(b *n.Builder, x, y n.Value) n.Value
}{
	{"floor", "floor", func(b *n.Builder, x, _ n.Value) n.Value { return b.FFloor(x) }},
	{"ceil", "ceil", func(b *n.Builder, x, _ n.Value) n.Value { return b.FCeil(x) }},
	{"trunc", "trunc", func(b *n.Builder, x, _ n.Value) n.Value { return b.FTrunc(x) }},
	{"roundeven", "nearest", func(b *n.Builder, x, _ n.Value) n.Value { return b.FRoundToEven(x) }},
	{"round", "", func(b *n.Builder, x, _ n.Value) n.Value { return b.FRound(x) }},
	{"copysign", "copysign", (*n.Builder).FCopySign},
}

// TestWasmRounding checks FFloor, FCeil, FTrunc and FRoundToEven, which are
// Wasm's floor, ceil, trunc and nearest, FCopySign, which is copysign, and
// FRound, which keeps its recipe, at both formats, against irinterp over
// the specials: a NaN result of a rounding function matches any NaN (the
// functions return a quiet NaN whose payload the target picks), and
// FCopySign keeps a NaN's payload exactly. Each runs with float words, the
// instruction alone, and with integer ones, which reinterpret and carry
// the signaling NaNs.
func TestWasmRounding(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		var cases []wasmCase
		for _, w := range []uint8{32, 64} {
			specials := wasmRoundingSpecials(w)
			var operands [][2]uint64
			for i, x := range specials {
				for j := 0; j < len(specials); j += 5 {
					operands = append(operands, [2]uint64{x, specials[(i+j)%len(specials)]})
				}
			}
			for _, o := range wasmRoundingOperations {
				for _, words := range []bool{true, false} {
					b := n.NewBuilder()
					var x, y n.Value
					if words {
						fw := abi.Word{Kind: abi.WordFloat, Bits: w}
						x, y = b.ParamWord(fw), b.ParamWord(fw)
						b.Results(fw)
						b.Return(o.f(b, x, y))
					} else {
						x, y = b.ParamBits(w), b.ParamBits(w)
						b.Return(b.CastUnsigned(o.f(b, x, y), 64))
					}
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					want := fmt.Sprintf("f%d.%s", w, o.want)
					floatWords := words
					c := wasmCase{name: fmt.Sprintf("%d/%d/%s/words=%v", tier, w, o.name, words), program: p, operands: operands, float: w}
					if words {
						// JavaScript, which passes float words to and
						// from Wasm here, may quiet a signaling NaN: the
						// integer words carry them.
						c.operands = nil
						for _, xy := range operands {
							if !wasmSignaling(xy[0], w) && !wasmSignaling(xy[1], w) {
								c.operands = append(c.operands, xy)
							}
						}
					}
					c.listing = func(t *testing.T, listing string) {
						switch {
						case o.want == "":
							for _, op := range []string{"floor", "ceil", "trunc ", "nearest"} {
								if strings.Contains(listing, fmt.Sprintf("f%d.%s", w, op)) {
									t.Errorf("FRound is no %s:\n%s", op, listing)
								}
							}
						case !strings.Contains(listing, want):
							t.Errorf("want %s:\n%s", want, listing)
						case floatWords && strings.Contains(listing, "reinterpret"):
							t.Errorf("float words reinterpreted:\n%s", listing)
						case floatWords && strings.Count(listing, "\n") > 6:
							t.Errorf("more than the instruction:\n%s", listing)
						}
					}
					cases = append(cases, c)
				}
			}
		}
		wasmCheck(t, tier, cases)
	}
}

// wasmSignaling reports whether bits is a signaling NaN of width w.
func wasmSignaling(bits uint64, w uint8) bool {
	quiet := uint64(1) << 51
	if w == 32 {
		quiet = 1 << 22
	}
	return floatNaN(bits, w) && bits&quiet == 0
}
