package compile_test

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmOperation builds one operation of two operands.
type wasmOperation struct {
	name  string
	build func(b *n.Builder, x, y n.Value) n.Value
}

// wasmIntegerOperations are TestEBPFOperations' operations, and the
// shifts by narrow counts.
func wasmIntegerOperations() []wasmOperation {
	binary := func(name string, f func(b *n.Builder, x, y n.Value) n.Value) wasmOperation {
		return wasmOperation{name, f}
	}
	operations := []wasmOperation{
		binary("add", (*n.Builder).Add), binary("sub", (*n.Builder).Sub), binary("mul", (*n.Builder).Mul),
		binary("and", (*n.Builder).And), binary("or", (*n.Builder).Or), binary("xor", (*n.Builder).Xor),
		binary("div", (*n.Builder).Div), binary("divs", (*n.Builder).DivSigned),
		binary("rem", (*n.Builder).Rem), binary("rems", (*n.Builder).RemSigned),
		{"div0", func(b *n.Builder, x, y n.Value) n.Value { return b.DivWith(ir.DivisionZero, x, y) }},
		{"divs0", func(b *n.Builder, x, y n.Value) n.Value { return b.DivSignedWith(ir.DivisionZero, x, y) }},
		{"rem0", func(b *n.Builder, x, y n.Value) n.Value { return b.RemWith(ir.DivisionZero, x, y) }},
		{"rems0", func(b *n.Builder, x, y n.Value) n.Value { return b.RemSignedWith(ir.DivisionZero, x, y) }},
		{"div1", func(b *n.Builder, x, y n.Value) n.Value { return b.DivWith(ir.DivisionAllOnes, x, y) }},
		{"divs1", func(b *n.Builder, x, y n.Value) n.Value { return b.DivSignedWith(ir.DivisionAllOnes, x, y) }},
		{"rem1", func(b *n.Builder, x, y n.Value) n.Value { return b.RemWith(ir.DivisionAllOnes, x, y) }},
		{"rems1", func(b *n.Builder, x, y n.Value) n.Value { return b.RemSignedWith(ir.DivisionAllOnes, x, y) }},
		binary("shl", (*n.Builder).ShiftLeftBy), binary("shr", (*n.Builder).ShiftRightBy),
		binary("sar", (*n.Builder).ShiftRightArithmeticBy),
		binary("rotl", (*n.Builder).RotateLeftBy), binary("rotr", (*n.Builder).RotateRightBy),
		{"shl8", func(b *n.Builder, x, y n.Value) n.Value { return b.ShiftLeftBy(x, b.CastUnsigned(y, 8)) }},
		{"sar16", func(b *n.Builder, x, y n.Value) n.Value { return b.ShiftRightArithmeticBy(x, b.CastUnsigned(y, 16)) }},
		{"rotr64", func(b *n.Builder, x, y n.Value) n.Value { return b.RotateRightBy(x, b.CastUnsigned(y, 64)) }},
		{"shlc", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftLeftBy(x, b.ConstBits(uint8(x.Bits()), 3)) }},
		{"sarc", func(b *n.Builder, x, _ n.Value) n.Value {
			return b.ShiftRightArithmeticBy(x, b.ConstBits(uint8(x.Bits()), 70))
		}},
		{"shrc", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftRightBy(x, b.ConstBits(uint8(x.Bits()), 5)) }},
		{"rotlc", func(b *n.Builder, x, _ n.Value) n.Value { return b.RotateLeftBy(x, b.ConstBits(uint8(x.Bits()), 13)) }},
		{"rotrc", func(b *n.Builder, x, _ n.Value) n.Value { return b.RotateRightBy(x, b.ConstBits(uint8(x.Bits()), 3)) }},
		binary("mulh", (*n.Builder).MulHigh), binary("mulhs", (*n.Builder).MulHighSigned),
		{"shl3", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftLeft(x, 3) }},
		{"shr7", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftRight(x, 7) }},
		{"sar5", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftRightArithmetic(x, 5) }},
		{"rotl5", func(b *n.Builder, x, _ n.Value) n.Value { return b.RotateLeft(x, 5) }},
		{"rotr3", func(b *n.Builder, x, _ n.Value) n.Value { return b.RotateRight(x, 3) }},
		{"clz", func(b *n.Builder, x, _ n.Value) n.Value { return b.LeadingZeros(x) }},
		{"ctz", func(b *n.Builder, x, _ n.Value) n.Value { return b.TrailingZeros(x) }},
		{"popcnt", func(b *n.Builder, x, _ n.Value) n.Value { return b.OnesCount(x) }},
		{"bswap", func(b *n.Builder, x, _ n.Value) n.Value {
			if x.Bits() == 8 {
				return b.ReverseBytes(b.CastUnsigned(x, 16))
			}
			return b.ReverseBytes(x)
		}},
		{"addi", func(b *n.Builder, x, _ n.Value) n.Value { return b.Add(x, b.ConstBits(uint8(x.Bits()), 0x12345)) }},
		{"subi", func(b *n.Builder, x, _ n.Value) n.Value { return b.Sub(x, b.ConstBits(uint8(x.Bits()), 1)) }},
		{"muli", func(b *n.Builder, x, _ n.Value) n.Value { return b.Mul(x, b.ConstBits(uint8(x.Bits()), 0xfffffff3)) }},
		{"big", func(b *n.Builder, x, _ n.Value) n.Value {
			return b.Xor(x, b.ConstBits(uint8(x.Bits()), 0x8765432112345678))
		}},
		{"mins", func(b *n.Builder, x, y n.Value) n.Value { return b.MinSigned(x, y) }},
		{"minu", func(b *n.Builder, x, y n.Value) n.Value { return b.MinUnsigned(x, y) }},
		{"maxs", func(b *n.Builder, x, y n.Value) n.Value { return b.MaxSigned(x, y) }},
		{"maxu", func(b *n.Builder, x, y n.Value) n.Value { return b.MaxUnsigned(x, y) }},
		{"sext", func(b *n.Builder, x, _ n.Value) n.Value {
			if w := uint8(x.Bits()); w < 64 {
				return b.SignExtend(x, w)
			}
			return b.SignExtend(b.CastUnsigned(x, 32), 32)
		}},
		{"sexthalf", func(b *n.Builder, x, _ n.Value) n.Value {
			if w := uint8(x.Bits()); w > 8 {
				return b.SignExtend(b.CastUnsigned(x, w/2), w/2)
			}
			return b.SignExtend(b.CastUnsigned(x, 8), 8)
		}},
		{"sextnarrow", func(b *n.Builder, x, _ n.Value) n.Value {
			// Sign extension to a narrow result.
			return b.CastUnsigned(b.SignExtend(b.CastUnsigned(x, 8), 8), uint8(x.Bits()))
		}},
		{"carry", func(b *n.Builder, x, y n.Value) n.Value {
			return b.PredicateValue(b.Carry(b.Add(x, y)), uint8(x.Bits()))
		}},
		{"cmp-live", func(b *n.Builder, x, y n.Value) n.Value {
			// Both operands stay live after the comparison.
			c := b.CompareValue(x, ir.BranchLess, y)
			d := b.CompareValue(y, ir.BranchGreaterEqual, x)
			return b.Add(b.Add(c, b.Mul(d, b.ConstBits(uint8(x.Bits()), 2))), b.Xor(b.Mul(x, b.ConstBits(uint8(x.Bits()), 5)), y))
		}},
		{"select", func(b *n.Builder, x, y n.Value) n.Value {
			return b.Select(b.CompareValue(x, ir.BranchLess, y), x, y)
		}},
		{"select-value", func(b *n.Builder, x, y n.Value) n.Value {
			return b.Select(x, y, b.Xor(y, b.ConstBits(uint8(y.Bits()), ^uint64(0)>>(64-uint8(y.Bits())))))
		}},
	}
	for c := ir.BranchCondition(0); c < 10; c++ {
		operations = append(operations, wasmOperation{fmt.Sprintf("cmp%d", c), func(b *n.Builder, x, y n.Value) n.Value {
			return b.CompareValue(x, c, y)
		}})
		operations = append(operations, wasmOperation{fmt.Sprintf("branch%d", c), func(b *n.Builder, x, y n.Value) n.Value {
			return b.PredicateValue(b.CompareImmediate(x, c, 5), uint8(x.Bits()))
		}})
		operations = append(operations, wasmOperation{fmt.Sprintf("join%d", c), func(b *n.Builder, x, y n.Value) n.Value {
			// A branch to two blocks that join, with a Var and values
			// threaded across them.
			v := b.Var(b.Xor(x, y))
			taken, join := b.NewLabel(), b.NewLabel()
			b.Branch(b.Compare(x, c, y), taken)
			b.Set(v, b.Sub(x, y))
			b.Jump(join)
			b.Bind(taken)
			b.Set(v, b.Add(b.Get(v), x))
			b.Bind(join)
			return b.Add(b.Get(v), y)
		}})
	}
	return operations
}

