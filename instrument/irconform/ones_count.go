package irconform

import (
	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// onesCountCases cover OpOnesCount at each width: alone, feeding wider
// arithmetic, which needs a zero-extended result, and several at once, so
// that their temporaries compete for registers with live values.
func onesCountCases() []Case {
	var cases []Case
	for _, w := range widths {
		cases = append(cases, Case{Name: name("integer", ir.OpOnesCount, w), Inputs: onesCountInputs(w),
			Build: straight(append(params(w), ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 0})...)})
		// Combinations reach 1,024 inputs even at 8 bits, where the
		// single-input case is exhaustive with 256.
		values := onesCountInputs(w)
		n := max(len(values), 1024)
		var pairs, quads [][]uint64
		for i := range n {
			x := values[i%len(values)][0]
			pairs = append(pairs, []uint64{x, values[(i*7+3)%len(values)][0]})
			quads = append(quads, []uint64{x, values[(i*5+1)%len(values)][0], values[(i*11+2)%len(values)][0], ^x & mask(w)})
		}
		cases = append(cases, Case{Name: name("integer", ir.OpOnesCount, w, "add"), Inputs: pairs,
			Build: straight(append(params(w, w), ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 0},
				ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 2}, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 1},
				ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 3, B: 4})...)})
		// Each count keeps four inputs and the earlier counts live: the
		// result mixes them all, position by position.
		cases = append(cases, Case{Name: name("integer", ir.OpOnesCount, w, "live"), Inputs: quads,
			Build: straight(append(params(w, w, w, w),
				ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 0},                       // 4
				ir.Instruction{Op: ir.OpXor, Bits: w, A: 0, B: 1},                       // 5
				ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 5},                       // 6
				ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 2},                       // 7
				ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 3},                       // 8
				ir.Instruction{Op: ir.OpShiftLeft, Bits: w, A: 6, Imm: 1},               // 9
				ir.Instruction{Op: ir.OpAdd, Bits: w, A: 4, B: 9},                       // 10
				ir.Instruction{Op: ir.OpMul, Bits: w, A: 7, B: 1},                       // 11
				ir.Instruction{Op: ir.OpAdd, Bits: w, A: 10, B: 11},                     // 12
				ir.Instruction{Op: ir.OpXor, Bits: w, A: 12, B: 8},                      // 13
				ir.Instruction{Op: ir.OpAdd, Bits: w, A: 13, B: 0},                      // 14
				ir.Instruction{Op: ir.OpSub, Bits: w, A: 14, B: 2},                      // 15
				ir.Instruction{Op: ir.OpOnesCount, Bits: w, A: 15},                      // 16
				ir.Instruction{Op: ir.OpRotateLeft, Bits: w, A: 15, Imm: 3},             // 17
				ir.Instruction{Op: ir.OpXor, Bits: w, A: 17, B: 16},                     // 18
				ir.Instruction{Op: ir.OpAdd, Bits: w, A: 18, B: 3},                      // 19
				ir.Instruction{Op: ir.OpShiftRight, Bits: w, A: 19, Imm: uint64(w / 2)}, // 20
				ir.Instruction{Op: ir.OpXor, Bits: w, A: 19, B: 20})...)})
	}
	return append(cases, onesCountNeighbourCases()...)
}

