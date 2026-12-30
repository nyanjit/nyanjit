package compile

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmRandomProgram builds a random function of three 64-bit parameters
// with the builder package (which compile's own tests may import): integer
// and float arithmetic, shifts, compares and selects, narrow casts, a
// counted loop over a Var and a branch that joins. RegStackify's size test
// lowers these.
func wasmRandomProgram(t testing.TB, r *rand.Rand) *ir.SealedProgram {
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	var values []builder.Value
	for range 3 {
		values = append(values, must(b.ParamBits(64)))
	}
	pick := func() builder.Value { return values[r.IntN(len(values))] }
	// Vars are declared in the entry sequence.
	acc, err := b.Var(pick())
	check(err)
	i, err := b.Var(must(b.ConstBits(64, 0)))
	check(err)
	v, err := b.Var(pick())
	check(err)
	step := func() {
		x, y := pick(), pick()
		var v builder.Value
		switch r.IntN(12) {
		case 0:
			v = must(b.Add(x, y))
		case 1:
			v = must(b.Sub(x, must(b.ConstBits(64, r.Uint64()>>r.IntN(64)))))
		case 2:
			v = must(b.Mul(x, y))
		case 3:
			v = must(b.Xor(x, must(b.And(y, must(b.ConstBits(64, 0xff00ff))))))
		case 4:
			v = must(b.Or(must(b.ShiftLeft(x, uint8(r.IntN(63)+1))), y))
		case 5:
			v = must(b.ShiftRightBy(x, must(b.And(y, must(b.ConstBits(64, 63))))))
		case 6:
			v = must(b.Select(must(b.CompareValue(x, ir.BranchCondition(r.IntN(10)), y)), x, y))
		case 7:
			v = must(b.CastUnsigned(must(b.Add(must(b.CastUnsigned(x, 32)), must(b.CastUnsigned(y, 32)))), 64))
		case 8:
			v = must(b.DivWith(ir.DivisionZero, x, y))
		case 9:
			v = must(b.FToUnsigned(must(b.FMul(must(b.FFromUnsigned(x, 64)), must(b.FFromUnsigned(y, 64)))), 64))
		case 10:
			v = must(b.FToUnsigned(must(b.FAdd(must(b.FFromUnsigned(x, 32)), must(b.FFromUnsigned(y, 32)))), 64))
		default:
			v = must(b.RotateLeft(must(b.Xor(x, y)), uint8(r.IntN(63)+1)))
		}
		values = append(values, v)
	}
	for range 4 + r.IntN(12) {
		step()
	}
	if r.IntN(2) == 0 {
		// A counted loop accumulating into a Var.
		head, done := b.NewLabel(), b.NewLabel()
		check(b.Bind(head))
		p, err := b.CompareImmediate(must(b.Get(i)), ir.BranchAboveEqual, int64(1+r.IntN(5)))
		check(err)
		check(b.Branch(p, done))
		values = append(values, must(b.Get(acc)), must(b.Get(i)))
		for range 2 + r.IntN(6) {
			step()
		}
		check(b.Set(acc, values[len(values)-1]))
		check(b.Set(i, must(b.Add(must(b.Get(i)), must(b.ConstBits(64, 1))))))
		check(b.Jump(head))
		check(b.Bind(done))
		values = append(values[:3], must(b.Get(acc)))
	}
	if r.IntN(2) == 0 {
		// A branch whose arms join with a Var.
		other, join := b.NewLabel(), b.NewLabel()
		p, err := b.Compare(pick(), ir.BranchCondition(r.IntN(10)), pick())
		check(err)
		check(b.Branch(p, other))
		before := len(values)
		step()
		check(b.Set(v, values[len(values)-1]))
		check(b.Jump(join))
		check(b.Bind(other))
		values = values[:before]
		step()
		check(b.Set(v, values[len(values)-1]))
		check(b.Bind(join))
		values = append(values[:before], must(b.Get(v)))
	}
	for range 2 + r.IntN(6) {
		step()
	}
	check(b.Return(values[len(values)-1]))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// wasmCodeSize lowers p for Wasm and returns its body's size.
func wasmCodeSize(t testing.TB, target Target, p ir.Input) int {
	u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal})
	if err != nil {
		t.Fatal(err)
	}
	return len(u.wasm.code)
}