// wasmPatterns are the operand values of TestWasmOperations, each truncated
// to the width under test.
var wasmPatterns = []uint64{0, 1, 2, 3, 5, 7, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff,
	1 << 63, 1<<63 - 1, ^uint64(0), ^uint64(1), 0x0123456789abcdef, 0xfedcba9876543210, 63, 64, 31, 32, 16, 15, 8}

// wasmCase is a program of TestWasmOperations and its operands.
type wasmCase struct {
	name     string
	program  *ir.SealedProgram
	operands [][2]uint64
	// float is the width of a floating-point result, whose NaNs match
	// any NaN.
	float uint8
	// f changes the Func options the case is lowered with.
	f func(*compile.Func)
	// listing, when set, checks the case's listing.
	listing func(t *testing.T, listing string)
}

// options are the Func options c is lowered with.
func (c wasmCase) options() compile.Func {
	f := wasmFuncOptions()
	if c.f != nil {
		c.f(&f)
	}
	return f
}

// wasmCheck lowers every case into one module, runs each case's operands in
// node and compares the results with irinterp's at 32-bit pointers.
func wasmCheck(t *testing.T, tier compile.Tier, cases []wasmCase) {
	t.Helper()
	target := wasmTarget(t, tier)
	var functions []wasmFunc
	var kept []wasmCase
	m := &wasm.Module{Pages: 1}
	lowered := map[string]wasmLowered{}
	for i, c := range cases {
		name := fmt.Sprintf("f%d", i)
		l, err := wasmLower(target, c.options(), wasmFunc{name, c.program})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if _, err := m.Add(l.function); err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, l.listing)
			continue
		}
		if c.listing != nil {
			t.Run(c.name, func(t *testing.T) { c.listing(t, l.listing) })
		}
		lowered[name] = l
		functions = append(functions, wasmFunc{name, c.program})
		kept = append(kept, c)
	}
	module, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	var groups []wasmGroup
	for i, c := range kept {
		sig := lowered[functions[i].name].function.Signature
		g := wasmGroup{}
		for _, xy := range c.operands {
			g.Calls = append(g.Calls, wasmCallOf(functions[i].name, sig, xy[0], xy[1]))
		}
		groups = append(groups, g)
	}
	replies := wasmRun(t, [][]byte{module}, groups)
	compared := 0
	defer func() { t.Logf("%d functions, %d calls compared with irinterp", len(kept), compared) }()
	for i, c := range kept {
		if replies[i].Error != "" {
			t.Errorf("%s: %s\n%s", c.name, replies[i].Error, lowered[functions[i].name].listing)
			continue
		}
		failures := 0
		for k, xy := range c.operands {
			want, err := irinterp.Run(c.program, []uint64{xy[0], xy[1]}, &irinterp.Options{PointerBits: 32})
			if err != nil {
				continue
			}
			compared++
			got, err := replies[i].Calls[k].value(0)
			ok := err == nil && want.Matches(got, 0)
			if !ok && failures < 4 {
				failures++
				t.Errorf("%s(%#x, %#x): got %#x (%v), want %v", c.name, xy[0], xy[1], got, err, want)
				if failures == 1 {
					t.Logf("%s", lowered[functions[i].name].listing)
				}
			}
		}
	}
}

