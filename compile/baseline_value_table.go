package compile

import (
	"encoding/binary"
	"slices"

	"github.com/nyanjit/nyanjit/ir"
)

// valueSwitch recognizes an entry switch followed only by constant
// returns. Labels are resolved but no allocation facts have been built.
// Inspect every arm before changing the graph, including the default.
func (e *baselineEngine) valueSwitch() error {
	head := &e.blocks[0]
	if head.nArgs != 0 || head.to == 0 || len(e.vars) != 0 || len(e.scopes) != 1 ||
		len(e.stack.areas) != 0 || e.hasVector ||
		e.hasCall || e.hasSyscall || e.checkpointOps || e.fault.any {
		return nil
	}
	// The literal encoder has one table slot. External math references
	// already need it, whereas ordinary symbols have their own relocations.
	if e.f.Context == ContextExternal && slices.Contains(e.symbols, ir.MathPi4Symbol) {
		return nil
	}
	width := e.valueBits(head.result)
	count := int(min(uint64(head.nCases), switchEntries(width)))
	if width > e.ptrBits || count < e.f.MinValueTableCases {
		return nil
	}
	cases := e.cases[head.caseStart:][:count]
	for _, dst := range cases {
		if dst == 0 {
			return nil
		}
	}
	var bits uint8
	for b := 1; b < len(e.blocks); b++ {
		arm := &e.blocks[b]
		// A result may refer to a constant in the entry or its own arm.
		// Leave other cross-block references for the dominance check.
		if arm.term != ir.TermReturn || arm.nRes != 0 || arm.result == noValue || arm.result >= head.end && arm.result < arm.first {
			return nil
		}
		for i := arm.first; i < arm.end; i++ {
			if e.recs[i].op != ir.OpConst {
				return nil
			}
		}
		r := e.recs[arm.result]
		if r.op != ir.OpConst || r.fl&rfSymbol != 0 || bits != 0 && bits != r.bits {
			return nil
		}
		bits = r.bits
	}
	var load ir.Opcode
	switch bits {
	case 8:
		load = ir.OpLoad8
	case 16:
		load = ir.OpLoad16
	case 32:
		load = ir.OpLoad32
	case 64:
		load = ir.OpLoad64
	default:
		return nil
	}
	stride := int(bits / 8)
	// The last entry is the out-of-range result. Round the end to a
	// whole word for targets whose literal data is emitted in words.
	data := make([]byte, ((count+1)*stride+7)&^7)
	for i := 0; i <= count; i++ {
		dst := head.to
		if i < count {
			dst = cases[i]
		}
		v := e.recs[e.blocks[dst].result].imm
		off := i * stride
		switch stride {
		case 1:
			data[off] = byte(v)
		case 2:
			binary.LittleEndian.PutUint16(data[off:], uint16(v))
		case 4:
			binary.LittleEndian.PutUint32(data[off:], uint32(v))
		case 8:
			binary.LittleEndian.PutUint64(data[off:], v)
		}
	}
	// The table has no public symbol. A private empty symbol marks its
	// address for pkTable, which resolves it against this unit's code.
	e.emit.valueTable = data
	e.blocks = e.blocks[:1]
	e.recs, e.vblock = e.recs[:head.end], e.vblock[:head.end]
	e.returns = 1
	sel := int(head.result)
	var err error
	emit := func(ins ir.Instruction) int {
		id := len(e.recs)
		if err == nil {
			err = e.instruction(id, &ins, 0)
		}
		return id
	}
	if width < e.ptrBits {
		sel = emit(ir.Instruction{Op: ir.OpCastUnsigned, Bits: e.ptrBits, A: sel})
	}
	limit := emit(ir.Instruction{Op: ir.OpConst, Bits: e.ptrBits, Imm: uint64(count)})
	valid := emit(ir.Instruction{Op: ir.OpCompare, Bits: e.ptrBits, A: sel, B: limit, Imm: uint64(ir.BranchBelow)})
	index := emit(ir.Instruction{Op: ir.OpSelect, Bits: e.ptrBits, A: valid, B: sel, C: limit})
	base := emit(ir.Instruction{Op: ir.OpConst, Bits: e.ptrBits, Imm: uint64(len(e.symbols))})
	if err != nil {
		return err
	}
	e.recs[base].fl |= rfSymbol
	e.symbols = append(e.symbols, "")
	addr := emit(ir.Instruction{Op: ir.OpAddScaled, Bits: e.ptrBits, A: base, B: index, Imm: uint64(stride)})
	result := emit(ir.Instruction{Op: load, Bits: bits, A: addr, Aligned: true})
	if err != nil {
		return err
	}
	// The last two records are a private, single-use address and its
	// naturally scaled load. Only this pair can bypass foldsIntoNext.
	if e.archID == archARM64 || e.archID == archAMD64 || e.m.wide ||
		e.target.architecture == "loong64" && bits == 8 ||
		e.target.architecture == "ppc64le" && bits <= 32 {
		e.recs[addr].fl |= rfAddress
	} else {
		e.recs[addr].fl &^= rfAddress
	}
	head.end, head.term, head.result = uint32(len(e.recs)), ir.TermReturn, uint32(result)
	return nil
}

// tableAddress identifies the address just before the synthesized
// return load. Earlier entry accesses still use the normal fold rules.
func (e *baselineEngine) tableAddress(i uint32) bool {
	return e.emit.valueTable != nil && i+1 == e.blocks[0].result
}
