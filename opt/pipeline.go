// Package opt runs optional IR-to-IR passes before compilation.
// The compiler runs none of them by default.
package opt

import (
	"fmt"
	"reflect"

	"github.com/moriyoshi/nyanjit/ir"
)

// Pass rewrites one program. p is validated and borrowed: a pass reads it
// through its accessors and Analysis. Run returns a new Program owned by the
// caller, or nil when p needs no change.
type Pass interface {
	Run(p *ir.SealedProgram) (*ir.Program, error)
}

// Pipeline applies passes in order.
type Pipeline []Pass

// Run validates in, applies each pass, and validates every pass's output
// before the next pass sees it. With no changes it returns in's sealed form
// unchanged. Mutable inputs and custom pass outputs are cloned before sealing.
// Built-in owned outputs are sealed directly; every result is independent of
// pass state. Nil passes, including typed nil pointers, maps, slices, funcs and
// channels held in a Pass interface, are rejected with their index and type.
func (pl Pipeline) Run(in ir.Input) (*ir.SealedProgram, error) {
	p, ok := in.(*ir.SealedProgram)
	if !ok {
		var source *ir.Program
		if in != nil {
			source = in.Clone()
		}
		var err error
		p, err = ir.SealOwned(source)
		if err != nil {
			return nil, err
		}
	} else if p.Analysis() == nil {
		// A zero SealedProgram has never passed validation.
		return ir.SealOwned(nil)
	}
	for i, pass := range pl {
		var out *ir.Program
		var err error
		switch value := pass.(type) {
		case SharedPredicates:
			out, err = value.Run(p)
		case *SharedPredicates:
			if value == nil {
				return nil, fmt.Errorf("opt: pass %d (%T): nil pass", i, pass)
			}
			out, err = value.Run(p)
		default:
			if nilPass(pass) {
				return nil, fmt.Errorf("opt: pass %d (%T): nil pass", i, pass)
			}
			out, err = pass.Run(p)
		}
		if err == nil && out != nil {
			switch pass.(type) {
			case SharedPredicates, *SharedPredicates:
				// This built-in returns owned storage and retains no state.
				p, err = ir.SealOwned(out)
			default:
				p, err = ir.Seal(out)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("opt: pass %d (%T): %w", i, pass, err)
		}
	}
	return p, nil
}

func nilPass(pass Pass) bool {
	value := reflect.ValueOf(pass)
	switch value.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return value.IsNil()
	}
	return false
}
