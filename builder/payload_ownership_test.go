package builder

import (
	"bytes"
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

func TestVectorPayloadOwnership(t *testing.T) {
	b := NewBuilder()
	must := func(v Value, err error) Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var v Value
	var expected [][]byte
	// Cross the inline prefix and two compact instruction blocks.
	for i := 0; i < 1100; i++ {
		n := []int{2, 4, 8, 16, 32, 64}[i%6]
		data := bytes.Repeat([]byte{byte(i)}, n)
		expected = append(expected, bytes.Clone(data))
		v = must(b.ConstVector(ir.Vec(uint16(n), 8), data))
		clear(data)
		lanes := make([]uint16, n)
		index := make([]byte, n)
		for j := range lanes {
			lanes[j] = uint16(n - 1 - j)
			index[j] = byte(lanes[j])
		}
		v = must(b.ShuffleLanes(v, v, lanes))
		clear(lanes)
		expected = append(expected, index)
	}
	if err := b.Return(must(b.ExtractLane(v, 0))); err != nil {
		t.Fatal(err)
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
	clone := p.Clone()
	for i, w := range expected {
		a, d := p.Instructions()[i].Data, q.Instructions()[i].Data
		clear(clone.Instructions[i].Data)
		if !bytes.Equal(a, w) || !bytes.Equal(d, w) || &a[0] == &d[0] || cap(a) != len(a) || cap(d) != len(d) {
			t.Fatalf("row %d: got %x (cap %d), copy %x (cap %d), want independent %x", i, a, cap(a), d, cap(d), w)
		}
	}
}