// TestWasmOperations lowers each integer operation at each width for Wasm
// and compares node's results with irinterp's.
func TestWasmOperations(t *testing.T) {
	var cases []wasmCase
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, o := range wasmIntegerOperations() {
			b := n.NewBuilder()
			x, y := b.ParamBits(bits), b.ParamBits(bits)
			b.Return(b.CastUnsigned(o.build(b, x, y), 64))
			p, err := b.Finish()
			if err != nil {
				t.Logf("%d/%s: not built: %v", bits, o.name, err)
				continue
			}
			c := wasmCase{name: fmt.Sprintf("%d/%s", bits, o.name), program: p}
			for _, xv := range wasmPatterns {
				for _, yv := range wasmPatterns {
					c.operands = append(c.operands, [2]uint64{xv & (^uint64(0) >> (64 - bits)), yv & (^uint64(0) >> (64 - bits))})
				}
			}
			cases = append(cases, c)
		}
	}
	wasmCheck(t, compile.TierOptimized, cases)
}

// wasmFloatOperations are the floating-point operations of TestWasmFloat at
// width w, on operands of the same width; to is the result's float width,
// 0 for an integer result.
func wasmFloatOperations(w uint8) []struct {
	name string
	to   uint8
	f    func(b *n.Builder, x, y n.Value) n.Value
} {
	type operation = struct {
		name string
		to   uint8
		f    func(b *n.Builder, x, y n.Value) n.Value
	}
	other := 96 - w
	ops := []operation{
		{"add", w, (*n.Builder).FAdd}, {"sub", w, (*n.Builder).FSub}, {"mul", w, (*n.Builder).FMul}, {"div", w, (*n.Builder).FDiv},
		{"min", w, (*n.Builder).FMin}, {"max", w, (*n.Builder).FMax},
		{"sqrt", w, func(b *n.Builder, x, _ n.Value) n.Value { return b.FSqrt(x) }},
		{"neg", w, func(b *n.Builder, x, _ n.Value) n.Value { return b.FNeg(x) }},
		{"abs", w, func(b *n.Builder, x, _ n.Value) n.Value { return b.FAbs(x) }},
		{"copysign", w, (*n.Builder).FCopySign},
		{"floor", w, func(b *n.Builder, x, _ n.Value) n.Value { return b.FFloor(x) }},
		{"trunc", w, func(b *n.Builder, x, _ n.Value) n.Value { return b.FTrunc(x) }},
		{"convert", other, func(b *n.Builder, x, _ n.Value) n.Value { return b.FConvert(x, other) }},
		{"mixed", w, func(b *n.Builder, x, y n.Value) n.Value {
			// Integer arithmetic on a float's bits, and back.
			s := b.FAdd(x, y)
			return b.FMul(b.Xor(s, b.ConstBits(w, 1<<(w-1))), x)
		}},
	}
	for _, to := range []uint8{32, 64} {
		ops = append(ops,
			operation{fmt.Sprintf("tos%d", to), 0, func(b *n.Builder, x, _ n.Value) n.Value { return b.FToSigned(x, to) }},
			operation{fmt.Sprintf("tou%d", to), 0, func(b *n.Builder, x, _ n.Value) n.Value { return b.FToUnsigned(x, to) }},
			operation{fmt.Sprintf("tosn%d", to), 0, func(b *n.Builder, x, _ n.Value) n.Value {
				return b.FToSignedWith(ir.ConversionNative, x, to)
			}},
			operation{fmt.Sprintf("froms%d", to), w, func(b *n.Builder, x, _ n.Value) n.Value {
				return b.FFromSigned(b.CastUnsigned(x, to), w)
			}},
			operation{fmt.Sprintf("fromu%d", to), w, func(b *n.Builder, x, _ n.Value) n.Value {
				return b.FFromUnsigned(b.CastUnsigned(x, to), w)
			}})
	}
	for c := ir.FloatCondition(0); c <= ir.FloatUnorderedEqual; c++ {
		ops = append(ops, operation{fmt.Sprintf("cmp%d", c), 0, func(b *n.Builder, x, y n.Value) n.Value { return b.FCompare(x, c, y) }})
		ops = append(ops, operation{fmt.Sprintf("branch%d", c), 0, func(b *n.Builder, x, y n.Value) n.Value {
			return b.PredicateValue(b.FComparePredicate(x, c, y), 8)
		}})
	}
	return ops
}

