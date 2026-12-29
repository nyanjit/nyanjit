package ebpf

import (
	"encoding/binary"
	"math/bits"
	"math/rand/v2"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// assemble encodes a sequence of machine instructions, each at its PC, and
// ends it with OpReturn.
func assemble(t *testing.T, seq []machine.Instruction) []byte {
	t.Helper()
	a := NewByteAssembler(abi.StackPlatform, 0)
	for _, ins := range append(seq, machine.Instruction{Op: machine.OpReturn}) {
		a.SetPC(a.AssembledSize())
		if err := machine.Visit(ins, a); err != nil {
			t.Fatalf("%+v: %v", ins, err)
		}
	}
	return a.Bytes()
}

// runSeq runs seq in the interpreter with memory as the region and returns r0.
func runSeq(t *testing.T, seq []machine.Instruction, memory []byte) uint64 {
	t.Helper()
	code := assemble(t, seq)
	r0, err := runVM(code, 0, [5]uint64{}, memory, 1<<16)
	if err != nil {
		t.Fatalf("%v\n%s", err, listing(code))
	}
	return r0
}

func listing(code []byte) string {
	x := NewTextAssembler(abi.StackPlatform, 0)
	x.code = code
	return x.Text()
}

func constant(r backend.Register, v uint64) machine.Instruction {
	return machine.Instruction{Op: machine.OpConst, A: r, Imm: v}
}

func toR0(r backend.Register) machine.Instruction {
	return machine.Instruction{Op: machine.OpMove, A: r0, B: r}
}

func mask(w uint8) uint64 {
	if w == 0 || w == 64 {
		return ^uint64(0)
	}
	return 1<<w - 1
}

// operands are random values with the edge cases.
func operands(r *rand.Rand, n int) []uint64 {
	edges := []uint64{0, 1, 2, 7, 8, 31, 32, 33, 63, 64, 65, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff,
		0x7fffffff, 0x80000000, 0xffffffff, 1 << 32, 1<<63 - 1, 1 << 63, ^uint64(0)}
	out := append([]uint64(nil), edges...)
	for len(out) < n {
		out = append(out, r.Uint64()>>r.IntN(64))
	}
	return out
}

// aliasings are the destination, first and second source register choices:
// distinct, the destination as either source, and both sources one register.
var aliasings = [][3]backend.Register{{3, 1, 2}, {1, 1, 2}, {2, 1, 2}, {3, 1, 1}, {1, 1, 1}}

func TestEncoderBinary(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	vals := operands(r, 60)
	ops := map[op.Opcode]func(a, b uint64) uint64{
		op.OpAdd: func(a, b uint64) uint64 { return a + b }, op.OpSub: func(a, b uint64) uint64 { return a - b },
		op.OpMul: func(a, b uint64) uint64 { return a * b }, op.OpAnd: func(a, b uint64) uint64 { return a & b },
		op.OpOr: func(a, b uint64) uint64 { return a | b }, op.OpXor: func(a, b uint64) uint64 { return a ^ b },
	}
	for o, f := range ops {
		for _, w := range []uint8{8, 16, 32, 64} {
			for _, al := range aliasings {
				for i := 0; i < 40; i++ {
					x, y := vals[r.IntN(len(vals))], vals[r.IntN(len(vals))]
					if al[1] == al[2] {
						y = x
					}
					seq := []machine.Instruction{constant(al[1], x), constant(al[2], y),
						{Op: machine.OpBinary, Arithmetic: o, Bits: w, A: al[0], B: al[1], C: al[2]}, toR0(al[0])}
					got, want := runSeq(t, seq, nil)&mask(w), f(x, y)&mask(w)
					if got != want {
						t.Fatalf("%v/%d %v (%#x, %#x) = %#x, want %#x", o, w, al, x, y, got, want)
					}
				}
			}
		}
	}
}

func TestEncoderShifts(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	vals := operands(r, 40)
	sext := func(x uint64, w uint8) int64 { return int64(x<<(64-w)) >> (64 - w) }
	shift := func(o op.Opcode, w uint8, x, n uint64, by bool) uint64 {
		x &= mask(w)
		if by && n >= uint64(w) {
			switch o {
			case op.OpShiftRightArithmetic:
				return uint64(sext(x, w)>>(w-1)) & mask(w)
			}
			return 0
		}
		switch o {
		case op.OpShiftLeft:
			return x << n & mask(w)
		case op.OpShiftRight:
			return x >> n
		case op.OpShiftRightArithmetic:
			return uint64(sext(x, w)>>n) & mask(w)
		case op.OpRotateLeft:
			return (x<<n | x>>(uint64(w)-n)) & mask(w)
		}
		return (x>>n | x<<(uint64(w)-n)) & mask(w)
	}
	for _, o := range []op.Opcode{op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic, op.OpRotateLeft, op.OpRotateRight} {
		for _, w := range []uint8{8, 16, 32, 64} {
			for n := uint8(0); n < w; n++ {
				for _, al := range [][2]backend.Register{{3, 1}, {1, 1}} {
					x := vals[r.IntN(len(vals))] & mask(w)
					seq := []machine.Instruction{constant(al[1], x),
						{Op: machine.OpShift, Arithmetic: o, Bits: w, A: al[0], B: al[1], Imm: uint64(n)}, toR0(al[0])}
					got := runSeq(t, seq, nil)
					if o != op.OpRotateLeft && o != op.OpRotateRight {
						// Above Bits only rotations are defined: zero.
						got &= mask(w)
					}
					if want := shift(o, w, x, uint64(n), false); got != want {
						t.Fatalf("%v/%d by %d (%#x) = %#x, want %#x", o, w, n, x, got, shift(o, w, x, uint64(n), false))
					}
				}
			}
		}
	}
	// By a register: OpShiftBy (counts of Bits or more saturate) and
	// OpShiftByModulo; narrow results are zero-extended.
	for _, modulo := range []bool{false, true} {
		for _, o := range []op.Opcode{op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic} {
			for _, w := range []uint8{8, 16, 32, 64} {
				for _, al := range aliasings {
					for i := 0; i < 30; i++ {
						x, n := vals[r.IntN(len(vals))]&mask(w), uint64(r.IntN(140))
						if al[1] == al[2] {
							n = x
						}
						opcode := machine.OpShiftBy
						want := shift(o, w, x, n, true)
						if modulo {
							opcode = machine.OpShiftByModulo
							want = shift(o, w, x, n%uint64(w), false)
						}
						seq := []machine.Instruction{constant(al[1], x), constant(al[2], n),
							{Op: opcode, Arithmetic: o, Bits: w, A: al[0], B: al[1], C: al[2]}, toR0(al[0])}
						if got := runSeq(t, seq, nil); got != want {
							t.Fatalf("%v %v/%d %v (%#x, %d) = %#x, want %#x", opcode, o, w, al, x, n, got, want)
						}
					}
				}
			}
		}
	}
}

func TestEncoderWidths(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for _, x := range operands(r, 50) {
		for n := uint8(1); n <= 64; n++ {
			for _, al := range [][2]backend.Register{{3, 1}, {1, 1}} {
				got := runSeq(t, []machine.Instruction{constant(al[1], x), {Op: machine.OpNarrow, A: al[0], B: al[1], Imm: uint64(n)}, toR0(al[0])}, nil)
				if want := x & mask(n); got != want {
					t.Fatalf("narrow %d %#x = %#x, want %#x", n, x, got, want)
				}
				got = runSeq(t, []machine.Instruction{constant(al[1], x), {Op: machine.OpSignExtend, A: al[0], B: al[1], Imm: uint64(n)}, toR0(al[0])}, nil)
				if want := uint64(int64(x<<(64-n)) >> (64 - n)); got != want {
					t.Fatalf("sign extend %d %#x = %#x, want %#x", n, x, got, want)
				}
			}
		}
		for _, w := range []uint8{16, 32, 64} {
			got := runSeq(t, []machine.Instruction{constant(1, x), {Op: machine.OpReverseBytes, Bits: w, A: 2, B: 1}, toR0(2)}, nil)
			want := bits.ReverseBytes64(x&mask(w)) >> (64 - w)
			if got != want {
				t.Fatalf("reverse %d %#x = %#x, want %#x", w, x, got, want)
			}
		}
		if got := runSeq(t, []machine.Instruction{constant(1, x), {Op: machine.OpDec, A: 2, B: 1}, toR0(2)}, nil); got != x-1 {
			t.Fatalf("dec %#x = %#x", x, got)
		}
	}
}

func TestEncoderImmediates(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for _, x := range operands(r, 80) {
		if got := runSeq(t, []machine.Instruction{constant(1, x), toR0(1)}, nil); got != x {
			t.Fatalf("const %#x = %#x", x, got)
		}
		imm := uint64(int64(int32(r.Uint32())))
		for _, o := range []op.Opcode{op.OpAdd, op.OpSub, op.OpMul, op.OpAnd, op.OpOr, op.OpXor} {
			got := runSeq(t, []machine.Instruction{constant(1, x), {Op: machine.OpBinaryImmediate, Arithmetic: o, Bits: 64, A: 2, B: 1, Imm: imm}, toR0(2)}, nil)
			want := map[op.Opcode]uint64{op.OpAdd: x + imm, op.OpSub: x - imm, op.OpMul: x * imm, op.OpAnd: x & imm, op.OpOr: x | imm, op.OpXor: x ^ imm}[o]
			if got != want {
				t.Fatalf("%v imm %#x %#x = %#x, want %#x", o, x, imm, got, want)
			}
		}
	}
}

func TestEncoderDivide(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	vals := operands(r, 40)
	for _, rem := range []bool{false, true} {
		for _, sem := range []op.DivisionSemantics{op.DivisionZero, op.DivisionAllOnes, op.DivisionUnchecked} {
			for _, w := range []uint8{8, 16, 32, 64} {
				for _, al := range aliasings {
					for i := 0; i < 30; i++ {
						x, y := vals[r.IntN(len(vals))]&mask(w), vals[r.IntN(len(vals))]&mask(w)
						if i%5 == 0 {
							y = 0
						}
						if al[1] == al[2] {
							y = x
						}
						if sem == op.DivisionUnchecked && y == 0 {
							continue
						}
						arith, want := op.OpDiv, uint64(0)
						switch {
						case rem && y == 0:
							arith, want = op.OpRem, x
						case rem:
							arith, want = op.OpRem, x%y
						case y == 0 && sem == op.DivisionAllOnes:
							want = mask(w)
						case y != 0:
							want = x / y
						}
						seq := []machine.Instruction{constant(al[1], x), constant(al[2], y),
							{Op: machine.OpDivide, Arithmetic: arith, Bits: w, A: al[0], B: al[1], C: al[2], Imm: uint64(sem)}, toR0(al[0])}
						// Zero-extended operands give a zero-extended result.
						if got := runSeq(t, seq, nil); got != want {
							t.Fatalf("%v/%d sem %d %v (%#x, %#x) = %#x, want %#x", arith, w, sem, al, x, y, got, want)
						}
					}
				}
			}
		}
	}
}

// holds reports whether condition holds for a and b at width w, the narrow
// operands zero-extended and signed ones read at w.
func holds(c op.BranchCondition, w uint8, a, b uint64) bool {
	a, b = a&mask(w), b&mask(w)
	sa, sb := int64(a<<(64-w))>>(64-w), int64(b<<(64-w))>>(64-w)
	switch c {
	case op.BranchEqual:
		return a == b
	case op.BranchNotEqual:
		return a != b
	case op.BranchLess:
		return sa < sb
	case op.BranchGreaterEqual:
		return sa >= sb
	case op.BranchLessEqual:
		return sa <= sb
	case op.BranchGreater:
		return sa > sb
	case op.BranchBelow:
		return a < b
	case op.BranchAboveEqual:
		return a >= b
	case op.BranchBelowEqual:
		return a <= b
	}
	return a > b
}

func TestEncoderCompares(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	vals := operands(r, 40)
	for c := op.BranchEqual; c <= op.BranchAbove; c++ {
		signed := c >= op.BranchLess && c <= op.BranchGreater
		for _, w := range []uint8{8, 16, 32, 64} {
			if signed && w < 32 {
				continue
			}
			for _, al := range aliasings {
				for i := 0; i < 20; i++ {
					x, y := vals[r.IntN(len(vals))]&mask(w), vals[r.IntN(len(vals))]&mask(w)
					if al[1] == al[2] {
						y = x
					}
					seq := []machine.Instruction{constant(al[1], x), constant(al[2], y),
						{Op: machine.OpCompareSet, Condition: c, Bits: w, A: al[0], B: al[1], C: al[2]}, toR0(al[0])}
					want := uint64(0)
					if holds(c, w, x, y) {
						want = 1
					}
					if got := runSeq(t, seq, nil); got != want {
						t.Fatalf("compare set %v/%d %v (%#x, %#x) = %d", c, w, al, x, y, got)
					}
				}
			}
		}
		// A branch on a register pair and on an immediate, wide ones
		// included: r0 = 1 when it is taken.
		for i := 0; i < 40; i++ {
			x, y := vals[r.IntN(len(vals))], vals[r.IntN(len(vals))]
			want := uint64(0)
			if holds(c, 64, x, y) {
				want = 1
			}
			for _, imm := range []bool{false, true} {
				cmp := machine.Instruction{Op: machine.OpCompareRegister, A: 1, B: 2}
				if imm {
					cmp = machine.Instruction{Op: machine.OpCompareImmediate, A: 1, Imm: y}
				}
				// 0: r1 = x; r2 = y; r0 = 1; cmp; jif +2 slots (over r0 = 0); r0 = 0.
				pre := []machine.Instruction{constant(1, x), constant(2, y), constant(0, 1), cmp}
				code := assemble(t, pre)
				code = code[:len(code)-8] // drop the return
				target := len(code) + 16
				seq := append(pre, machine.Instruction{Op: machine.OpJumpIf, Condition: c, Imm: uint64(target)}, constant(0, 0))
				if got := runSeq(t, seq, nil); got != want {
					t.Fatalf("branch %v imm %v (%#x, %#x) = %d\n%s", c, imm, x, y, got, listing(assemble(t, seq)))
				}
			}
		}
	}
}

func TestEncoderCarryAndSelect(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 14))
	vals := operands(r, 40)
	for _, al := range aliasings {
		for i := 0; i < 60; i++ {
			x, y := vals[r.IntN(len(vals))], vals[r.IntN(len(vals))]
			if al[1] == al[2] {
				y = x
			}
			_, carry := bits.Add64(x, y, 0)
			_, borrow := bits.Sub64(x, y, 0)
			for o, want := range map[op.Opcode]uint64{op.OpAdd: carry, op.OpSub: borrow} {
				seq := []machine.Instruction{constant(al[1], x), constant(al[2], y),
					{Op: machine.OpCarryBit, Arithmetic: o, Bits: 64, A: al[0], B: al[1], C: al[2]}, toR0(al[0])}
				if got := runSeq(t, seq, nil); got != want {
					t.Fatalf("carry %v %v (%#x, %#x) = %d, want %d", o, al, x, y, got, want)
				}
			}
			for _, cond := range []uint64{0, 1, x} {
				seq := []machine.Instruction{constant(1, cond), constant(2, x), constant(3, y),
					{Op: machine.OpSelect, A: al[0], B: 1, C: 2, D: 3}, toR0(al[0])}
				want := y
				if cond != 0 {
					want = x
				}
				if got := runSeq(t, seq, nil); got != want {
					t.Fatalf("select %v %#x ? %#x : %#x = %#x", al, cond, x, y, got)
				}
			}
			seq := []machine.Instruction{constant(2, x), constant(3, y), constant(4, 7),
				{Op: machine.OpMulAdd, A: al[0], B: 4, C: 2, D: 3}, toR0(al[0])}
			if got := runSeq(t, seq, nil); got != 7+x*y {
				t.Fatalf("muladd %#x %#x = %#x", x, y, got)
			}
			for _, scale := range []uint64{1, 2, 3, 8} {
				seq := []machine.Instruction{constant(2, x), constant(3, y), {Op: machine.OpScaled, A: al[0], B: 2, C: 3, Imm: scale}, toR0(al[0])}
				if got := runSeq(t, seq, nil); got != x+y*scale {
					t.Fatalf("scaled %#x %#x * %d = %#x", x, y, scale, got)
				}
			}
		}
	}
}

