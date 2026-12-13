package compile

import (
	"reflect"
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

func TestMathScratchReset(t *testing.T) {
	v := &baselineVectors{mathFirst: true}
	v.source.Instructions = []ir.Instruction{{Args: []int{1, 2}}}
	v.out.Instructions = []ir.Instruction{{Symbol: "borrowed"}}
	v.seg.Code = v.out.Instructions
	v.l.source, v.l.out = &v.source, &v.out
	v.l.values = []legalizedValue{{lanes: []int{0}}}
	v.l.boundary = []int{0, 1}
	v.l.laneArena = []int{0}
	if !v.resetMath() {
		t.Fatal("discarded short expansion")
	}
	if v.source.Instructions[:1][0].Args != nil || v.l.values[:1][0].lanes != nil {
		t.Fatal("retained operand or lane references")
	}
	want := baselineVectors{}
	want.source.Instructions = []ir.Instruction{}
	want.l.values = []legalizedValue{}
	want.l.boundary = []int{}
	want.l.laneArena = []int{}
	if !reflect.DeepEqual(*v, want) {
		t.Fatal("retained state outside the four scratch slices")
	}
	for _, large := range []baselineVectors{
		{source: ir.Program{Instructions: make([]ir.Instruction, 0, mathSourceLimit+1)}},
		{l: vectorLegalizer{values: make([]legalizedValue, 0, mathSourceLimit+1)}},
		{l: vectorLegalizer{boundary: make([]int, 0, mathSourceLimit+2)}},
		{l: vectorLegalizer{laneArena: make([]int, 0, 2*mathSourceLimit+1)}},
	} {
		if large.resetMath() {
			t.Fatal("retained oversized expansion scratch")
		}
	}
}
