package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// streamCarryless reports whether a baseline Stream multiplies carryless
// multiplication ins natively: on arm64 with pmull and on amd64 with
// pclmulqdq, as whole programs do (baselineNativeVector), outside Harden
// and the allocation checker.
func (e *baselineEngine) streamCarryless(ins *ir.Instruction) bool {
	if _, ok := carrylessSelector(ins); !ok || e.archID != archARM64 && e.archID != archAMD64 || e.options.Harden || allocationCheckEnabled {
		return false
	}
	return nativeVectorOperation(e.target.architecture, carrylessOp, ins.Type, vectorInfo(e.options).Features)
}

// carrylessLanes lowers carryless multiplication i of a Stream, which keeps
// lanes between segments: it packs each 128-bit chunk of both operands,
// multiplies the pieces with the native instruction and extracts the
// products' lanes.
func (l *vectorLegalizer) carrylessLanes(id int, i ir.Instruction) error {
	t := i.Type
	if len(i.Args) != 2 || t.Kind != ir.VectorKind || t.LaneBits != 64 || t.Lanes == 0 || t.Lanes%2 != 0 {
		return ErrInvalidFunction
	}
	native := l.native
	l.native = true
	x, y := l.pack(t, l.values[i.Args[0]].lanes), l.pack(t, l.values[i.Args[1]].lanes)
	n := int(t.Lanes) / 2
	if len(x.pieces) != n || len(y.pieces) != n {
		l.native = native
		return ErrInvalidFunction
	}
	piece := ir.Vec(2, 64)
	out := legalizedValue{pieces: carve(&l.pieceArena, n)}
	for k := range n {
		product := i
		product.Type, product.Args = piece, []int{x.pieces[k].id, y.pieces[k].id}
		out.pieces = append(out.pieces, vectorPiece{l.emit(product), piece, true})
	}
	l.native = native
	l.values[id] = out
	l.values[id] = legalizedValue{lanes: l.unpack(id)}
	report := abi.VectorOperation{Position: id, Operation: uint8(carrylessOp), Type: t, Lowering: abi.Native}
	if n > 1 {
		report.Lowering = abi.Split
	}
	l.reports = append(l.reports, report)
	return nil
}
