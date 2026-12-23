//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"errors"
	"math/rand"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// mathNaNIDs are the portable math functions, unary first.
var mathNaNIDs = []intrinsic.ID{
	intrinsic.FSin, intrinsic.FCos, intrinsic.FTan, intrinsic.FAsin, intrinsic.FAcos, intrinsic.FAtan,
	intrinsic.FSinh, intrinsic.FCosh, intrinsic.FTanh, intrinsic.FAsinh, intrinsic.FAcosh, intrinsic.FAtanh,
	intrinsic.FExp, intrinsic.FExp2, intrinsic.FExpm1, intrinsic.FLog, intrinsic.FLog2, intrinsic.FLog10, intrinsic.FLog1p,
	intrinsic.FCbrt, intrinsic.FFloor, intrinsic.FCeil, intrinsic.FTrunc, intrinsic.FRound, intrinsic.FRoundToEven,
	intrinsic.FPow, intrinsic.FAtan2, intrinsic.FHypot,
}

func mathNaNArity(id intrinsic.ID) int {
	if id == intrinsic.FPow || id == intrinsic.FAtan2 || id == intrinsic.FHypot {
		return 2
	}
	return 1
}

// mathNaNPaths name the ways mathNaNCode compiles: Lower, a Stream, and
// Lower with the math table bound, which expands the source.
var mathNaNPaths = []string{"Lower", "Stream", "bound"}

