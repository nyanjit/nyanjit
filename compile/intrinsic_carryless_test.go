package compile_test

import (
	"errors"
	"reflect"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func TestCarrylessIntrinsicSource(t *testing.T) {
	build := func(generic bool) *ir.SealedProgram {
		b := n.NewBuilder()
		x, y := b.ParamNative(), b.ParamNative()
		a, c := b.VLoad(ir.Vec(6, 64), x), b.VLoad(ir.Vec(6, 64), y)
		var v n.Value
		if generic {
			v = b.Intrinsic(intrinsic.VCarrylessMul(1, 0), a, c)
		} else {
			v = b.CarrylessMul(a, c, 1, 0)
		}
		b.VStore(x, v)
		b.Return(b.ConstNative(0))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := build(true)
	want := build(false).Clone()
	if !reflect.DeepEqual(p.Clone(), want) {
		t.Fatal("generic and typed source differ")
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: tier, Vectors: compile.VectorsRequire("pclmulqdq")})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(target, p, compile.Func{}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(p.Clone(), want) {
			t.Fatal("lowering changed borrowed Args")
		}
		err = compile.ProgramSegments(p.Clone(), func(seg *ir.Segment) error {
			check := func(s *ir.Segment) error { return checkedStream(target, compile.Func{}, []ir.Segment{*s}, true) }
			if err := check(seg); err != nil {
				return err
			}
			for _, bad := range []ir.Instruction{
				{Op: op.OpVCarrylessMul, Type: ir.Vec(6, 64), Bits: 64, A: 2, B: 3},
				{Op: ir.OpIntrinsic, Type: ir.Vec(6, 64), Bits: 64, Args: []int{2, 3}, Imm: 1<<63 | 32},
				{Op: ir.OpIntrinsic, Type: ir.Vec(6, 64), Bits: 64, Args: []int{2, 4}, Imm: 32},
				{Op: ir.OpIntrinsic, Type: ir.Vec(6, 64), Bits: 64, Args: []int{2}, Imm: 32},
			} {
				seg.Code[4] = bad
				if err := check(seg); !errors.Is(err, compile.ErrInvalidFunction) {
					t.Fatalf("bad %v: %v", bad, err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A non-math intrinsic survives until vector legalization. Its Args must
// follow both promoted Vars and the label parameters added by threading.
func TestCarrylessIntrinsicAcrossBlocks(t *testing.T) {
	compile.WithSSAPipeline(t)
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: compile.TierOptimized, Vectors: compile.VectorsRequire("pclmulqdq")})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	addr := b.ParamNative()
	x := b.VLoad(ir.Vec(2, 64), addr)
	y := b.Var(x)
	next := b.NewLabel()
	b.Jump(next)
	b.Bind(next)
	b.Return(b.ExtractLane(b.CarrylessMul(x, b.Get(y), 0, 1), 0))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	before := p.Clone()
	if _, err = compile.Lower(target, p, compile.Func{}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, p.Clone()) {
		t.Fatal("rewrote borrowed operands")
	}
}
