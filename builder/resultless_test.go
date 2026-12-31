package builder_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// resultlessBuild builds a function without a result, straight-line or
// with two returns, that stores through its parameter.
func resultlessBuild(t *testing.T, b *builder.Builder, control bool) {
	t.Helper()
	step := 0
	must := func(err error) {
		step++
		if err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
	}
	must(b.Results())
	p, err := b.ParamNative()
	must(err)
	x, err := b.Load64(p)
	must(err)
	if control {
		done := b.NewLabel()
		zero, err := b.IsZero(x)
		must(err)
		must(b.Branch(zero, done))
		one, err := b.Const(1)
		must(err)
		must(b.Store64(p, one))
		must(b.Return())
		must(b.Bind(done))
	}
	must(b.Store64(p, x))
	must(b.Return())
}

// TestBuilderResultless checks that Builder.Return takes no values after
// Results with no words, on a Builder and a segment Builder, and that the
// returns it records name no value.
func TestBuilderResultless(t *testing.T) {
	for _, control := range []bool{false, true} {
		b := builder.NewBuilder()
		resultlessBuild(t, b, control)
		p, err := b.Finish()
		if err != nil {
			t.Fatalf("control %v: Finish: %v", control, err)
		}
		if got := p.Signature().Results; got == nil || len(got) != 0 {
			t.Errorf("control %v: Results %v, want listed and empty", control, got)
		}
		returns := 0
		if c := p.Control(); c == nil {
			if p.Result() != -1 || len(p.ResultParts()) != 0 {
				t.Errorf("straight-line Result %d, ResultParts %v; want -1 and none", p.Result(), p.ResultParts())
			}
			returns++
		} else {
			for _, step := range c.Steps {
				if !step.IsLabel && step.Term == ir.TermReturn {
					returns++
					if step.Result != -1 || len(step.ResultParts) != 0 {
						t.Errorf("control return Result %d, ResultParts %v; want -1 and none", step.Result, step.ResultParts)
					}
				}
			}
		}
		if want := map[bool]int{false: 1, true: 2}[control]; returns != want {
			t.Errorf("control %v: %d returns, want %d", control, returns, want)
		}

		var steps []ir.ControlStep
		var first abi.Signature
		s := builder.NewSegmentBuilder(func(seg *ir.Segment) error {
			if len(steps) == 0 {
				first = seg.Signature.Clone()
			}
			steps = append(steps, seg.Step)
			return nil
		})
		resultlessBuild(t, s, control)
		if err := s.End(); err != nil {
			t.Fatalf("control %v: segment End: %v", control, err)
		}
		if first.Results == nil || len(first.Results) != 0 {
			t.Errorf("control %v: first segment Results %v, want listed and empty", control, first.Results)
		}
		if !slices.ContainsFunc(steps, func(step ir.ControlStep) bool { return step.Term == ir.TermReturn }) {
			t.Errorf("control %v: no return segment", control)
		}
		for _, step := range steps {
			if step.Term == ir.TermReturn && (step.Result != -1 || len(step.ResultParts) != 0) {
				t.Errorf("control %v: segment return Result %d, ResultParts %v; want -1 and none", control, step.Result, step.ResultParts)
			}
		}
	}
	// Zero values are a return only after Results with no words, and
	// a value is no return there.
	for _, c := range []struct {
		name    string
		results []abi.Word
		declare bool
		values  int
	}{
		{"Return() without Results", nil, false, 0},
		{"Return() after Results of a word", []abi.Word{{Bits: 64}}, true, 0},
		{"Return(x) after Results()", nil, true, 1},
	} {
		b := builder.NewBuilder()
		if c.declare {
			if err := b.Results(c.results...); err != nil {
				t.Fatal(err)
			}
		}
		p, err := b.Param()
		if err != nil {
			t.Fatal(err)
		}
		err = b.Return(slices.Repeat([]builder.Value{p}, c.values)...)
		if err == nil {
			_, err = b.Finish()
		}
		if !errors.Is(err, builder.ErrInvalidFunction) {
			t.Errorf("%s: %v, want ErrInvalidFunction", c.name, err)
		}
	}
}
