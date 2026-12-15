//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package nyanjit_test

import (
	"errors"
	"fmt"
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
)

// tailPinCase is a loop over vars Vars that ends in a tail call of args
// arguments read from them in the order perm. A function with a tail call
// and no other call keeps its Vars in caller-saved registers too, among them
// the registers the call's arguments go to; with call set it also calls a
// C leaf in the loop and must keep them out.
type tailPinCase struct {
	vars int
	perm []int
	call bool
}

func (c tailPinCase) String() string {
	return fmt.Sprintf("vars%d/perm%v/call%t", c.vars, c.perm, c.call)
}

// buildTailPins builds f(n, fn) or, with a call, f(n, fn, callee): the loop runs n times over the Vars,
// then tail-calls fn with the Vars perm names.
func buildTailPins(b *nyanjit.Builder, c tailPinCase) {
	n, fn := b.ParamNative(), b.ParamNative()
	var callee nyanjit.Value
	if c.call {
		// Without the call the third parameter's register is free for a
		// Var: the arguments' registers then hold Vars.
		callee = b.ParamNative()
	}
	vs := make([]nyanjit.Var, c.vars)
	for i := range vs {
		vs[i] = b.Var(b.Add(b.Mul(n, b.ConstNative(uint64(2*i+3))), b.ConstNative(uint64(i+1))))
	}
	count := b.Var(n)
	head, done := b.NewLabel(), b.NewLabel()
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(count)), done)
	for i := range vs {
		t, u := b.Get(vs[(i+1)%c.vars]), b.Get(vs[i])
		b.Set(vs[i], b.Add(b.Xor(b.Mul(t, b.ConstNative(uint64(3+i))), u), b.ConstNative(uint64(i))))
	}
	if c.call {
		r := b.CastNative(b.CallC(callee, b.Get(vs[0]), b.Get(vs[c.vars-1])))
		b.Set(vs[1], b.Xor(b.Get(vs[1]), r))
	}
	b.Set(count, b.Sub(b.Get(count), b.ConstNative(1)))
	b.Jump(head)
	b.Bind(done)
	args := make([]nyanjit.Value, len(c.perm))
	for j, p := range c.perm {
		args[j] = b.Get(vs[p])
	}
	b.TailCallC(fn, args...)
}

// tailPinsWant is buildTailPins's loop in Go: the Vars at the tail call.
func tailPinsWant(c tailPinCase, n uint64, mask uint64, leaf func(a, b uint64) uint64) []uint64 {
	vs := make([]uint64, c.vars)
	for i := range vs {
		vs[i] = (n*uint64(2*i+3) + uint64(i+1)) & mask
	}
	for count := n; count != 0; count-- {
		for i := range vs {
			vs[i] = ((vs[(i+1)%c.vars]*uint64(3+i))&mask ^ vs[i]) + uint64(i)
			vs[i] &= mask
		}
		if c.call {
			vs[1] ^= leaf(vs[0], vs[c.vars-1])
		}
	}
	out := make([]uint64, len(c.perm))
	for j, p := range c.perm {
		out[j] = vs[p]
	}
	return out
}

