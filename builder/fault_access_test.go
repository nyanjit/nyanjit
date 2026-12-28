package builder

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/ir"
)

// faultGen builds f(address, x): a guarded access that access writes, the
// continuation returning its value (or x) plus x+x, and a handler. inner
// puts the access in a later block than the entry's.
func faultGen(access func(b *Builder, c *e, address, x Value) Value, inner, readAddress bool) generator {
	return func(b *Builder) error {
		var c e
		address, x := c.v(b.ParamNative()), c.v(b.Param())
		y := c.v(b.Add(x, x))
		if inner {
			l := b.NewLabel()
			c.do(b.Jump(l))
			c.do(b.Bind(l))
		}
		h := b.NewLabel()
		v := access(b, &c, address, x)
		c.do(b.OnFault(h))
		if v.builder == nil {
			v = x
		} else if v.Type() != ir.Scalar(64) {
			v = c.v(b.CastUnsigned(v, 64))
		}
		c.do(b.Return(c.v(b.Add(v, y))))
		c.do(b.Bind(h))
		if readAddress {
			fault := c.v(b.FaultAddress())
			c.do(b.Return(c.v(b.Add(c.v(b.CastUnsigned(fault, 64)), y))))
		} else {
			c.do(b.Return(y))
		}
		return c.err
	}
}

func TestOnFaultBothModes(t *testing.T) {
	accesses := map[string]func(b *Builder, c *e, address, x Value) Value{
		"Load8":  func(b *Builder, c *e, a, x Value) Value { return c.v(b.Load8(a)) },
		"Load16": func(b *Builder, c *e, a, x Value) Value { return c.v(b.Load16(a)) },
		"Load32": func(b *Builder, c *e, a, x Value) Value { return c.v(b.Load32(a)) },
		"Load64": func(b *Builder, c *e, a, x Value) Value { return c.v(b.Load64(a)) },
		"Store8": func(b *Builder, c *e, a, x Value) Value {
			c.do(b.Store8(a, c.v(b.CastUnsigned(x, 8))))
			return Value{}
		},
		"Store16": func(b *Builder, c *e, a, x Value) Value {
			c.do(b.Store16(a, c.v(b.CastUnsigned(x, 16))))
			return Value{}
		},
		"Store32": func(b *Builder, c *e, a, x Value) Value {
			c.do(b.Store32(a, c.v(b.CastUnsigned(x, 32))))
			return Value{}
		},
		"Store64": func(b *Builder, c *e, a, x Value) Value {
			c.do(b.Store64(a, x))
			return Value{}
		},
		"VLoad": func(b *Builder, c *e, a, x Value) Value {
			return c.v(b.ExtractLane(c.v(b.VLoad(ir.Vec(2, 64), a)), 0))
		},
		"VStore": func(b *Builder, c *e, a, x Value) Value {
			c.do(b.VStore(a, c.v(b.Splat(ir.Vec(2, 64), x))))
			return Value{}
		},
	}
	for name, access := range accesses {
		for _, inner := range []bool{false, true} {
			for _, read := range []bool{false, true} {
				gen := faultGen(access, inner, read)
				if name == "VLoad" {
					// The continuation extracts the lane.
					gen = vloadGen(inner, read)
				}
				if !checkBothModes(t, name, gen) {
					continue
				}
				r := runRecording(gen)
				if r.callErr != nil {
					t.Errorf("%s: %v", name, r.callErr)
					continue
				}
				p := r.program.Clone()
				found := false
				for _, s := range p.Control.Steps {
					if s.IsLabel || s.Term != ir.TermAccess {
						continue
					}
					found = true
					if s.To == s.Other || len(s.OtherArgs) != 0 || len(s.Args) != 0 {
						t.Errorf("%s: access step %+v", name, s)
					}
				}
				if !found {
					t.Errorf("%s: no TermAccess step", name)
				}
			}
		}
	}
}

// vloadGen is faultGen for a guarded VLoad, whose lane the continuation
// extracts.
func vloadGen(inner, read bool) generator {
	return func(b *Builder) error {
		var c e
		address, x := c.v(b.ParamNative()), c.v(b.Param())
		y := c.v(b.Add(x, x))
		if inner {
			l := b.NewLabel()
			c.do(b.Jump(l))
			c.do(b.Bind(l))
		}
		h := b.NewLabel()
		v := c.v(b.VLoad(ir.Vec(2, 64), address))
		c.do(b.OnFault(h))
		c.do(b.Return(c.v(b.Add(c.v(b.ExtractLane(v, 1)), y))))
		c.do(b.Bind(h))
		if read {
			c.do(b.Return(c.v(b.CastUnsigned(c.v(b.FaultAddress()), 64))))
		} else {
			c.do(b.Return(y))
		}
		return c.err
	}
}

