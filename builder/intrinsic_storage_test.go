package builder

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

func TestIntrinsicSegmentOperands(t *testing.T) {
	// The first fallthrough instruction flushes the staged branch. Its
	// operands must survive the next allocation in the new block.
	for _, deferred := range []bool{false, true} {
		gen := func(b *Builder) error {
			var c e
			x, y := c.v(b.Param()), c.v(b.Param())
			done := b.NewLabel()
			c.do(b.Branch(c.p(b.Compare(x, ir.BranchEqual, y)), done))
			arg := x
			if deferred {
				arg = x.FMul(y)
			}
			z := c.v(b.Intrinsic(intrinsic.FCopySign, arg, y))
			for range 96 {
				z = c.v(b.Intrinsic(intrinsic.FCopySign, y, z))
			}
			c.do(b.Return(z))
			c.do(b.Bind(done))
			c.do(b.Return(c.v(b.FAdd(x, y))))
			return c.err
		}
		if !checkBothModes(t, "staged intrinsic", gen) {
			t.Fatalf("deferred=%v", deferred)
		}
	}
}

func TestIntrinsicLeafScope(t *testing.T) {
	var c e
	b := NewBuilder()
	x := c.v(b.Param())
	c.do(b.Enter())
	inner := c.v(b.FMul(x, x))
	expr := inner.FAdd(x)
	c.do(b.Leave())
	if c.err != nil {
		t.Fatal(c.err)
	}
	for _, v := range []Value{inner, expr, {}, c.v(NewBuilder().Param())} {
		if _, err := b.FSub(v, x); !errors.Is(err, ErrInvalidFunction) {
			t.Fatalf("out-of-scope operand: %v", err)
		}
	}
	c.do(b.Return(x))
	if c.err != nil {
		t.Fatal(c.err)
	}
	if _, err := b.FAdd(x, x); !errors.Is(err, ErrInvalidFunction) {
		t.Fatalf("after return: %v", err)
	}
}

func TestIntrinsicSealedOperands(t *testing.T) {
	var c e
	b := NewBuilder()
	x, y := c.v(b.Param()), c.v(b.Param())
	c.do(b.Return(c.v(b.Intrinsic(intrinsic.FCopySign, x, y))))
	if c.err != nil {
		t.Fatal(c.err)
	}
	other := *b
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	q, err := other.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if &p.Instructions()[2].Args[0] == &q.Instructions()[2].Args[0] {
		t.Fatal("copied builder shared intrinsic operand storage")
	}
	before := p.Clone()
	for range 8 {
		result, _ := runSegments(func(b *Builder) error {
			var c e
			a, bv := c.v(b.Param()), c.v(b.Param())
			for range 2100 {
				a = c.v(b.Intrinsic(intrinsic.FCopySign, bv, a))
			}
			c.do(b.Return(a))
			return c.err
		})
		if result.callErr != nil || result.endErr != nil {
			t.Fatal(result.callErr, result.endErr)
		}
	}
	if diff := ProgramDifference(before, p.Clone()); diff != "" {
		t.Fatal(diff)
	}
}
