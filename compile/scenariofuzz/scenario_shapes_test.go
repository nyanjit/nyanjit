//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"math/rand"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

type scenarioEnv struct {
	targets [2]uint64
	widths  [2][]uint8
	floats  [2]abi.FloatPassing
	goCall  bool
}
type scenarioMeta struct {
	Shape                                                                                                             int
	Seed                                                                                                              int64
	Instructions, Vars, Calls, Loops, Scopes, InnerVars, LiveAcross, DuplicateArgs, MixedWidths, FloatArgs, StackArgs int
	Reach                                                                                                             map[string]int
}

func scenarioProgram(shape int, seed int64, size int, env scenarioEnv) (*ir.SealedProgram, scenarioMeta, error) {
	switch shape {
	case 17:
		return scenarioProgram17(seed, size, env)
	case 18:
		return scenarioProgram18(seed, size, env)
	case 19:
		return scenarioProgram19(seed, size, env)
	case 20:
		return scenarioProgram20(seed, size, env)
	case 21:
		return scenarioProgram21(seed, size, env)
	}
	meta := scenarioMeta{Shape: shape, Seed: seed, Loops: 1}
	rng := rand.New(rand.NewSource(seed))
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z, w, count := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	nv := 10 + int(seed%12)
	if shape == 6 {
		nv = 24 + int(seed%12)
	}
	if shape == 8 {
		nv = 28
	}
	if shape == 15 {
		nv = 12
	}
	if shape == 16 {
		nv = 7
	}
	vs := []n.Var{b.Var(x), b.Var(y), b.Var(z), b.Var(w), b.Var(count)}
	for i := 5; i < nv; i++ {
		vs = append(vs, b.Var(b.Add(x, b.ConstBits(32, uint64(i)))))
	}
	head, done := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(vs[4])), done)
	call := func(which int, values []n.Value) n.Value {
		argc := len(env.widths[which])
		args := make([]n.Value, argc)
		args[0] = ctx
		for i := 1; i < argc; i++ {
			args[i] = values[(i-1)%len(values)]
			if env.widths[which][i] != 32 {
				args[i] = b.CastUnsigned(args[i], env.widths[which][i])
				if shape == 7 && env.widths[which][i] == 64 {
					// Nonzero high halves make pair/stack corruption visible in the trace.
					args[i] = b.Add(args[i], b.ConstBits(64, 0x4000000000000000+(uint64(i)<<40)))
				}
			}
		}
		if shape == 7 && which == 1 && seed%3 == 0 && argc >= 4 {
			args[3] = args[1] // Both are 32-bit: the exact same value is passed twice.
			meta.DuplicateArgs++
		}
		for i, w := range env.widths[which] {
			if i > 0 && w != 32 {
				meta.MixedWidths++
			}
			if env.floats[which].Argument(i) {
				meta.FloatArgs++
			}
		}
		if uint8(unsafe.Sizeof(uintptr(0))) == 4 {
			meta.StackArgs += argc
		}
		target := b.Xor(ctx, b.ConstNative(uintptr(env.targets[0]^env.targets[which]^0x5555)))
		var out n.Value
		if env.goCall {
			out = b.CallGo(b.ConstNative(uintptr(env.targets[which])), args...)
		} else {
			out = b.CallCWithFloats(target, env.floats[which], args...)
		}
		meta.Calls++
		result := b.CastUnsigned(out, 32)
		if shape == 16 {
			// Keep every call-input snapshot needed past the shuffle, including
			// temporary Select results that would otherwise die at the call.
			for _, arg := range args[1:] {
				result = b.Xor(result, b.CastUnsigned(arg, 32))
			}
		}
		return result
	}
	if shape == 15 {
		b.Enter()
		meta.Scopes++
		inner := make([]n.Var, 20)
		for i := range inner {
			inner[i] = b.Var(b.Add(x, b.ConstBits(32, uint64(i+1))))
		}
		meta.InnerVars += len(inner)
		// Parent values must survive relocation into and out of two child regions.
		b.Set(inner[3], b.Add(b.Get(inner[3]), b.ConstBits(32, 101)))
		b.Enter()
		meta.Scopes++
		deep := make([]n.Var, 12)
		for i := range deep {
			deep[i] = b.Var(b.Xor(b.Get(inner[i%len(inner)]), b.ConstBits(32, uint64(i+77))))
		}
		meta.InnerVars += len(deep)
		b.Set(deep[0], b.Add(b.Get(deep[0]), b.Get(deep[seed%12])))
		got := call(0, []n.Value{b.Get(inner[0]), b.Get(deep[1]), b.Get(vs[4]), b.Get(vs[0]), b.Get(inner[3])})
		b.Set(inner[0], b.Add(got, b.Get(deep[0])))
		b.Set(vs[1], b.Add(b.Get(vs[1]), b.Get(deep[2])))
		promoted := b.Get(inner[0])
		b.Leave(promoted)
		edge := b.NewLabel()
		b.Jump(edge)
		b.Bind(edge)
		b.Set(vs[2], b.Xor(b.Get(vs[1]), promoted))
		b.Set(vs[3], b.Add(b.Get(vs[3]), b.Get(inner[1])))
		promoted2 := b.Get(inner[2])
		b.Leave(promoted2)
		edge2 := b.NewLabel()
		b.Jump(edge2)
		b.Bind(edge2)
		b.Set(vs[0], b.Add(b.Get(vs[0]), b.Xor(promoted2, b.Get(vs[1]))))
	} else {
		live := []n.Value{}
		if shape == 6 || shape == 16 {
			num := 24 + int(seed%17)
			if shape == 16 {
				num = 48 + int(seed%17)
			}
			for i := 0; i < num; i++ {
				v := b.Add(b.Mul(b.Get(vs[i%4]), b.ConstBits(32, uint64(3+i*2))), b.Xor(y, b.ConstBits(32, uint64(i*19+7))))
				live = append(live, v)
			}
			materialize := b.Get(vs[3])
			for _, v := range live {
				materialize = b.Xor(materialize, v)
			}
			b.Set(vs[3], materialize)
			meta.LiveAcross = len(live)
		}
		perm := rng.Perm(nv - 5)
		a, c := b.Get(vs[5+perm[0]]), b.Get(vs[5+perm[1]])
		q := b.Get(vs[4])
		values := []n.Value{b.Get(vs[0]), a, c, q, b.Select(q, b.ConstBits(32, 5), b.ConstBits(32, 1))}
		if shape == 16 {
			p := rng.Perm(len(live))
			values = make([]n.Value, len(env.widths[0])-1)
			for i := range values {
				values[i] = live[p[i]]
			}
		}
		got := call(0, values)
		edge := b.NewLabel()
		b.Jump(edge)
		b.Bind(edge)
		result := b.Add(got, b.Get(vs[1]))
		for _, v := range live {
			result = b.Xor(result, v)
		}
		if shape == 7 {
			b.Set(vs[5+perm[3]], result)
		} else {
			b.Set(vs[3], result)
		}
		if shape == 7 {
			got2 := call(1, []n.Value{b.Get(vs[3]), b.Get(vs[0]), b.Get(vs[2]), b.Get(vs[1]), b.Select(b.Get(vs[4]), b.ConstBits(32, 13), b.ConstBits(32, 17)), b.Get(vs[3]), b.Get(vs[0])})
			b.Set(vs[2], b.Add(b.Get(vs[2]), got2))
		}
		if shape == 8 {
			if size < 1 {
				size = 400
			}
			for i := 0; i < size; i++ {
				id := i % (nv - 1)
				if id >= 4 {
					id++
				}
				a := b.Get(vs[id])
				other := b.Get(vs[(id+1)%4])
				v := b.Add(b.Xor(b.Mul(a, b.ConstBits(32, uint64(i*2+3))), other), b.ConstBits(32, uint64(i+17)))
				b.Set(vs[id], v)
				if i%32 == 31 {
					r := call(i/32%2, []n.Value{b.Get(vs[0]), b.Get(vs[1]), b.Get(vs[2]), b.Get(vs[3]), b.Select(b.Get(vs[4]), b.ConstBits(32, 5), b.ConstBits(32, 1)), b.Get(vs[5]), b.Get(vs[6])})
					b.Set(vs[7], b.Xor(b.Get(vs[7]), r))
				}
			}
		}
	}
	for i, v := range vs {
		if i == 4 {
			b.Set(v, b.Sub(b.Get(v), b.ConstBits(32, 1)))
		} else {
			b.Set(v, b.Add(b.Get(v), b.ConstBits(32, uint64(i+1))))
		}
	}
	b.Jump(head)
	b.Bind(done)
	sum := b.Get(vs[0])
	for _, v := range vs[1:] {
		sum = b.Add(sum, b.Get(v))
	}
	b.Return(sum)
	p, err := b.Finish()
	if err != nil {
		return nil, meta, err
	}
	raw := p.Clone()
	meta.Instructions = len(raw.Instructions)
	meta.Vars = len(raw.Variables)
	return p, meta, nil
}