// TestWasmStackifySize measures RegStackify on 2000 random programs: the
// body bytes with and without it. node runs the stackified bodies in the
// compile_test and varfuzz tests; here it must shrink them.
func TestWasmStackifySize(t *testing.T) {
	target, err := NewTarget(TargetSpec{Architecture: "wasm"})
	if err != nil {
		t.Fatal(err)
	}
	count := 2000
	if testing.Short() {
		count = 200
	}
	r := rand.New(rand.NewPCG(11, 12))
	var programs []*ir.SealedProgram
	for range count {
		programs = append(programs, wasmRandomProgram(t, r))
	}
	sizes := func() (total int) {
		for _, p := range programs {
			total += wasmCodeSize(t, target, p)
		}
		return total
	}
	with := sizes()
	wasmStackifyMoves = false
	inPlace := sizes()
	wasmStackifyMoves = true
	wasmStackifyEnabled = false
	without := sizes()
	wasmStackifyEnabled = true
	t.Logf("%d programs: %d bytes without RegStackify, %d in place only (%.1f%% smaller), %d with moves (%.1f%% smaller)", count, without,
		inPlace, 100*float64(without-inPlace)/float64(without), with, 100*float64(without-with)/float64(without))
	if with >= inPlace || inPlace >= without {
		t.Fatalf("RegStackify did not shrink the bodies: %d bytes, %d in place only, %d without", with, inPlace, without)
	}
}

// wasmTestCode is hand-written code for TestWasmStackifyMoves: get and set
// name locals by number, and a set is a candidate.
type wasmTestCode []wasmInsn

func (c *wasmTestCode) set(local uint64) int {
	*c = append(*c, wasmInsn{kind: wasmLocal, op: targetwasm.LocalSet, value: local, candidate: true})
	return len(*c) // the def of its gets
}

// get reads local, which def (from set) defined, or 0 for none.
func (c *wasmTestCode) get(local uint64, def int) {
	*c = append(*c, wasmInsn{kind: wasmLocal, op: targetwasm.LocalGet, value: local, def: int32(def)})
}

func (c *wasmTestCode) op(o targetwasm.Opcode) { *c = append(*c, wasmInsn{kind: wasmPlain, op: o}) }

func (c *wasmTestCode) i64(v uint64) { *c = append(*c, wasmInsn{kind: wasmI64, value: v}) }

func (c *wasmTestCode) memory(o targetwasm.Opcode) {
	*c = append(*c, wasmInsn{kind: wasmMemory, op: o, align: 3})
}

func (c *wasmTestCode) call(pops, pushes uint16) {
	*c = append(*c, wasmInsn{kind: wasmSymbol, op: targetwasm.Call, encoding: machine.RelocWasmFunctionIndex, symbol: "f", pops: pops, pushes: pushes})
}

// wasmText renders code as one line, locals by their numbers.
func wasmText(code []wasmInsn) string {
	a := targetwasm.NewTextAssembler()
	(&wasmBody{params: make([]targetwasm.ValType, 16), code: code}).render(a)
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(a.String()), "\n") {
		lines = append(lines, strings.TrimSpace(line))
	}
	return strings.Join(lines, " ; ")
}

