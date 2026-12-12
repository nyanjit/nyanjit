package compile

import (
	"fmt"
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

// Every use is a record operand. Terminator arguments use a separate path.
func operandFan(blocks, repeat int, distinct bool) *baselineEngine {
	const width = 126
	n := width
	if distinct {
		n *= blocks
	}
	e := &baselineEngine{scopes: make([]bScope, 1), recs: make([]bRec, n), vblock: make([]uint32, n)}
	e.blocks = []bBlock{{reach: true, term: ir.TermJump, to: 1, end: uint32(n)}}
	e.alloc.rpo = []int32{0}
	for i := 1; i <= blocks; i++ {
		b := bBlock{reach: true, first: uint32(len(e.recs)), term: ir.TermJump, to: int32(i + 1)}
		offset := 0
		if distinct {
			offset = (i - 1) * width
		}
		for range repeat {
			for k := uint32(offset); k < uint32(offset+width); k += 3 {
				e.recs = append(e.recs, bRec{a: k, b: k + 1, c: k + 2})
				e.vblock = append(e.vblock, uint32(i))
			}
		}
		b.end = uint32(len(e.recs))
		if i == blocks {
			b.term = ir.TermReturn
			b.result = b.first
		}
		e.blocks = append(e.blocks, b)
		e.alloc.rpo = append(e.alloc.rpo, int32(i))
	}
	return e
}

func TestOperandFan(t *testing.T) {
	for _, distinct := range []bool{false, true} {
		for _, repeat := range []int{1, 4} {
			e := operandFan(20, repeat, distinct)
			if err := e.analyzeUses(); err != nil {
				t.Fatal(err)
			}
			if len(e.alloc.crossUses) != 20*126*repeat {
				t.Fatal(len(e.alloc.crossUses))
			}
			for i, v := range e.alloc.crossUses {
				block := i / (126 * repeat)
				id := i % 126
				if distinct {
					id += block * 126
				}
				if v != uint64(block+1)<<32|uint64(id) || e.alloc.cross[id] != uint32(id) {
					t.Fatalf("use %d = %x", i, v)
				}
			}
		}
	}
}

func BenchmarkOperandFan(b *testing.B) {
	for _, distinct := range []bool{true, false} {
		for _, repeat := range []int{1, 4} {
			b.Run(fmt.Sprintf("distinct%v-repeat%d", distinct, repeat), func(b *testing.B) {
				e := operandFan(20, repeat, distinct)
				for b.Loop() {
					if err := e.analyzeUses(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
