package opt_test

import (
	"fmt"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
	"github.com/moriyoshi/nyanjit/opt"
)

type mapPass map[int]int
type slicePass []int
type chanPass chan int

func (mapPass) Run(*ir.SealedProgram) (*ir.Program, error)   { return nil, nil }
func (slicePass) Run(*ir.SealedProgram) (*ir.Program, error) { return nil, nil }
func (chanPass) Run(*ir.SealedProgram) (*ir.Program, error)  { return nil, nil }

func TestPipelineNilPasses(t *testing.T) {
	p, err := ir.Seal(simple())
	if err != nil {
		t.Fatal(err)
	}
	for _, pass := range []opt.Pass{nil, (*opt.SharedPredicates)(nil), mapPass(nil), slicePass(nil), passFunc(nil), chanPass(nil)} {
		t.Run(fmt.Sprintf("%T", pass), func(t *testing.T) {
			got, err := (opt.Pipeline{opt.SharedPredicates{}, pass}).Run(p)
			want := fmt.Sprintf("opt: pass 1 (%T): nil pass", pass)
			if got != nil || err == nil || err.Error() != want {
				t.Fatalf("got %p, %v; want nil, %q", got, err, want)
			}
		})
	}
	for _, pass := range []opt.Pass{&opt.SharedPredicates{}, mapPass{}, slicePass{}, passFunc(func(*ir.SealedProgram) (*ir.Program, error) { return nil, nil }), make(chanPass)} {
		got, err := (opt.Pipeline{pass}).Run(p)
		if got != p || err != nil {
			t.Fatalf("non-nil %T rejected: %p, %v", pass, got, err)
		}
	}
}