// TestWasmFloat lowers the floating-point operations at both formats and
// compares node's results with irinterp's over specials and random
// operands; a NaN result matches any NaN, as the IR leaves its payload to
// the target.
func TestWasmFloat(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var cases []wasmCase
	for _, w := range []uint8{32, 64} {
		specials := floatSpecials(w)
		var operands [][2]uint64
		for _, x := range specials {
			for _, y := range specials {
				operands = append(operands, [2]uint64{x, y})
			}
		}
		for range 200 {
			operands = append(operands, [2]uint64{r.Uint64() >> (64 - w), r.Uint64() >> (64 - w)})
		}
		for _, o := range wasmFloatOperations(w) {
			b := n.NewBuilder()
			x, y := b.ParamBits(w), b.ParamBits(w)
			b.Return(b.CastUnsigned(o.f(b, x, y), 64))
			p, err := b.Finish()
			if err != nil {
				t.Errorf("%d/%s: %v", w, o.name, err)
				continue
			}
			cases = append(cases, wasmCase{name: fmt.Sprintf("%d/%s", w, o.name), program: p, operands: operands, float: o.to})
		}
	}
	wasmCheck(t, compile.TierOptimized, cases)
}

// TestWasmTiers checks that both tiers give the same code, since one
// emitter serves both.
func TestWasmTiers(t *testing.T) {
	optimized, baseline := wasmTarget(t, compile.TierOptimized), wasmTarget(t, compile.TierBaseline)
	for _, o := range wasmIntegerOperations()[:20] {
		b := n.NewBuilder()
		x, y := b.ParamBits(32), b.ParamBits(32)
		b.Return(o.build(b, x, y))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		a, err := wasmLower(optimized, wasmFuncOptions(), wasmFunc{"f", p})
		if err != nil {
			t.Fatal(err)
		}
		c, err := wasmLower(baseline, wasmFuncOptions(), wasmFunc{"f", p})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a.function.Code, c.function.Code) {
			t.Errorf("%s: the tiers differ:\n%s\n%s", o.name, a.listing, c.listing)
		}
	}
}
