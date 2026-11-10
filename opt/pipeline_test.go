package opt_test

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
	"github.com/moriyoshi/nyanjit/opt"
)

type passFunc func(*ir.SealedProgram) (*ir.Program, error)

func (f passFunc) Run(p *ir.SealedProgram) (*ir.Program, error) { return f(p) }
func simple() *ir.Program {
	return &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Imm: 7}}, Result: 0}
}

func TestPipelineOwnershipAndValidation(t *testing.T) {
	input := simple()
	original := input.Clone()
	sealed, err := ir.Seal(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, pl := range []opt.Pipeline{nil, {}, {passFunc(func(p *ir.SealedProgram) (*ir.Program, error) { return nil, nil })}} {
		got, err := pl.Run(sealed)
		if err != nil || got != sealed {
			t.Fatalf("unchanged sealed input: %p %v", got, err)
		}
	}
	got, err := (opt.Pipeline{}).Run(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Instructions[0].Imm = 99
	if got.Instructions()[0].Imm != 7 {
		t.Fatal("mutable input retained")
	}
	input = original.Clone()
	state := simple()
	calls := 0
	pl := opt.Pipeline{
		passFunc(func(p *ir.SealedProgram) (*ir.Program, error) { calls++; return state, nil }),
		passFunc(func(p *ir.SealedProgram) (*ir.Program, error) {
			calls++
			if p.Instructions()[0].Imm != 7 {
				t.Fatal("wrong intermediate")
			}
			return nil, nil
		}),
	}
	got, err = pl.Run(input)
	if err != nil || calls != 2 {
		t.Fatalf("ordered pipeline: calls=%d err=%v", calls, err)
	}
	state.Instructions[0].Imm = 88
	if got.Instructions()[0].Imm != 7 || !reflect.DeepEqual(input, original) {
		t.Fatal("pass state retained or caller input changed")
	}
	sentinel := errors.New("pass failed")
	for index, failure := range []passFunc{
		func(*ir.SealedProgram) (*ir.Program, error) { return &ir.Program{}, nil },
		func(*ir.SealedProgram) (*ir.Program, error) { return nil, sentinel },
	} {
		_, err := (opt.Pipeline{opt.SharedPredicates{}, failure}).Run(sealed)
		if err == nil || !strings.Contains(err.Error(), "pass 1 (opt_test.passFunc)") {
			t.Fatalf("unidentifiable error: %v", err)
		}
		var invalid *ir.ValidationError
		if index == 0 && !errors.As(err, &invalid) {
			t.Fatalf("lost validation error: %v", err)
		}
		if index == 1 && !errors.Is(err, sentinel) {
			t.Fatalf("lost pass error: %v", err)
		}
	}
	// Invalid and typed-nil sealed inputs are rejected without panicking.
	for _, in := range []ir.Input{nil, (*ir.Program)(nil), (*ir.SealedProgram)(nil), new(ir.SealedProgram)} {
		if _, err := (opt.Pipeline{}).Run(in); err == nil {
			t.Fatalf("accepted %T", in)
		}
	}
}

func TestPipelineConcurrent(t *testing.T) {
	source := predicateProgram(41, true, true)
	sealed, err := ir.Seal(source)
	if err != nil {
		t.Fatal(err)
	}
	original := sealed.Clone()
	pl := opt.Pipeline{opt.SharedPredicates{}}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 8 {
				p, err := pl.Run(sealed)
				if err != nil {
					t.Error(err)
					return
				}
				if p == sealed {
					t.Error("shared predicate not rewritten")
					return
				}
				c := p.Clone()
				c.Instructions[0].Imm = 123
			}
		})
	}
	wg.Wait()
	if !reflect.DeepEqual(original, sealed.Clone()) {
		t.Fatal("borrowed input changed")
	}
}
