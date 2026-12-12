package irinterp

import (
	"math"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

type mathGraph map[intrinsic.ID][]mathRow

// Evaluate the original recipe independently of the compiler's remapping.
// Keep symbol overrides, memory taint and the step limit across child calls.
func (m *machine) mathIntrinsic(i int, ins *ir.Instruction) error {
	if k := intrinsic.ID(ins.Imm) - intrinsic.FAdd; k < intrinsic.ID(len(scalarPrimitives)) {
		row := ir.Instruction{Op: scalarPrimitives[k], Bits: ins.Bits, A: ins.Args[0]}
		if len(ins.Args) > 1 {
			row.B = ins.Args[1]
		}
		if len(ins.Args) > 2 {
			row.C = ins.Args[2]
		}
		return m.scalar(i, &row)
	}
	if row, ok := scalarConversion(ins); ok {
		return m.scalar(i, &row)
	}
	if id := intrinsic.ID(ins.Imm); id >= intrinsic.FNeg && id <= intrinsic.FCopySign {
		a := m.vals[ins.Args[0]]
		sign := uint64(1) << (ins.Bits - 1)
		switch id {
		case intrinsic.FNeg:
			a.x ^= sign
		case intrinsic.FAbs:
			a.x &^= sign
		case intrinsic.FCopySign:
			b := m.vals[ins.Args[1]]
			a.x = a.x&^sign | b.x&sign
			a.t = merge(a, b)
		}
		m.vals[i] = a
		return nil
	}
	rows := mathRecipes[intrinsic.ID(ins.Imm)]
	if len(rows) == 0 {
		return ErrUnsupported
	}
	old := m.vals
	n := len(ins.Args)
	m.vals = make([]value, len(rows)+n)
	for k, x := range ins.Args {
		arg := old[x]
		if ins.Bits == 32 {
			arg = floatResult(64, math.Float64bits(float64(math.Float32frombits(uint32(arg.x)))), arg)
		}
		m.vals[k] = arg
	}
	for k := range rows {
		m.steps++
		if m.steps > m.opts.MaxSteps {
			m.vals = old
			return ErrStepLimit
		}
		var row ir.Instruction
		rows[k].decodeInto(&row)
		if err := m.scalar(k+n, &row); err != nil {
			m.vals = old
			return err
		}
	}
	v := m.vals[len(m.vals)-1]
	m.vals = old
	if ins.Bits == 32 {
		v = floatResult(32, uint64(math.Float32bits(float32(math.Float64frombits(v.x)))), v)
	}
	m.vals[i] = v
	return nil
}
