package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// stackVectorProgram is stackSkipProgram with a vector copy first, which
// sends a baseline program through the vector legalizer.
func stackVectorProgram(t *testing.T, bits uint8, words int, vector bool) *ir.SealedProgram {
	t.Helper()
	p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: words * int(bits/8), Align: int(bits / 8)}}}
	add := func(ins ir.Instruction) int {
		p.Instructions = append(p.Instructions, ins)
		return len(p.Instructions) - 1
	}
	load, store := ir.OpLoad64, ir.OpStore64
	if bits == 32 {
		load, store = ir.OpLoad32, ir.OpStore32
	}
	x := add(ir.Instruction{Op: ir.OpParam, Bits: bits})
	q := add(ir.Instruction{Op: ir.OpParam, Bits: bits})
	if vector {
		vt := ir.Vec(16, 8)
		from := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: q, B: add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 16})})
		v := add(ir.Instruction{Op: ir.OpVLoad, Type: vt, Bits: 8, A: from})
		add(ir.Instruction{Op: ir.OpVStore, Type: vt, Bits: 8, A: q, B: v})
	}
	base := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	at := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: base, B: add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: uint64(bits / 8)})})
	add(ir.Instruction{Op: store, Bits: bits, A: at, B: x, Aligned: bits == 32})
	p.Result = add(ir.Instruction{Op: load, Bits: bits, A: at, Aligned: bits == 32})
	sealed, err := ir.SealOwned(p)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

// TestStackAreaVectorZeroOnce checks that a baseline program whose vectors
// go through the legalizer zeroes its stack areas once, as the same
// program without vectors does: the engine's prologue zeroes them, and the
// legalizer adds no zero stores of its own.
func TestStackAreaVectorZeroOnce(t *testing.T) {
	const words = 6
	for _, arch := range stackArchitectures {
		tg, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		zeroStores := func(vector bool) int {
			stores := func(skip bool) int {
				p := stackVectorProgram(t, pointerBits(arch), words, vector)
				u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, SkipStackAreaZeroing: skip})
				if err != nil {
					t.Fatalf("%s vector=%v: %v", arch, vector, err)
				}
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				return stackSkipStores(arch, l)
			}
			return stores(false) - stores(true)
		}
		plain, vector := zeroStores(false), zeroStores(true)
		want := plain
		if arch == "386" {
			// The legalizer makes one 4-byte area per word, which takes an
			// 8-byte engine slot of its own: twice the slots (TODO.md).
			want = 2 * plain
		}
		if plain < 1 || vector != want {
			t.Errorf("%s: %d zero stores with a vector copy, %d without", arch, vector, plain)
		}
	}
}
