package compile_test

import (
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
)

// TestWasmStackifyEffects runs functions whose pure values are defined
// before stores, calls and loads and used after them, against irinterp:
// RegStackify may sink the pure definitions to their uses but must keep
// every access and call where it was. bump(q, v) stores v at q and
// returns v+1, so a load moved across its call, or a store moved across a
// load, would read another value.
func TestWasmStackifyEffects(t *testing.T) {
	b := n.NewBuilder()
	q, v := b.ParamNative(), b.ParamBits(64)
	b.Store64(q, v)
	b.Return(b.Add(v, b.ConstBits(64, 1)))
	bump := wasmFinish(t, b)
	var cases []wasmDiffCase
	for k, shape := range []func(b *n.Builder, p, x, y n.Value) n.Value{
		func(b *n.Builder, p, x, y n.Value) n.Value {
			// t before a store and a load of the stored word.
			t := b.Mul(x, b.ConstBits(64, 3))
			at := b.Add(p, b.ConstNative(8))
			b.Store64(at, b.Xor(y, b.ConstBits(64, 0x55)))
			return b.Sub(b.Load64(at), t)
		},
		func(b *n.Builder, p, x, y n.Value) n.Value {
			// t and a load before a call that stores to the loaded word.
			t := b.Add(b.ShiftLeft(x, 3), y)
			before := b.Load64(p)
			r := b.CallC(b.Symbol("bump"), p, b.Xor(x, y))
			return b.Xor(b.Sub(b.Load64(p), t), b.Add(before, r))
		},
		func(b *n.Builder, p, x, y n.Value) n.Value {
			// Interleaved: pure values, stores, a call and loads, each
			// used after the next effect.
			t1 := b.Mul(x, y)
			b.Store64(b.Add(p, b.ConstNative(16)), t1)
			t2 := b.Xor(x, b.ConstBits(64, 0xf0f0))
			r := b.CallC(b.Symbol("bump"), b.Add(p, b.ConstNative(16)), t2)
			t3 := b.Sub(y, x)
			l := b.Load64(b.Add(p, b.ConstNative(16)))
			b.Store64(b.Add(p, b.ConstNative(24)), b.Add(t3, l))
			return b.Add(b.Add(t1, t2), b.Add(b.Sub(r, t3), b.Load64(b.Add(p, b.ConstNative(24)))))
		},
		func(b *n.Builder, p, x, y n.Value) n.Value {
			// A division between a value and its use.
			t := b.Add(x, b.ConstBits(64, 7))
			d := b.Div(y, b.Or(x, b.ConstBits(64, 1)))
			b.Store64(p, d)
			return b.Sub(b.Add(d, b.Load64(p)), t)
		},
	} {
		b := n.NewBuilder()
		p, x, y := b.ParamNative(), b.ParamBits(64), b.ParamBits(64)
		b.Return(shape(b, p, x, y))
		cases = append(cases, wasmDiffCase{name: fmt.Sprintf("effects%d", k), program: wasmFinish(t, b), calls: wasmArgs(2, wasmXs...), memory: true})
	}
	wasmDiff(t, wasmDiffConfig{callees: []wasmFunc{{"bump", bump}}}, cases)
}