// TestVMMemory stores and loads through the region (r1 is its base) at near
// and far offsets, indexed, at every width, and through frame slots.
func TestEncoderMemory(t *testing.T) {
	r := rand.New(rand.NewPCG(15, 16))
	const size = 1 << 17
	for i := 0; i < 200; i++ {
		x := r.Uint64()
		w := []uint8{8, 16, 32, 64}[r.IntN(4)]
		disp := uint64(r.IntN(size - 16))
		var store, load machine.Instruction
		switch r.IntN(3) {
		case 0: // offset
			store = machine.Instruction{Op: machine.OpStoreOffset, A: 1, B: 2, Disp: disp, Bits: w}
			load = machine.Instruction{Op: machine.OpLoadOffset, A: 3, B: 1, Disp: disp, Bits: w}
		case 1: // indexed, with the index in r4
			scale := []uint64{1, 2, 8}[r.IntN(3)]
			index := uint64(r.IntN(size/16)) / scale
			off := uint64(r.IntN(64))
			disp = index*scale + off
			store = machine.Instruction{Op: machine.OpStoreAddress, A: 1, B: 4, C: 2, Imm: scale, Disp: off, Bits: w}
			load = machine.Instruction{Op: machine.OpLoadAddress, A: 3, B: 1, C: 4, Imm: scale, Disp: off, Bits: w}
			memory := make([]byte, size)
			seq := []machine.Instruction{constant(4, index), constant(2, x), store, load, toR0(3)}
			if got := runSeq(t, seq, memory); got != x&mask(w) {
				t.Fatalf("indexed %d at %#x: %#x, want %#x", w, disp, got, x&mask(w))
			}
			if got := binary.LittleEndian.Uint64(memory[disp:]) & mask(w); got != x&mask(w) {
				t.Fatalf("indexed %d stored %#x at %#x", w, got, disp)
			}
			continue
		default: // the plain forms at offset 0 from an address in r4
			ops := map[uint8][2]machine.Opcode{8: {machine.OpStore8, machine.OpLoad8}, 16: {machine.OpStore16, machine.OpLoad16},
				32: {machine.OpStore32, machine.OpLoad32}, 64: {machine.OpStore64, machine.OpLoad64}}[w]
			store = machine.Instruction{Op: ops[0], A: 4, B: 2}
			load = machine.Instruction{Op: ops[1], A: 3, B: 4}
			memory := make([]byte, size)
			seq := []machine.Instruction{{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAdd, Bits: 64, A: 4, B: 1, Imm: disp}, constant(2, x), store, load, toR0(3)}
			if got := runSeq(t, seq, memory); got != x&mask(w) {
				t.Fatalf("plain %d at %#x: %#x", w, disp, got)
			}
			continue
		}
		memory := make([]byte, size)
		seq := []machine.Instruction{constant(2, x), store, load, toR0(3)}
		if got := runSeq(t, seq, memory); got != x&mask(w) {
			t.Fatalf("offset %d at %#x: %#x, want %#x", w, disp, got, x&mask(w))
		}
		if got := binary.LittleEndian.Uint64(memory[disp:]) & mask(w); got != x&mask(w) {
			t.Fatalf("offset %d stored %#x at %#x", w, got, disp)
		}
	}
	// Slots: spills, reloads and a slot's address.
	for slot := 0; slot < 64; slot += 7 {
		x := r.Uint64()
		seq := []machine.Instruction{constant(2, x), {Op: machine.OpSpill, A: 2, Slot: slot}, constant(2, 0),
			{Op: machine.OpReload, A: 3, Slot: slot}, {Op: machine.OpSlotAddress, A: 4, Slot: slot},
			{Op: machine.OpLoad64, A: 5, B: 4}, {Op: machine.OpBinary, Arithmetic: op.OpXor, Bits: 64, A: 0, B: 3, C: 5}}
		if got := runSeq(t, seq, nil); got != 0 {
			t.Fatalf("slot %d: reload and address disagree by %#x", slot, got)
		}
	}
}