// mathNaNCode compiles id at width through mathNaNPaths[path].
func mathNaNCode(t *testing.T, tier compile.Tier, mode compile.MathNaN, path int, id intrinsic.ID, width uint8) *execution.Code {
	t.Helper()
	f := compile.Func{ABI: abi.C, MathNaN: mode}
	stream := path == 1
	if path == 2 {
		table, _ := compile.MathTableAddress(ir.MathPi4Symbol)
		f.Constants = map[string]uint64{ir.MathPi4Symbol: table}
	}
	build := func(b *nyanjit.Builder) {
		args := []nyanjit.Value{b.ParamBits(width)}
		if mathNaNArity(id) == 2 {
			args = append(args, b.ParamBits(width))
		}
		if path == 2 {
			b.FSin(args[0]) // uses the table, which a binding must name
		}
		b.Return(b.Intrinsic(id, args...))
	}
	var unit *compile.Unit
	if stream {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		b := nyanjit.NewBuilderFor(target, f)
		build(b)
		if unit, err = b.Lower(); err != nil {
			t.Fatal(id, err)
		}
	} else {
		b := nyanjit.NewBuilder()
		build(b)
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		if unit, err = compile.Lower(target, p, f); err != nil {
			t.Fatal(id, err)
		}
	}
	template, err := unit.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := template.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// TestMathNaNRules checks both NaN rules of the portable math functions
// (Func.MathNaN) with raw bit patterns, so the host cannot quiet an input.
// MathNaNQuiet quiets every signaling NaN, including the Pow and Hypot
// cases that ignore a quiet NaN, and otherwise matches MathNaNGo bit for
// bit: signed zeros, subnormals, infinities and the rounding functions.
func TestMathNaNRules(t *testing.T) {
	random := rand.New(rand.NewSource(7))
	for _, width := range []uint8{32, 64} {
		exponent, quiet := uint64(0x7ff0000000000000), uint64(1)<<51
		if width == 32 {
			exponent, quiet = 0x7f800000, 1<<22
		}
		sign := uint64(1) << (width - 1)
		isNaN := func(x uint64) bool { return x&exponent == exponent && x&(sign-1) != exponent }
		isQuiet := func(x uint64) bool { return isNaN(x) && x&quiet != 0 }
		signaling := []uint64{exponent | 1, sign | exponent | 1, exponent | quiet>>1 | 5}
		inputs := []uint64{0, sign, 1, sign | 1, floatWord(1, width), floatWord(-1, width), floatWord(0.5, width), floatWord(2, width),
			floatWord(-2, width), floatWord(21, width), floatWord(1e30, width), exponent, sign | exponent, exponent | quiet, sign | exponent | quiet | 3}
		for range 24 {
			inputs = append(inputs, random.Uint64()&(sign<<1-1))
		}
		for _, id := range mathNaNIDs {
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				for path := range mathNaNPaths {
					goCode := mathNaNCode(t, tier, compile.MathNaNGo, path, id, width)
					quietCode := mathNaNCode(t, tier, compile.MathNaNQuiet, path, id, width)
					call := func(code *execution.Code, args ...uint64) uint64 {
						got, err := callMathBits(code, width, args...)
						if err != nil {
							t.Fatal(err)
						}
						return got
					}
					where := func() string { return id.String() + " " + mathNaNPaths[path] }
					var pairs [][]uint64
					if mathNaNArity(id) == 1 {
						for _, x := range append(inputs, signaling...) {
							pairs = append(pairs, []uint64{x})
						}
					} else {
						for _, x := range append(inputs[:15], signaling[:2]...) {
							for _, y := range append(inputs[:15], signaling[:2]...) {
								pairs = append(pairs, []uint64{x, y})
							}
						}
					}
					for _, args := range pairs {
						g, q := call(goCode, args...), call(quietCode, args...)
						anySignaling := false
						for _, x := range args {
							anySignaling = anySignaling || isNaN(x) && !isQuiet(x)
						}
						switch {
						case anySignaling && !isQuiet(q):
							t.Errorf("width %d tier %v %s%x: MathNaNQuiet gives %#x, want a quiet NaN", width, tier, where(), args, q)
						case !anySignaling && g != q && !(isNaN(g) && isQuiet(q)):
							t.Errorf("width %d tier %v %s%x: MathNaNQuiet gives %#x, MathNaNGo %#x", width, tier, where(), args, q, g)
						case isNaN(g) && !isNaN(q) || !isNaN(g) && isNaN(q) && !anySignaling:
							t.Errorf("width %d tier %v %s%x: NaN-ness differs: %#x and %#x", width, tier, where(), args, q, g)
						}
					}
					// The cases a quiet NaN does not decide keep Go's results
					// for a signaling NaN only under MathNaNGo.
					one, inf := floatWord(1, width), exponent
					for _, c := range []struct {
						id   intrinsic.ID
						x, y uint64
						want uint64
					}{
						{intrinsic.FPow, exponent | quiet, 0, one}, {intrinsic.FPow, one, exponent | quiet, one},
						{intrinsic.FHypot, sign | inf, exponent | quiet, inf}, {intrinsic.FHypot, exponent | quiet, inf, inf},
						{intrinsic.FPow, exponent | 1, 0, one}, {intrinsic.FPow, one, sign | exponent | 1, one},
						{intrinsic.FHypot, inf, exponent | 1, inf}, {intrinsic.FHypot, exponent | 1, sign | inf, inf},
					} {
						if c.id != id {
							continue
						}
						if got := call(goCode, c.x, c.y); got != c.want {
							t.Errorf("width %d tier %v %s(%#x, %#x) = %#x under MathNaNGo, want %#x", width, tier, where(), c.x, c.y, got, c.want)
						}
						if got := call(quietCode, c.x, c.y); isQuiet(c.x) || isQuiet(c.y) {
							if got != c.want {
								t.Errorf("width %d tier %v %s(%#x, %#x) = %#x under MathNaNQuiet, want %#x", width, tier, where(), c.x, c.y, got, c.want)
							}
						} else if !isQuiet(got) {
							t.Errorf("width %d tier %v %s(%#x, %#x) = %#x under MathNaNQuiet, want a quiet NaN", width, tier, where(), c.x, c.y, got)
						}
					}
					goCode.Close()
					quietCode.Close()
				}
			}
		}
	}
}

// TestMathNaNUnknown checks that every entry rejects an unknown rule.
func TestMathNaNUnknown(t *testing.T) {
	f := compile.Func{ABI: abi.C, MathNaN: compile.MathNaNQuiet + 1}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		b := nyanjit.NewBuilder()
		b.Return(b.FSin(b.ParamBits(64)))
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(target, p, f); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("tier %v Lower: %v", tier, err)
		}
		s := nyanjit.NewBuilderFor(target, f)
		s.Return(s.FSin(s.ParamBits(64)))
		if _, err := s.Lower(); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("tier %v Stream: %v", tier, err)
		}
	}
}