func TestOnFaultErrors(t *testing.T) {
	other := NewBuilder()
	foreign := other.NewLabel()
	for name, c := range map[string]struct {
		gen    generator
		atCall bool
	}{
		"not an access": {func(b *Builder) error {
			var c e
			x := c.v(b.Param())
			h := b.NewLabel()
			c.v(b.Add(x, x))
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.do(b.Return(x))
			return c.err
		}, true},
		"empty block": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			h, l := b.NewLabel(), b.NewLabel()
			c.do(b.Store64(a, x))
			c.do(b.Jump(l))
			c.do(b.Bind(l))
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.do(b.Return(x))
			return c.err
		}, true},
		"fence": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			h := b.NewLabel()
			c.v(b.AtomicLoad(a, 64))
			c.do(b.Fence())
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.do(b.Return(x))
			return c.err
		}, true},
		"pointer store": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			h := b.NewLabel()
			c.do(b.StorePointer(a, x))
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.do(b.Return(x))
			return c.err
		}, true},
		"foreign label": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			c.v(b.Load64(a))
			c.do(b.OnFault(foreign))
			c.do(b.Return(x))
			return c.err
		}, true},
		"zero label": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			c.v(b.Load64(a))
			c.do(b.OnFault(Label{}))
			c.do(b.Return(x))
			return c.err
		}, true},
		"fault address not first": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			h := b.NewLabel()
			c.v(b.Load64(a))
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.v(b.Add(x, x))
			c.v(b.FaultAddress())
			c.do(b.Return(x))
			return c.err
		}, true},
		"value in the handler": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			h := b.NewLabel()
			v := c.v(b.Load64(a))
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.do(b.Return(v))
			return c.err
		}, false},
		"value in the handler, inner block": {func(b *Builder) error {
			var c e
			a, x := c.v(b.ParamNative()), c.v(b.Param())
			h, l := b.NewLabel(), b.NewLabel()
			c.do(b.Jump(l))
			c.do(b.Bind(l))
			v := c.v(b.Load64(a))
			c.do(b.OnFault(h))
			c.do(b.Return(x))
			c.do(b.Bind(h))
			c.do(b.Return(c.v(b.Add(v, x))))
			return c.err
		}, false},
		"fault address after a jump": {func(b *Builder) error {
			var c e
			x := c.v(b.Param())
			h := b.NewLabel()
			c.do(b.Jump(h))
			c.do(b.Bind(h))
			c.do(b.Return(c.v(b.CastUnsigned(c.v(b.FaultAddress()), 64))))
			_ = x
			return c.err
		}, false},
	} {
		want := runRecording(c.gen)
		got, _ := runSegments(c.gen)
		if c.atCall {
			if !errors.Is(want.callErr, ErrInvalidFunction) || !errors.Is(got.callErr, ErrInvalidFunction) {
				t.Errorf("%s: method errors %v and %v", name, want.callErr, got.callErr)
			}
			continue
		}
		if want.callErr != nil || got.callErr != nil {
			t.Errorf("%s: method errors %v and %v", name, want.callErr, got.callErr)
		}
		var v *ir.ValidationError
		if !errors.As(want.endErr, &v) || got.endErr == nil {
			t.Errorf("%s: Finish error %v, End error %v", name, want.endErr, got.endErr)
		}
	}
}

// TestOnFaultContinuationReusesExpression: a lazy expression materialized for
// the access is reused in the continuation, which the access block dominates,
// and materialized again in the handler, which it may not dominate.
func TestOnFaultContinuationReusesExpression(t *testing.T) {
	gen := func(b *Builder) error {
		var c e
		address, x := c.v(b.ParamNative()), c.v(b.Param())
		l := b.NewLabel()
		c.do(b.Jump(l))
		c.do(b.Bind(l))
		z := x.Add(x).Mul(x)
		h := b.NewLabel()
		c.do(b.Store64(address, z))
		c.do(b.OnFault(h))
		// A second guarded access: its continuation still sees z.
		c.do(b.Store64(address, z.Add(x)))
		c.do(b.OnFault(h))
		c.do(b.Return(z.Add(x)))
		c.do(b.Bind(h))
		c.do(b.Return(z.Add(x)))
		return c.err
	}
	if !checkBothModes(t, "reuse", gen) {
		return
	}
	r := runRecording(gen)
	if r.callErr != nil {
		t.Fatal(r.callErr)
	}
	muls := 0
	for _, in := range r.program.Instructions() {
		if in.Op == ir.OpMul {
			muls++
		}
	}
	if muls != 2 {
		t.Errorf("OpMul count %d, want 2 (access block and handler)", muls)
	}
}