// onesCountNeighbourCases put OnesCount next to what a native count could
// disturb: a compare whose flags a select or branch reads after the count
// (x86 POPCNT writes the flags), a branch on the count itself, and
// floating-point and vector values live across it (arm64 counts in V31,
// loong64 in f0/vr0).
func onesCountNeighbourCases() []Case {
	var cases []Case
	add := func(name string, w uint8, inputs [][]uint64, build func(b *nyanjit.Builder)) {
		cases = append(cases, Case{Name: name, Inputs: inputs, Build: built(build)})
	}
	for _, w := range widths {
		values := onesCountInputs(w)
		n := max(len(values), 1024)
		// Every fourth pair is equal and every fourth has a zero second
		// value, so that equality and zero tests take both ways.
		var pairs [][]uint64
		for i := range n {
			x, y := values[i%len(values)][0], values[(i*13+7)%len(values)][0]
			switch i % 4 {
			case 0:
				y = x
			case 1:
				y = 0
			}
			pairs = append(pairs, []uint64{x, y})
		}
		add(name("integer", ir.OpOnesCount, w, "select-flags"), w, pairs, func(b *nyanjit.Builder) {
			x, y := b.ParamBits(w), b.ParamBits(w)
			below := b.CompareValue(x, ir.BranchBelow, y)
			count := b.OnesCount(x)
			b.Return(b.Select(below, count, y))
		})
		add(name("control", ir.OpOnesCount, w, "branch-flags"), w, pairs, func(b *nyanjit.Builder) {
			x, y := b.ParamBits(w), b.ParamBits(w)
			equal := b.CompareValue(x, ir.BranchEqual, y)
			count := b.OnesCount(y)
			yes := b.NewLabel()
			b.Branch(b.CompareImmediate(equal, ir.BranchNotEqual, 0), yes)
			b.Return(b.Add(count, b.ConstBits(w, 3)))
			b.Bind(yes)
			b.Return(b.Xor(count, x))
		})
		add(name("control", ir.OpOnesCount, w, "branch-zero"), w, pairs, func(b *nyanjit.Builder) {
			x, y := b.ParamBits(w), b.ParamBits(w)
			count := b.OnesCount(b.And(x, y))
			zero := b.NewLabel()
			b.Branch(b.CompareImmediate(count, ir.BranchEqual, 0), zero)
			b.Return(b.Sub(count, b.ConstBits(w, 1)))
			b.Bind(zero)
			b.Return(b.Xor(x, y))
		})
		// The subtraction's flags would decide the branch, but the count
		// between them writes the flags on x86.
		add(name("control", ir.OpOnesCount, w, "branch-facts"), w, pairs, func(b *nyanjit.Builder) {
			x, y := b.ParamBits(w), b.ParamBits(w)
			diff := b.Sub(x, y)
			count := b.OnesCount(y)
			equal := b.NewLabel()
			b.Branch(b.CompareImmediate(diff, ir.BranchEqual, 0), equal)
			b.Return(b.Add(count, diff))
			b.Bind(equal)
			b.Return(b.Xor(b.Xor(count, x), b.ConstBits(w, 0x5a)))
		})
		add(name("float", ir.OpOnesCount, w, "fp-live"), w, pairs, func(b *nyanjit.Builder) {
			x, y := b.ParamBits(w), b.ParamBits(w)
			small := b.CastUnsigned(b.CastUnsigned(y, 8), 64)
			f := b.FFromUnsigned(small, 64)
			g := b.FMul(f, b.Float64(3))
			h := b.FAdd(f, b.Float64(0.5))
			count := b.OnesCount(x)
			sum := b.FAdd(b.FAdd(g, h), b.FFromUnsigned(b.CastUnsigned(count, 64), 64))
			b.Return(b.Xor(b.FToUnsigned(sum, 64), b.CastUnsigned(b.OnesCount(y), 64)))
		})
		add(name("vector", ir.OpOnesCount, w, "vector-live"), w, pairs, func(b *nyanjit.Builder) {
			x, y := b.ParamBits(w), b.ParamBits(w)
			t := ir.Vec(2, 64)
			v := b.Splat(t, b.CastUnsigned(y, 64))
			count := b.CastUnsigned(b.OnesCount(x), 64)
			u := b.Add(v, b.InsertLane(b.Splat(t, count), 1, b.CastUnsigned(x, 64)))
			b.Return(b.Xor(b.ExtractLane(u, 0), b.Mul(b.ExtractLane(u, 1), b.ExtractLane(v, 0))))
		})
	}
	return cases
}

// onesCountInputs returns distinct inputs at width bits, at least 1,024
// of them, or all 256 at 8 bits: zero, all ones, every single bit and its
// complement, every run of low and of high ones (so every population count),
// alternating bits, the top bit, each byte repeated, and pseudo-random
// values, thin, dense and in between.
func onesCountInputs(bits uint8) [][]uint64 {
	m := mask(bits)
	seen := map[uint64]bool{}
	var inputs [][]uint64
	add := func(x uint64) {
		x &= m
		if !seen[x] {
			seen[x] = true
			inputs = append(inputs, []uint64{x})
		}
	}
	for _, x := range edges(bits) {
		add(x)
	}
	add(0x5555555555555555)
	add(0xaaaaaaaaaaaaaaaa)
	add(0x3333333333333333)
	add(0xcccccccccccccccc)
	add(0x0f0f0f0f0f0f0f0f)
	add(0xf0f0f0f0f0f0f0f0)
	add(0x00ff00ff00ff00ff)
	add(0xff00ff00ff00ff00)
	add(0x0000ffff0000ffff)
	add(0xffff0000ffff0000)
	add(0x00000000ffffffff)
	add(0xffffffff00000000)
	add(1 << (bits - 1))
	for i := uint8(0); i < bits; i++ {
		add(1 << i)
		add(^(uint64(1) << i))
		add(m >> i)
		add(m << i)
	}
	for b := 0; b < 256; b++ {
		add(uint64(b) * 0x0101010101010101)
	}
	// SplitMix64, with a population count chosen per value: a random
	// value keeps about half its bits, so thin and dense values are drawn
	// by combining several.
	state := uint64(0x9e3779b97f4a7c15) * uint64(bits)
	next := func() uint64 {
		state += 0x9e3779b97f4a7c15
		z := state
		z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
		z = (z ^ z>>27) * 0x94d049bb133111eb
		return z ^ z>>31
	}
	for k := 0; len(inputs) < 1024 || k < 512; k++ {
		x := next()
		switch k % 4 {
		case 1:
			x &= next() & next()
		case 2:
			x |= next() | next()
		case 3:
			x ^= next() >> (k % 64)
		}
		add(x)
		if len(seen) == 1<<bits {
			break
		}
	}
	return inputs
}
