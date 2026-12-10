package irconform

import (
	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/ir"
)

// hintCases put processor hints between arithmetic, between memory
// operations, and in a spin loop on an atomic word. A hint changes no
// register, flag or memory, so each case returns what it would without the
// hints.
func hintCases() []Case {
	var cases []Case
	kinds := []ir.HintKind{ir.HintSpinPause, ir.HintNop}
	for _, kind := range kinds {
		hint := ir.Instruction{Op: ir.OpHint, Imm: uint64(kind)}
		cases = append(cases, Case{Name: name("hint", ir.OpHint, uint8(kind), "arithmetic"), Inputs: binary(64),
			Build: straight(append(params(64, 64),
				hint,
				ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
				hint,
				hint,
				ir.Instruction{Op: ir.OpXor, Bits: 64, A: 3, B: 0})...)})
		// Between a store and a load of the same word, and a compare and
		// the select that reads it.
		cases = append(cases, Case{Name: name("hint", ir.OpHint, uint8(kind), "memory"), Buffer: memorySize, Inputs: [][]uint64{{0}, {0x0123456789abcdef}},
			Build: straight(append(params(ir.NativeWidth, 64),
				ir.Instruction{Op: ir.OpStore64, A: 0, B: 1},
				hint,
				ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: 0},
				ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 7},
				ir.Instruction{Op: ir.OpCompare, Bits: 64, A: 4, B: 1, Imm: uint64(ir.BranchBelow)},
				hint,
				ir.Instruction{Op: ir.OpSelect, Bits: 64, A: 6, B: 4, C: 5})...)})
		// A spin loop: each poll hints, then reads the word atomically,
		// until the count reaches it (at most 64 polls).
		cases = append(cases, Case{Name: "control/hint-spin-" + itoa(uint8(kind)), Inputs: unary(64), Buffer: memorySize, Build: built(func(b *nyanjit.Builder) {
			buffer, x := b.ParamNative(), b.Param()
			b.Store64(buffer, b.And(x, b.Const(63)))
			count := b.Var(b.Const(0))
			top, done := b.NewLabel(), b.NewLabel()
			b.Jump(top)
			b.Bind(top)
			b.Hint(kind)
			polled := b.AtomicLoad(buffer, 64)
			b.Branch(b.Compare(b.Get(count), ir.BranchAboveEqual, polled), done)
			b.Set(count, b.Add(b.Get(count), b.Const(1)))
			b.Jump(top)
			b.Bind(done)
			b.Hint(kind)
			b.Return(b.Add(b.Get(count), b.Load64(buffer)))
		})})
	}
	return cases
}
