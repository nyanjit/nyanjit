package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

func TestBaselineLabelParamBounds(t *testing.T) {
	target, err := NewTarget(TargetSpec{Architecture: "arm64", Tier: TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range []ir.Type{ir.Scalar(64), ir.Vec(4, 32)} {
		if typ.Kind == ir.VectorKind && allocationCheckEnabled {
			continue
		}
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		v := pb.Param(entry, abi.Word{Bits: 64})
		if typ.Kind == ir.VectorKind {
			v = pb.Append(entry, ir.Instruction{Op: ir.OpVLoad, Type: typ, Bits: 32, A: v})
		}
		label := pb.NewBlock(typ)
		pb.Jump(entry, label, v)
		x := pb.BlockParam(label, 0)
		if typ.Kind == ir.VectorKind {
			x = pb.Append(label, ir.Instruction{Op: ir.OpVExtract, Type: ir.Scalar(32), Bits: 32, A: x})
		}
		pb.Return(label, x)
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		for _, index := range []uint64{0, 1} {
			q := p.Clone()
			for i := range q.Instructions {
				if q.Instructions[i].Op == ir.OpLabelParam {
					q.Instructions[i].Imm = index
				}
			}
			s, err := newBaselineStream(target, Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			// Whole-program legalization feeds native vector records directly.
			s.baseline.wholeProgram, s.baseline.nativeVectors = true, typ.Kind == ir.VectorKind
			if err = programSegments(q, s.Segment); err == nil {
				_, err = s.Unit()
			}
			if index == 0 && err != nil || index != 0 && (err == nil || !strings.Contains(err.Error(), "label parameter 1 of 1")) {
				t.Errorf("%v index %d: %v", typ, index, err)
			}
		}
	}
}
