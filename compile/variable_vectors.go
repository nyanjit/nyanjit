package compile

import "github.com/moriyoshi/nyanjit/ir"

// initializeVariables gives each source Var its legalized Vars: one per
// native piece for a vector the baseline engine keeps whole (pieceType),
// otherwise one per lane, or the Var itself for a scalar.
func (l *vectorLegalizer) initializeVariables() {
	l.variableIDs = make([][]int, len(l.source.Variables))
	for id, v := range l.source.Variables {
		count, typ := 1, v.Type
		switch {
		case l.pieceType(v.Type):
			count, typ = int(v.Type.Bits()/128), ir.Vec(128/uint16(v.Type.LaneBits), v.Type.LaneBits)
		case v.Type.Kind == ir.VectorKind:
			count, typ = int(v.Type.Lanes), ir.Scalar(v.Type.LaneBits)
		case v.Type.Kind == ir.MaskKind:
			count, typ = int(v.Type.Lanes), ir.Scalar(8)
		}
		for range count {
			copy := v
			if count > 1 {
				copy.Type = typ
			}
			copy.Initial = nil
			l.variableIDs[id] = append(l.variableIDs[id], len(l.out.Variables))
			l.out.Variables = append(l.out.Variables, copy)
		}
	}
}
func (l *vectorLegalizer) finishVariables() {
	for id, v := range l.source.Variables {
		ids := l.variableIDs[id]
		for lane, dst := range ids {
			copy := &l.out.Variables[dst]
			copy.Declaration = l.boundary[v.Declaration]
			for _, initial := range v.Initial {
				values := l.parts(initial)
				if len(ids) > 1 {
					copy.Initial = append(copy.Initial, values[lane])
				} else {
					copy.Initial = append(copy.Initial, values...)
				}
			}
			if !v.Immutable && len(ids) > 1 {
				copy.Declaration += lane
			}
		}
	}
}
func (l *vectorLegalizer) variableOperation(id int, i ir.Instruction) (bool, error) {
	if i.Op == ir.OpScopeEnter || i.Op == ir.OpScopeLeave {
		copy := i.Clone()
		copy.Args = nil
		for _, x := range i.Args {
			copy.Args = append(copy.Args, l.parts(x)...)
		}
		x := l.emit(copy)
		l.values[id] = legalizedValue{lanes: []int{x}}
		return true, nil
	}
	if i.Op != ir.OpGet && i.Op != ir.OpSet {
		return false, nil
	}
	ids := l.variableIDs[i.Variable]
	// A Stream's scalarizer (baselineVectors) has no source Vars and is
	// never native.
	pieces := l.native && l.engine && l.pieceType(l.source.Variables[i.Variable].Type)
	out := legalizedValue{}
	var ins []int
	for lane, dst := range ids {
		copy := i
		copy.Variable = dst
		if len(ids) > 1 || pieces {
			copy.Type = l.out.Variables[dst].Type
			copy.Bits = copy.Type.LaneBits
			copy.Imm = 0
		}
		if i.Op == ir.OpSet {
			values := l.parts(i.A)
			if len(ids) == 1 {
				copy.A = values[0]
			} else {
				copy.A = values[lane]
			}
		}
		x := l.emit(copy)
		ins = append(ins, x)
		if pieces && i.Op == ir.OpGet {
			out.pieces = append(out.pieces, vectorPiece{x, copy.Type, true})
		}
	}
	if !pieces || i.Op == ir.OpSet {
		out.lanes = ins
	}
	if i.Op == ir.OpSet {
		out.lanes = out.lanes[len(out.lanes)-1:]
	}
	l.values[id] = out
	return true, nil
}