// TestWasmStackifyMoves checks RegStackify's moves on hand-written code: a
// pure definition (its tree) sinks to its only get past pure code and local
// accesses, and stays where it is when the code between has a store, a
// call, a load, a division or a write of a local the tree reads, or when
// the tree has a load or a division.
func TestWasmStackifyMoves(t *testing.T) {
	// tree is t = a + b, at locals 0 and 1, into local 8.
	tree := func(c *wasmTestCode, impure targetwasm.Opcode) int {
		c.get(0, 0)
		switch impure {
		case targetwasm.I64Load:
			c.memory(targetwasm.I64Load)
		case targetwasm.I64DivU:
			c.get(1, 0)
			c.op(targetwasm.I64DivU)
		default:
			c.get(1, 0)
			c.op(targetwasm.I64Add)
		}
		return c.set(8)
	}
	for _, c := range []struct {
		name string
		// between writes the code between t's definition and its use,
		// which pushes one value: the use subtracts t from it.
		between func(c *wasmTestCode)
		impure  targetwasm.Opcode
		want    string
	}{
		{"pure", func(c *wasmTestCode) { c.get(2, 0); c.i64(1); c.op(targetwasm.I64Add) }, 0,
			"local.get 2 ; i64.const 1 ; i64.add ; local.get 0 ; local.get 1 ; i64.add ; i64.sub ; end"},
		{"local", func(c *wasmTestCode) {
			c.get(2, 0)
			c.i64(3)
			c.op(targetwasm.I64Mul)
			c.get(3, 0)
			c.set(4)
			c.get(5, 0)
			c.op(targetwasm.I64Add)
		}, 0,
			"local.get 2 ; i64.const 3 ; i64.mul ; local.get 3 ; local.set 4 ; local.get 5 ; i64.add ; local.get 0 ; local.get 1 ; i64.add ; i64.sub ; end"},
		{"store", func(c *wasmTestCode) { c.get(2, 0); c.get(3, 0); c.memory(targetwasm.I64Store); c.get(4, 0) }, 0,
			"local.get 0 ; local.get 1 ; i64.add ; local.set 8 ; local.get 2 ; local.get 3 ; i64.store ; local.get 4 ; local.get 8 ; i64.sub ; end"},
		{"call", func(c *wasmTestCode) { c.get(2, 0); c.call(1, 1) }, 0,
			"local.get 0 ; local.get 1 ; i64.add ; local.set 8 ; local.get 2 ; call $f ; local.get 8 ; i64.sub ; end"},
		{"load", func(c *wasmTestCode) { c.get(2, 0); c.memory(targetwasm.I64Load) }, 0,
			"local.get 0 ; local.get 1 ; i64.add ; local.set 8 ; local.get 2 ; i64.load ; local.get 8 ; i64.sub ; end"},
		{"division", func(c *wasmTestCode) { c.get(2, 0); c.get(3, 0); c.op(targetwasm.I64DivS) }, 0,
			"local.get 0 ; local.get 1 ; i64.add ; local.set 8 ; local.get 2 ; local.get 3 ; i64.div_s ; local.get 8 ; i64.sub ; end"},
		{"write", func(c *wasmTestCode) { c.get(2, 0); c.get(3, 0); c.set(1) }, 0,
			"local.get 0 ; local.get 1 ; i64.add ; local.set 8 ; local.get 2 ; local.get 3 ; local.set 1 ; local.get 8 ; i64.sub ; end"},
		{"loaded", func(c *wasmTestCode) { c.get(2, 0) }, targetwasm.I64Load,
			"local.get 0 ; i64.load ; local.set 8 ; local.get 2 ; local.get 8 ; i64.sub ; end"},
		{"divided", func(c *wasmTestCode) { c.get(2, 0) }, targetwasm.I64DivU,
			"local.get 0 ; local.get 1 ; i64.div_u ; local.set 8 ; local.get 2 ; local.get 8 ; i64.sub ; end"},
	} {
		var code wasmTestCode
		def := tree(&code, c.impure)
		c.between(&code)
		code.get(8, def)
		code.op(targetwasm.I64Sub)
		if got := wasmText(wasmStackifyCode(code)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}