// TestVMDirectCall links a caller and a callee with RelocEBPFCall: the
// callee doubles r1, and the caller's r6 survives the call.
func TestEncoderDirectCall(t *testing.T) {
	caller := NewByteAssembler(abi.StackPlatform, 0)
	for _, ins := range []machine.Instruction{constant(6, 5), constant(1, 21), {Op: machine.OpCallSymbol, Symbol: "double"},
		{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 64, A: 0, B: 0, C: 6}, {Op: machine.OpReturn}} {
		caller.SetPC(caller.AssembledSize())
		if err := machine.Visit(ins, caller); err != nil {
			t.Fatal(err)
		}
	}
	callee := assemble(t, []machine.Instruction{{Op: machine.OpBinary, Arithmetic: op.OpAdd, Bits: 64, A: 0, B: 1, C: 1}})
	image := append(append([]byte(nil), caller.Bytes()...), callee...)
	linked, err := machine.LinkRelocationsAt(image, caller.Relocations(), map[string]uint64{"double": 0x10000 + uint64(len(caller.Bytes()))}, 0x10000)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := runVM(linked, 0, [5]uint64{}, nil, 1<<10); err != nil || got != 47 {
		t.Fatalf("call: %d %v\n%s", got, err, listing(linked))
	}
}

// TestEncoderReviewedForms covers the self-review's fixes: an explicitly
// little-endian 64-bit access is native, and an expansion that builds a
// value in r9 refuses r9 among the operands it reads afterwards.
func TestEncoderReviewedForms(t *testing.T) {
	x := uint64(0x0102030405060708)
	memory := make([]byte, 64)
	seq := []machine.Instruction{constant(2, x),
		{Op: machine.OpStoreOffset, A: 1, B: 2, Disp: 8, ByteOrder: op.ByteOrderLittleEndian},
		{Op: machine.OpLoadOffset, A: 3, B: 1, Disp: 8, ByteOrder: op.ByteOrderLittleEndian}, toR0(3)}
	if got := runSeq(t, seq, memory); got != x || binary.LittleEndian.Uint64(memory[8:]) != x {
		t.Fatalf("little-endian access: %#x", got)
	}
	for _, ins := range []machine.Instruction{
		{Op: machine.OpBinary, Arithmetic: op.OpSub, Bits: 64, A: 2, B: 9, C: 2},
		{Op: machine.OpScaled, A: 1, B: 9, C: 3, Imm: 8},
		{Op: machine.OpMulAdd, A: 1, B: 2, C: 3, D: 9},
		{Op: machine.OpShiftBy, Arithmetic: op.OpShiftLeft, Bits: 64, A: 1, B: 9, C: 3},
		{Op: machine.OpDivide, Arithmetic: op.OpDiv, Bits: 64, A: 1, B: 9, C: 3, Imm: uint64(op.DivisionAllOnes)},
		{Op: machine.OpCarryBit, Arithmetic: op.OpAdd, Bits: 64, A: 1, B: 9, C: 3},
		{Op: machine.OpShift, Arithmetic: op.OpRotateLeft, Bits: 64, A: 1, B: 9, Imm: 3},
		{Op: machine.OpLoadAddress, A: 1, B: 9, C: 3, Imm: 1},
	} {
		if err := machine.Visit(ins, NewByteAssembler(abi.StackPlatform, 0)); err == nil {
			t.Errorf("%+v: accepted an r9 operand", ins)
		}
	}
}
