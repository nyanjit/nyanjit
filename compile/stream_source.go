package compile

import "github.com/nyanjit/nyanjit/ir"

// streamSource owns the source of a checked Stream. Its program has all
// metadata but no instructions. Each reader expands into private storage.
type streamSource struct {
	program ir.Program
	rows    []sourceRow
	full    []ir.Instruction
}

// sourceRow is pointer-free. Store uncommon instructions verbatim in full,
// indexed by imm. Keep op even for escapes so label scans need no decoding.
type sourceRow struct {
	imm      uint64
	a, b, c  int32
	variable int16
	typ      ir.Type
	op       ir.Opcode
	bits     uint8
	order    ir.ByteOrder
	flags    uint8
}

const (
	sourceFull uint8 = 1 << iota
	sourceAligned
	sourceContract
	sourcePair
	sourceUnary
)

func (r *segmentRecorder) own(ins *ir.Instruction) {
	ins.Args = r.ownedInts(ins.Args)
	if ins.Data != nil {
		ins.Data = append([]byte(nil), ins.Data...)
	}
	if ins.Effect != nil {
		effect := ins.Effect.Clone()
		ins.Effect = &effect
	}
	if ins.Signature != nil {
		sig := ins.Signature.Clone()
		ins.Signature = &sig
	}
}

func (r *segmentRecorder) record(row *sourceRow, ins *ir.Instruction) {
	// Unary and binary intrinsics fit in the ordinary operand slots. Keep any
	// extra fields verbatim so validation can still reject malformed input.
	unary := ins.Op == ir.OpIntrinsic && len(ins.Args) == 1 && ins.A == 0 && int(int32(ins.Args[0])) == ins.Args[0]
	pair := ins.Op == ir.OpIntrinsic && len(ins.Args) == 2 && ins.A == 0 && ins.B == 0 &&
		int(int32(ins.Args[0])) == ins.Args[0] && int(int32(ins.Args[1])) == ins.Args[1]
	// Scope entries may acquire captures in later segments.
	if ins.Args != nil && !pair && !unary || ins.Data != nil || ins.Symbol != "" || ins.Effect != nil || ins.Signature != nil ||
		ins.Op == ir.OpScopeEnter || ins.EntryReg != 0 || int(int16(ins.Variable)) != ins.Variable ||
		int(int32(ins.A)) != ins.A || int(int32(ins.B)) != ins.B || int(int32(ins.C)) != ins.C {
		*row = sourceRow{op: ins.Op, imm: uint64(len(r.full)), flags: sourceFull}
		r.full = append(r.full, *ins)
		r.own(&r.full[len(r.full)-1])
		return
	}
	*row = sourceRow{
		imm: ins.Imm, a: int32(ins.A), b: int32(ins.B), c: int32(ins.C), variable: int16(ins.Variable),
		typ: ins.Type, op: ins.Op, bits: ins.Bits, order: ins.ByteOrder,
	}
	if unary {
		row.flags |= sourceUnary
		row.a = int32(ins.Args[0])
	} else if pair {
		row.flags |= sourcePair
		row.a, row.b = int32(ins.Args[0]), int32(ins.Args[1])
	}
	if ins.Aligned {
		row.flags |= sourceAligned
	}
	if ins.Contract {
		row.flags |= sourceContract
	}
}

// decodeInto fills a zeroed instruction. Scalar rows leave payloads nil.
func (row *sourceRow) decodeInto(dst *ir.Instruction, full []ir.Instruction) {
	if row.flags&sourceFull != 0 {
		*dst = full[row.imm]
		return
	}
	dst.Imm, dst.A, dst.B, dst.C = row.imm, int(row.a), int(row.b), int(row.c)
	if row.flags&sourceUnary != 0 {
		dst.Args = []int{dst.A}
		dst.A = 0
	} else if row.flags&sourcePair != 0 {
		dst.Args = []int{dst.A, dst.B}
		dst.A, dst.B = 0, 0
	}
	dst.Variable, dst.Type, dst.Op = int(row.variable), row.typ, row.op
	dst.Bits, dst.ByteOrder = row.bits, row.order
	dst.Aligned, dst.Contract = row.flags&sourceAligned != 0, row.flags&sourceContract != 0
}

func (row *sourceRow) decode(full []ir.Instruction) (ins ir.Instruction) {
	row.decodeInto(&ins, full)
	return ins
}

func (r *segmentRecorder) length() int {
	if r.compact {
		return len(r.rows)
	}
	return len(r.instructions)
}

func (r *segmentRecorder) at(i int) ir.Instruction {
	if r.compact {
		return r.rows[i].decode(r.full)
	}
	return r.instructions[i]
}

func (r *segmentRecorder) scopeEntry(i int) *ir.Instruction {
	if !r.compact {
		return &r.instructions[i]
	}
	if r.rows[i].op != ir.OpScopeEnter {
		return nil
	}
	return &r.full[r.rows[i].imm]
}

func expandRows(rows []sourceRow, full []ir.Instruction) []ir.Instruction {
	if len(rows) == 0 {
		return nil
	}
	out := make([]ir.Instruction, len(rows))
	for i := range rows {
		rows[i].decodeInto(&out[i], full)
	}
	return out
}

func (s *streamSource) expand() *ir.Program {
	p := s.program
	p.Instructions = expandRows(s.rows, s.full)
	return &p
}

// sealCopy gives SealOwned private metadata and payloads. Decoding the
// scalars directly into that copy avoids cloning a second full table.
func (s *streamSource) sealCopy() (*ir.SealedProgram, error) {
	p := s.program.Clone()
	p.Instructions = expandRows(s.rows, s.full)
	if len(s.full) != 0 {
		for i := range s.rows {
			if s.rows[i].flags&sourceFull != 0 {
				p.Instructions[i] = p.Instructions[i].Clone()
			}
		}
	}
	return ir.SealOwned(p)
}
