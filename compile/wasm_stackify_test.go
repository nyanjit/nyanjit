package compile

import (
	"math/rand/v2"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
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
	wasmStackifyEnabled = false
	without := sizes()
	wasmStackifyEnabled = true
	t.Logf("%d programs: %d bytes without RegStackify, %d with (%.1f%% smaller)", count, without, with, 100*float64(without-with)/float64(without))
	if with >= without {
		t.Fatalf("RegStackify did not shrink the bodies: %d bytes, %d without", with, without)
	}
}