// TestTailCallPinnedVars executes loops whose Vars outnumber the registers
// and whose tail call takes its arguments from them, permuted and repeated,
// so the argument moves overlap the registers the Vars live in. Both tiers,
// platform and no-use stacks, with and
// without an ordinary call in the loop (which must keep Vars out of
// caller-saved registers), against the same computation in Go.
func TestTailCallPinnedVars(t *testing.T) {
	requireForeign(t)

	mask := ^uint64(0) >> (64 - tailNativeBits)
	maxArgs := min(abi.MaxArgumentsFor(runtime.GOARCH), 8)
	if tailNativeBits == 32 {
		maxArgs = 3 // 386 passes as many words as the entry has
	}
	perms := [][]int{
		{0, 1}, {1, 0}, {3, 0, 2}, {2, 2, 1}, {1, 2, 3, 0, 4}, {4, 3, 2, 1, 0}, {0, 0, 0, 0, 0}, {5, 4, 3, 2, 1},
	}
	ran := 0
	leafFn := func(a, b uint64) uint64 {
		var t [14]uint64
		for i := range t {
			t[i] = (a*uint64(2*i+3) + b) & mask
		}
		acc := uint64(0)
		for i := range t {
			acc = (acc*31 + t[i]) & mask
		}
		return acc
	}
	// Every window of the Vars, forwards and backwards, so each register an
	// argument goes to is some argument's source in some case.
	for start := 0; start < 14; start++ {
		for _, n := range []int{3, 5, maxArgs} {
			if n > maxArgs {
				continue
			}
			fwd, rev := make([]int, n), make([]int, n)
			for j := range fwd {
				fwd[j], rev[n-1-j] = start+j, start+j
			}
			perms = append(perms, fwd, rev)
		}
	}
	// Permutations from a fixed generator, so some argument sources sit in
	// the registers other arguments go to.
	state := uint64(0x9e3779b97f4a7c15)
	for k := 0; k < 300; k++ {
		perm := make([]int, 2+k%(maxArgs-1))
		for j := range perm {
			state = state*6364136223846793005 + 1442695040888963407
			perm[j] = int(state>>33) % 14
		}
		perms = append(perms, perm)
	}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		callee, calleeAddress := lowerTail(t, target, tailLeaf, func(b *nyanjit.Builder) {
			// Many values live at once, so it uses the caller-saved registers.
			x, y := b.ParamNative(), b.ParamNative()
			var t [14]nyanjit.Value
			for i := range t {
				t[i] = b.Add(b.Mul(x, b.ConstNative(uint64(2*i+3))), y)
			}
			acc := b.ConstNative(0)
			for i := range t {
				acc = b.Add(b.Mul(acc, b.ConstNative(31)), t[i])
			}
			b.Return(b.CastUnsigned(acc, 64))
		})
		defer callee.Close()
		leaves := map[int]uintptr{}
		for na := 1; na <= maxArgs; na++ {
			code, address := lowerTail(t, target, tailLeaf, func(b *nyanjit.Builder) {
				acc := b.ConstNative(0)
				for j := 0; j < na; j++ {
					acc = b.Add(b.Mul(acc, b.ConstNative(31)), b.ParamNative())
				}
				b.Return(b.CastUnsigned(acc, 64))
			})
			defer code.Close()
			leaves[na] = address
		}
		contexts := []compile.Func{
			tailForeign,
			{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackNoUse}},
		}
		for ci, f := range contexts {
			for _, vars := range []int{6, 12, 30} {
				for _, perm := range perms {
					if len(perm) > maxArgs {
						continue
					}
					ok := true
					for _, p := range perm {
						ok = ok && p < vars
					}
					if !ok {
						continue
					}
					for _, call := range []bool{false, true} {
						if call && ci != 0 {
							continue // an outbound call needs the foreign context with a platform stack
						}
						if tailNativeBits == 32 && len(perm) > 2+btoi(call) {
							continue // 386 passes no more words than the entry has
						}
						c := tailPinCase{vars: vars, perm: perm, call: call}
						b := nyanjit.NewBuilderFor(target, f)
						buildTailPins(b, c)
						unit, err := b.Lower()
						if f.Stack.Practice != abi.StackPlatform {
							// A tail call needs the platform stack, whatever the Vars.
							if !errors.Is(err, compile.ErrStackRequired) {
								t.Errorf("tier %d ctx %d %v: got %v, want ErrStackRequired", tier, ci, c, err)
							}
							continue
						}
						if err != nil {
							t.Errorf("tier %d ctx %d %v: %v", tier, ci, c, err)
							continue
						}
						// The callee may change the floating-point status.
						if !unit.Report().FPStatusModified() {
							t.Errorf("tier %d ctx %d %v: FPStatusModified is false", tier, ci, c)
						}
						ran++
						code := bindTail(t, unit)
						for _, n := range []uint64{0, 1, 2, 5, 17} {
							var got uintptr
							var err error
							if call {
								got, err = code.Call(uintptr(n), leaves[len(perm)], calleeAddress)
							} else {
								got, err = code.Call(uintptr(n), leaves[len(perm)])
							}
							w := tailPinsWant(c, n, mask, leafFn)
							want := uint64(0)
							for _, x := range w {
								want = (want*31 + x) & mask
							}
							if err != nil || uint64(got)&mask != want {
								t.Errorf("tier %d ctx %d %v n=%d: got %#x, %v; want %#x", tier, ci, c, n, got, err, want)
							}
							if tier == compile.TierOptimized && ci == 0 && n == 5 {
								// The interpreter runs the same program with the leaves as hooks.
								if iv := tailPinsInterp(t, c, n, mask, leafFn); iv != want {
									t.Errorf("%v n=%d: interpreter %#x, want %#x", c, n, iv, want)
								}
							}
						}
						code.Close()
					}
				}
			}
		}
	}
	if ran == 0 {
		t.Error("no case ran")
	}
}

// tailPinsInterp runs buildTailPins's program in the interpreter, with the
// tail call's target and the loop's callee as hooks computing the leaves.
func tailPinsInterp(t *testing.T, c tailPinCase, n uint64, mask uint64, leaf func(a, b uint64) uint64) uint64 {
	t.Helper()
	b := nyanjit.NewBuilder()
	buildTailPins(b, c)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	const tailTarget, calleeTarget = 0x1000, 0x2000
	args := []uint64{n, tailTarget}
	if c.call {
		args = append(args, calleeTarget)
	}
	result, err := irinterp.Run(program, args, &irinterp.Options{Call: func(call irinterp.Call) (uint64, error) {
		switch call.Target {
		case calleeTarget:
			return leaf(call.Args[0]&mask, call.Args[1]&mask), nil
		case tailTarget:
			acc := uint64(0)
			for _, x := range call.Args {
				acc = (acc*31 + x) & mask
			}
			return acc, nil
		}
		t.Errorf("interpreter call to %#x", call.Target)
		return 0, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return result.Lo & mask
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
