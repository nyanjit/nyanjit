package builder

import (
	"math"
	"math/big"
	"math/rand/v2"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// softfloatRecipe builds f's recipe as a function of 64-bit words.
func softfloatRecipe(t *testing.T, f softFunc) *Builder {
	t.Helper()
	b := NewBuilder()
	args := make([]Value, f.params())
	for i := range args {
		var err error
		if args[i], err = b.ParamBits(64); err != nil {
			t.Fatal(err)
		}
	}
	r, err := b.expandSoftfloat(f, args)
	if err != nil {
		t.Fatalf("%v: %v", f, err)
	}
	if err = b.Return(r); err != nil {
		t.Fatal(err)
	}
	return b
}

// softSpecials are the operands every test of a format includes.
func softSpecials(bitsOf uint8) []uint64 {
	if bitsOf == 32 {
		return []uint64{
			0, 0x80000000, 1, 0x80000001, 0x007fffff, 0x00800000, 0x00800001,
			0x3f800000, 0xbf800000, 0x3f800001, 0x3fffffff, 0x40000000, 0x3f7fffff,
			0x7f7fffff, 0xff7fffff, 0x7f800000, 0xff800000,
			0x7fc00000, 0xffc00000, 0x7f800001, 0x7fa00005, 0xffc12345,
			0x4b800000, 0x4f000000, 0xcf000000, 0x5f000000, 0x5f800000, 0xdf000000,
			0x33800000, 0x34000000, 0x3effffff, 0x3f000000, 0x3fc00000,
		}
	}
	return []uint64{
		0, 1 << 63, 1, 1<<63 | 1, 0x000fffffffffffff, 0x0010000000000000, 0x0010000000000001,
		0x3ff0000000000000, 0xbff0000000000000, 0x3ff0000000000001, 0x3fffffffffffffff,
		0x4000000000000000, 0x3fefffffffffffff, 0x7fefffffffffffff, 0xffefffffffffffff,
		0x7ff0000000000000, 0xfff0000000000000, 0x7ff8000000000000, 0xfff8000000000000,
		0x7ff0000000000001, 0x7ff4000000000005, 0xfff8000012345678,
		0x4330000000000000, 0x43e0000000000000, 0xc3e0000000000000, 0x41e0000000000000,
		0xc1e0000000000000, 0x43f0000000000000, 0x3ca0000000000000, 0x3cb0000000000000,
		0x3fdfffffffffffff, 0x3fe0000000000000, 0x3ff8000000000000,
	}
}

// softOperand draws an operand: random bits, a special, or a value near
// another operand, so that cancellations and close exponents come up.
func softOperand(r *rand.Rand, bitsOf uint8, near uint64) uint64 {
	specials := softSpecials(bitsOf)
	mask := ^uint64(0) >> (64 - bitsOf)
	switch r.IntN(8) {
	case 0:
		return specials[r.IntN(len(specials))]
	case 1, 2:
		// Close to near: the same exponent or nearly, any sign.
		v := near + uint64(r.IntN(1<<20)) - 1<<19
		if r.IntN(2) == 0 {
			v ^= 1 << (bitsOf - 1)
		}
		return v & mask
	case 3:
		// A small exponent, for subnormal results.
		frac := uint64(23)
		if bitsOf == 64 {
			frac = 52
		}
		return (r.Uint64() & (1<<frac - 1)) | uint64(r.IntN(40))<<frac | uint64(r.IntN(2))<<(bitsOf-1)
	}
	return r.Uint64() & mask
}

type softFormatRef struct {
	bits     uint8
	frac     uint8
	quietBit uint64
	defNaN   uint64
}

func softRef(bitsOf uint8) softFormatRef {
	if bitsOf == 32 {
		return softFormatRef{32, 23, 1 << 22, 0x7fc00000}
	}
	return softFormatRef{64, 52, 1 << 51, 0x7ff8000000000000}
}

func (f softFormatRef) isNaN(x uint64) bool { return x&^(1<<(f.bits-1)) > f.inf() }

func (f softFormatRef) inf() uint64 { return (1<<(f.bits-1-f.frac) - 1) << f.frac }

// nanResult is the recipes' NaN rule: the first NaN operand quietened, or
// the default NaN when none is but the result is one.
func (f softFormatRef) nanResult(ops []uint64) (uint64, bool) {
	for _, x := range ops {
		if f.isNaN(x) {
			return x | f.quietBit, true
		}
	}
	return 0, false
}

func (f softFormatRef) float(x uint64) float64 {
	if f.bits == 32 {
		return float64(math.Float32frombits(uint32(x)))
	}
	return math.Float64frombits(x)
}

func (f softFormatRef) bitsOf(v float64) uint64 {
	if f.bits == 32 {
		return uint64(math.Float32bits(float32(v)))
	}
	return math.Float64bits(v)
}

// exactRound rounds an exact rational to the format, ties to even, with
// subnormals: an independent reference for operations whose float64 result
// would be rounded twice.
func (f softFormatRef) exactRound(r *big.Rat) uint64 {
	x := new(big.Float).SetPrec(2000).SetRat(r)
	if f.bits == 32 {
		v, _ := x.Float32()
		return uint64(math.Float32bits(v))
	}
	v, _ := x.Float64()
	return math.Float64bits(v)
}

// softWant is the result a recipe must give for ops.
func softWant(f softFunc, ops []uint64) uint64 {
	fr := softRef(f.from)
	switch f.op {
	case softConvert:
		from, to := softRef(f.from), softRef(f.to)
		x := ops[0]
		if from.isNaN(x) {
			payload := x & (1<<from.frac - 1)
			if to.frac > from.frac {
				payload <<= to.frac - from.frac
			} else {
				payload >>= from.frac - to.frac
			}
			sign := x >> (from.bits - 1) << (to.bits - 1)
			return to.defNaN | payload | sign
		}
		return to.bitsOf(from.float(x))
	case softFromSigned, softFromUnsigned:
		// Rounded exactly with math/big: before Go 1.28, float32(int64(x))
		// is not always correctly rounded on 386, arm and mips
		// (golang/go#83169; 0xbe49f8c0b59b gives 0x573e49f8, where the
		// nearest binary32 is 0x573e49f9).
		to := softRef(f.to)
		x := ops[0]
		v := new(big.Int)
		switch {
		case f.op == softFromSigned && f.from == 32:
			v.SetInt64(int64(int32(x)))
		case f.op == softFromSigned:
			v.SetInt64(int64(x))
		case f.from == 32:
			v.SetUint64(x & 0xffffffff)
		default:
			v.SetUint64(x)
		}
		if v.Sign() == 0 {
			return 0
		}
		return to.exactRound(new(big.Rat).SetInt(v))
	case softToSigned, softToUnsigned:
		x := ops[0]
		if fr.isNaN(x) {
			return 0
		}
		v := math.Trunc(fr.float(x))
		w := f.to
		mask := ^uint64(0) >> (64 - w)
		if f.op == softToSigned {
			lo, hi := -math.Ldexp(1, int(w-1)), math.Ldexp(1, int(w-1))
			switch {
			case v < lo:
				return uint64(1) << (w - 1)
			case v >= hi:
				return (uint64(1) << (w - 1)) - 1
			}
			return uint64(int64(v)) & mask
		}
		switch {
		case v <= 0:
			return 0
		case v >= math.Ldexp(1, int(w)):
			return mask
		}
		return uint64(v) & mask
	case softCompare:
		x, y := fr.float(ops[0]), fr.float(ops[1])
		un := math.IsNaN(x) || math.IsNaN(y)
		var r bool
		switch f.cond &^ 1 {
		case ir.FloatEqual:
			r = x == y
		case ir.FloatLess:
			r = x < y
		case ir.FloatLessEqual:
			r = x <= y
		case ir.FloatGreater:
			r = x > y
		case ir.FloatGreaterEqual:
			r = x >= y
		case ir.FloatOrdered:
			r = !un
		default:
			r = !un && x != y
		}
		if f.cond&1 != 0 {
			r = !r
		}
		if r {
			return 1
		}
		return 0
	}
	if n, ok := fr.nanResult(ops); ok {
		return n
	}
	x := fr.float(ops[0])
	var v float64
	switch f.op {
	case softAdd:
		v = x + fr.float(ops[1])
	case softSub:
		v = x - fr.float(ops[1])
	case softMul:
		v = x * fr.float(ops[1])
	case softDiv:
		v = x / fr.float(ops[1])
	case softSqrt:
		v = math.Sqrt(x)
	case softMin, softMax:
		y := fr.float(ops[1])
		// Equal operands have equal bits except for the two zeroes, where
		// the minimum is -0 and the maximum +0.
		pickX := x < y || x == y && (math.Signbit(x) || !math.Signbit(y))
		if f.op == softMax {
			pickX = y < x || x == y && (!math.Signbit(x) || math.Signbit(y))
		}
		if pickX {
			return ops[0]
		}
		return ops[1]
	case softFMA:
		y, z := fr.float(ops[1]), fr.float(ops[2])
		if fr.bits == 64 {
			v = math.FMA(x, y, z)
			break
		}
		if math.IsInf(x, 0) || math.IsInf(y, 0) || math.IsInf(z, 0) {
			v = x*y + z
			break
		}
		exact := new(big.Rat).Mul(new(big.Rat).SetFloat64(x), new(big.Rat).SetFloat64(y))
		exact.Add(exact, new(big.Rat).SetFloat64(z))
		if exact.Sign() == 0 {
			// The sign of an exact zero sum follows IEEE 754: negative only
			// when both terms are negative zeros or negative.
			v = x*y + z
			break
		}
		return fr.exactRound(exact)
	}
	// A binary32 sum, product, quotient or root computed in float64 and
	// rounded again is still correctly rounded: double rounding is harmless
	// when the wider format has at least 2p+2 bits (53 >= 2*24+2).
	if math.IsNaN(v) {
		return fr.defNaN
	}
	return fr.bitsOf(v)
}

func softFuncs() []softFunc {
	var fs []softFunc
	for _, w := range []uint8{32, 64} {
		for _, op := range []softOp{softAdd, softSub, softMul, softDiv, softSqrt, softFMA, softMin, softMax} {
			fs = append(fs, softFunc{op: op, from: w})
		}
		for c := ir.FloatEqual; c <= ir.FloatUnorderedEqual; c++ {
			fs = append(fs, softFunc{op: softCompare, from: w, cond: c})
		}
		fs = append(fs, softFunc{op: softConvert, from: w, to: 96 - w})
		for _, iw := range []uint8{32, 64} {
			fs = append(fs,
				softFunc{op: softFromSigned, from: iw, to: w}, softFunc{op: softFromUnsigned, from: iw, to: w},
				softFunc{op: softToSigned, from: w, to: iw}, softFunc{op: softToUnsigned, from: w, to: iw})
		}
	}
	return fs
}

// TestSoftfloatRecipes runs every recipe natively on special and random
// operands against the host's IEEE arithmetic (exact rationals where float64
// would round twice), and a sample through irinterp.
func TestSoftfloatRecipes(t *testing.T) {
	// The mutations recorded in the journal were all caught at 20,000;
	// emulated 386 runs 200,000 a recipe in about five minutes.
	cases := 50000
	if testing.Short() {
		cases = 10000
	}
	for _, f := range softFuncs() {
		t.Run(f.String(), func(t *testing.T) {
			b := softfloatRecipe(t, f)
			program, err := testProgram(b)
			if err != nil {
				t.Fatal(err)
			}
			code, err := testCompile(b)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			operandBits := f.from
			if f.op == softFromSigned || f.op == softFromUnsigned {
				operandBits = 64
			}
			r := rand.New(rand.NewPCG(uint64(f.op), uint64(f.from)<<8|uint64(f.to)<<16|uint64(f.cond)))
			specials := softSpecials(operandBits)
			if operandBits != f.from {
				specials = append(specials, softSpecials(32)...)
			}
			var inputs [][]uint64
			n := f.params()
			switch n {
			case 1:
				for _, x := range specials {
					inputs = append(inputs, []uint64{x})
				}
			case 2:
				for _, x := range specials {
					for _, y := range specials {
						inputs = append(inputs, []uint64{x, y})
					}
				}
			case 3:
				for _, x := range specials {
					for _, y := range specials {
						inputs = append(inputs, []uint64{x, y, specials[r.IntN(len(specials))]})
					}
				}
			}
			for range cases {
				ops := make([]uint64, n)
				ops[0] = softOperand(r, operandBits, r.Uint64())
				for i := 1; i < n; i++ {
					ops[i] = softOperand(r, operandBits, ops[i-1])
				}
				if f.op == softFMA && r.IntN(3) == 0 {
					// An addend near the product, for cancellation.
					fr := softRef(f.from)
					ops[2] = fr.bitsOf(-fr.float(ops[0])*fr.float(ops[1])) + uint64(r.IntN(5)) - 2
					ops[2] &= ^uint64(0) >> (64 - f.from)
				}
				inputs = append(inputs, ops)
			}
			failures := 0
			for i, ops := range inputs {
				// 64-bit words take two native words on 386, and the result
				// comes back as a pair.
				values := make([]any, n)
				for j, x := range ops {
					values[j] = x
				}
				lo, hi, err := code.CallPair(execution.Words(values...)...)
				if err != nil {
					t.Fatal(err)
				}
				got := execution.Wide(lo, hi)
				want := softWant(f, ops)
				if uint64(got) != want {
					failures++
					if failures <= 8 {
						t.Errorf("%v(%#x) = %#x, want %#x", f, ops, uint64(got), want)
					}
				}
				if i%97 == 0 {
					res, err := irinterp.Run(program, ops, nil)
					if err != nil {
						t.Fatal(err)
					}
					if res.Lo != uint64(got) {
						t.Errorf("irinterp %v(%#x) = %#x, native %#x", f, ops, res.Lo, uint64(got))
					}
				}
			}
			if failures > 0 {
				t.Errorf("%d of %d failed", failures, len(inputs))
			}
		})
	}
}

// TestSoftfloatRecipeSizes reports each recipe's rows and keeps them within
// the 512-row budget inline recipes have (compile's maxMathRows), which the
// softfloat design assumes.
func TestSoftfloatRecipeSizes(t *testing.T) {
	for _, f := range softFuncs() {
		if f.op == softCompare && f.cond != ir.FloatLess {
			continue
		}
		program, err := testProgram(softfloatRecipe(t, f))
		if err != nil {
			t.Fatal(err)
		}
		rows := len(program.Instructions)
		t.Logf("%-24v %4d rows", f, rows)
		if rows > 512 {
			t.Errorf("%v: %d rows, over the 512-row budget", f, rows)
		}
	}
}
