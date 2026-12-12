package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

func estimateID(x uint64) bool          { return x == uint64(intrinsic.RCPPS) || x == uint64(intrinsic.RSQRTPS) }
func isEstimate(i *ir.Instruction) bool { return i.Op == ir.OpIntrinsic && estimateID(i.Imm) }

// A Stream keeps lanes between segments. Whole programs can carry the
// native XMM pieces directly, including through variable and label homes.
func (l *vectorLegalizer) estimate(id int, i ir.Instruction, stream bool) error {
	if l.arch != "amd64" || !stream && !(l.engine && l.native) {
		in := l.unpack(i.Args[0])
		out := l.lanesFor(len(in))
		for _, x := range in {
			out = append(out, l.estimateLane(x, intrinsic.ID(i.Imm) == intrinsic.RSQRTPS))
		}
		l.values[id] = l.pack(i.Type, out)
		l.reports = append(l.reports, abi.VectorOperation{Position: id, Operation: uint8(i.Op), Type: i.Type, Lowering: abi.Scalarized})
		return nil
	}
	input := l.values[i.Args[0]]
	if stream {
		l.native = true
		input = l.pack(i.Type, input.lanes)
		l.native = false
	}
	n := int(i.Type.Lanes) / 4
	if len(input.pieces) != n {
		return ErrUnsupported
	}
	report := abi.VectorOperation{Position: id, Operation: uint8(i.Op), Type: i.Type, Lowering: abi.Native}
	if n > 1 {
		report.Lowering = abi.Split
	}
	i.Type = ir.Vec(4, 32)
	out := carve(&l.pieceArena, n)
	for _, p := range input.pieces {
		if p.t != i.Type || !p.native {
			return ErrUnsupported
		}
		i.Args = []int{p.id}
		out = append(out, vectorPiece{l.emit(i), i.Type, true})
	}
	l.values[id] = legalizedValue{pieces: out}
	if stream {
		l.values[id] = legalizedValue{lanes: l.unpack(id)}
	}
	l.reports = append(l.reports, report)
	return nil
}

// XMM is the widest physical allocation. VZEROUPPER preserves every
// allocation. VZEROALL destroys every XMM, including reserved scratch.
// Pinned homes and constants cannot be evicted like ordinary values.
func (e *baselineEngine) lowerVectorClear(op ir.Opcode) {
	a := &e.alloc
	var slots [16]int32
	var pins uint64
	if op == ir.OpVZeroAll {
		const xmm = uint64(0xffff) << fpBase
		a.used |= xmm
		pins = a.pinned & xmm
		for m := xmm & e.m.allocatable &^ (a.free | pins); m != 0; m &= m - 1 {
			e.evict(int8(trailingZeros(m)))
		}
		for m := pins; m != 0; m &= m - 1 {
			r := int8(trailingZeros(m))
			slot := e.vectorPoolSlot()
			slots[r-fpBase] = slot
			e.put(bPhys{k: pkSpill, w: 128, a: r, imm: uint64(slot)})
		}
	}
	e.put(bPhys{k: pkVector, sub: uint8(op), a: noReg, b: noReg, c: noReg, d: noReg})
	for m := pins; m != 0; m &= m - 1 {
		r := int8(trailingZeros(m))
		slot := slots[r-fpBase]
		e.put(bPhys{k: pkReload, w: 128, a: r, imm: uint64(slot)})
		if !e.checkpoints {
			a.vpoolFree = append(a.vpoolFree, slot)
		}
	}
}
