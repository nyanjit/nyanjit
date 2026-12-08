package compile

import (
	"errors"
	"strconv"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/ir"
)

type countedGoTargetSource struct {
	goTargetSource
	reads int
}

func (s *countedGoTargetSource) targetValue(id int) goTargetValue {
	s.reads++
	return s.goTargetSource.targetValue(id)
}

func TestGoTargetProvenanceSharedDAGIsLinear(t *testing.T) {
	const depth, calls = 8192, 8192
	p := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpConst, Bits: uint8(strconv.IntSize), Imm: 0x1234}}}
	for range depth {
		id := len(p.Instructions) - 1
		p.Instructions = append(p.Instructions, ir.Instruction{Op: ir.OpSelect, Bits: uint8(strconv.IntSize), A: 0, B: id, C: id})
	}
	source := &countedGoTargetSource{goTargetSource: &irGoTargetSource{program: p}}
	proof := goTargetProof{source: source, pointerBits: uint8(strconv.IntSize)}
	for range calls {
		if err := proof.add(len(p.Instructions) - 1); err != nil {
			t.Fatal(err)
		}
	}
	if len(proof.targets) != 1 || proof.targets[0] != (execution.GoCallTarget{Address: 0x1234}) {
		t.Fatalf("targets = %+v", proof.targets)
	}
	if source.reads > 3*depth+2*calls {
		t.Fatalf("%d source reads for %d shared nodes and %d calls", source.reads, depth, calls)
	}
}

func TestGoTargetProvenanceRejectsDynamicLeaves(t *testing.T) {
	for _, op := range []ir.Opcode{ir.OpParam, ir.OpLabelParam, ir.OpLoad64, ir.OpAdd, ir.OpSignExtend, ir.OpCallC, ir.OpCastUnsigned} {
		p := &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpConst, Bits: uint8(strconv.IntSize), Imm: 0x1234},
			{Op: op, Bits: uint8(strconv.IntSize - 1), A: 0},
			{Op: ir.OpSelect, Bits: uint8(strconv.IntSize), A: 0, B: 0, C: 1},
		}}
		proof := goTargetProof{source: &irGoTargetSource{program: p}, pointerBits: uint8(strconv.IntSize)}
		if err := proof.add(2); !errors.Is(err, ErrInvalidFunction) {
			t.Errorf("op%d accepted: %v", op, err)
		}
	}
}

func TestGoTargetProvenanceRejectsInitializerCycles(t *testing.T) {
	// Assignment cycles are allowed only when they terminate at an initializer
	// declared earlier. A self-initializing Get must not prove an empty set.
	p := &ir.Program{
		Instructions: []ir.Instruction{{Op: ir.OpGet, Variable: 0}},
		Variables:    []ir.Variable{{Declaration: 0, Initial: []int{0}, Type: ir.Scalar(64)}},
	}
	e := &baselineEngine{
		recs: []bRec{{op: ir.OpGet, x: 0}},
		vars: []bVar{{decl: 0, parts: 1, initial: [2]uint32{0}}},
	}
	for _, source := range []goTargetSource{&irGoTargetSource{program: p}, &baselineGoTargetSource{engine: e}} {
		proof := goTargetProof{source: source, pointerBits: uint8(strconv.IntSize)}
		if err := proof.add(0); !errors.Is(err, ErrInvalidFunction) {
			t.Fatalf("%T accepted initializer cycle: %v", source, err)
		}
	}
}
