//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/ir"
)

// Each constant assignment leaves an earlier Get live in the same block.
// Reading the old snapshot in both a call and the result distinguishes it
// from re-reading the variable after its new value has reached the home.
func scenarioProgram20(seed int64, size int, env scenarioEnv) (*ir.SealedProgram, scenarioMeta, error) {
	meta := scenarioMeta{Shape: 20, Seed: seed, Loops: 1, Reach: map[string]int{}}
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z, w, count := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	value := b.Var(b.Xor(x, y))
	acc := b.Var(b.Add(z, w))
	left := b.Var(count)
	head, done := b.NewLabel(), b.NewLabel()
	branch, join := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(left)), done)
	b.Branch(b.IsZero(b.And(b.Get(value), b.ConstBits(32, 1))), branch)
	write := func(v n.Var, constant uint64, where string) n.Value {
		old := b.Get(v)
		b.Set(v, b.ConstBits(32, constant))
		meta.Reach["constant_var_sets_old_live_ir"]++
		meta.Reach[where]++
		got := scenarioCall2021(b, ctx, env, 0, []n.Value{old, b.Get(v), b.Get(acc), x, y})
		meta.Calls++
		// The old snapshot is still used after the recorder returns.
		return b.Xor(b.Add(old, got), b.Get(v))
	}
	b.Set(acc, b.Xor(b.Get(acc), write(value, 0x6ac10001+uint64(seed)*17, "constant_var_sets_branch_ir")))
	b.Jump(join)
	b.Bind(branch)
	b.Set(acc, b.Add(b.Get(acc), write(value, 0x32d20003+uint64(seed)*31, "constant_var_sets_branch_ir")))
	b.Jump(join)
	b.Bind(join)
	b.Enter()
	meta.Scopes++
	inner := b.Var(b.Xor(b.Get(value), z))
	meta.InnerVars++
	innerOld := b.Get(inner)
	b.Set(inner, b.ConstBits(32, 0x4ef30007+uint64(seed)*13))
	meta.Reach["constant_var_sets_old_live_ir"]++
	meta.Reach["constant_var_sets_nested_ir"]++
	parentOld := b.Get(value)
	b.Set(value, b.ConstBits(32, 0x51b40009+uint64(seed)*19))
	meta.Reach["constant_var_sets_old_live_ir"]++
	meta.Reach["constant_var_sets_nested_ir"]++
	got := scenarioCall2021(b, ctx, env, 1, []n.Value{innerOld, parentOld, b.Get(inner), b.Get(value), b.Get(acc)})
	meta.Calls++
	promoted := b.Xor(b.Add(innerOld, parentOld), b.Add(got, b.Get(inner)))
	b.Leave(promoted)
	b.Set(acc, b.Add(b.Get(acc), promoted))
	b.Set(left, b.Sub(b.Get(left), b.ConstBits(32, 1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Xor(b.Get(acc), b.Get(value)))
	meta.Reach["constant_var_sets_loop_ir"] = meta.Reach["constant_var_sets_old_live_ir"]
	return scenarioFinish2021(b, meta)
}

func scenarioCall2021(b *n.Builder, ctx n.Value, env scenarioEnv, which int, values []n.Value) n.Value {
	args := make([]n.Value, len(env.widths[which]))
	args[0] = ctx
	for i := 1; i < len(args); i++ {
		args[i] = values[(i-1)%len(values)]
		if env.widths[which][i] != 32 {
			args[i] = b.CastUnsigned(args[i], env.widths[which][i])
		}
	}
	var result n.Value
	if env.goCall {
		result = b.CallGo(b.ConstNative(uintptr(env.targets[which])), args...)
	} else {
		target := b.Xor(ctx, b.ConstNative(uintptr(env.targets[0]^env.targets[which]^0x5555)))
		result = b.CallCWithFloats(target, env.floats[which], args...)
	}
	return b.CastUnsigned(result, 32)
}

func scenarioFinish2021(b *n.Builder, meta scenarioMeta) (*ir.SealedProgram, scenarioMeta, error) {
	p, err := b.Finish()
	if err == nil {
		raw := p.Clone()
		meta.Instructions, meta.Vars = len(raw.Instructions), len(raw.Variables)
	}
	return p, meta, err
}
