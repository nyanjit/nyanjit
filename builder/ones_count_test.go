package builder

import (
	"errors"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

func TestOnesCountRecordsInputWidth(t *testing.T) {
	for _, width := range []uint8{8, 16, 32, 64} {
		b := NewBuilder()
		x, _ := b.ParamBits(width)
		n, err := b.OnesCount(x)
		if err != nil {
			t.Fatal(err)
		}
		if n.Type() != ir.Scalar(width) {
			t.Errorf("width %d: result type %+v", width, n.Type())
		}
		// A deferred constant is materialized first.
		c, err := b.OnesCount(b.mustConstBits(t, width, 0x5a))
		if err != nil {
			t.Fatal(err)
		}
		sum, _ := b.Add(n, c)
		if err := b.Return(sum); err != nil {
			t.Fatal(err)
		}
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		counts := 0
		for _, ins := range p.Instructions() {
			if ins.Op == ir.OpOnesCount {
				counts++
				if ins.Bits != width || p.Instructions()[ins.A].ValueType() != ir.Scalar(width) {
					t.Errorf("width %d: %+v", width, ins)
				}
			}
		}
		if counts != 2 {
			t.Errorf("width %d: %d OpOnesCount", width, counts)
		}
	}
}

// OnesCount accepts and rejects the operands LeadingZeros does.
func TestOnesCountRejectsWhatLeadingZerosRejects(t *testing.T) {
	b := NewBuilder()
	x, _ := b.ParamBits(32)
	y, _ := b.ParamBits(64)
	wide, err := b.Concat(y, y)
	if err != nil {
		t.Fatal(err)
	}
	vector, err := b.Splat(ir.Vec(4, 32), x)
	if err != nil {
		t.Fatal(err)
	}
	other := NewBuilder()
	foreign, _ := other.ParamBits(32)
	for name, v := range map[string]Value{"128-bit": wide, "vector": vector, "zero": {}, "foreign": foreign} {
		_, ones := b.OnesCount(v)
		_, leading := b.LeadingZeros(v)
		if !errors.Is(ones, ErrInvalidFunction) || !errors.Is(leading, ErrInvalidFunction) {
			t.Errorf("%s: OnesCount %v, LeadingZeros %v", name, ones, leading)
		}
	}
}

func (b *Builder) mustConstBits(t *testing.T, bits uint8, value uint64) Value {
	t.Helper()
	v, err := b.ConstBits(bits, value)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
