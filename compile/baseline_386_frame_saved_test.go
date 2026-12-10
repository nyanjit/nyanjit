package compile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaseline386FramePushes checks, without running the code, that a 386
// frame's leaves and tail calls pop exactly what its entry pushes, that the
// pushes are the callee-saved registers the function saves (only those in a
// saved-set frame, all four in Go-managed code), and that the frame bytes
// add up: in leaves, under register pressure, around calls and tail calls,
// with the 64-bit expansions that borrow EBX, ESI and EDI, with several
// returns, and in frames large enough for stack probes.
func TestBaseline386FramePushes(t *testing.T) {
	plat := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}
	funcs := map[string]compile.Func{
		"foreign":  {ABI: abi.C, Context: compile.ContextForeign, Stack: plat},
		"external": {ABI: abi.C, Context: compile.ContextExternal, Stack: plat},
		"hardened": {ABI: abi.C, Context: compile.ContextForeign, Stack: plat, Harden: true},
		"managed":  {ABI: abi.C, Context: compile.ContextGoManaged, Stack: plat, AssumePointerFree: true},
		"go":       {ABI: abi.Go, Context: compile.ContextNative, Stack: plat, AssumePointerFree: true},
	}
	programs := map[string]func(b *nyanjit.Builder, tail bool){
		"leaf": func(b *nyanjit.Builder, _ bool) {
			b.Return(b.Add(b.ParamBits(32), b.ConstBits(32, 1)))
		},
		"pressure": func(b *nyanjit.Builder, _ bool) {
			p := []nyanjit.Value{b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)}
			var vs []nyanjit.Value
			for i := range 24 {
				vs = append(vs, b.Add(p[i%3], b.ConstBits(32, uint64(i*7+1))))
			}
			acc := vs[0]
			for _, v := range vs[1:] {
				acc = b.Mul(acc, v)
			}
			for _, v := range vs {
				acc = b.Xor(acc, v)
			}
			b.Return(acc)
		},
		"call": func(b *nyanjit.Builder, tail bool) {
			f, x := b.ParamNative(), b.ParamBits(64)
			y := b.Mul(x, b.ConstBits(64, 3))
			r := b.CallC(f, x, y)
			if tail {
				b.TailCallC(f, b.Add(r, y))
				return
			}
			b.Return(b.Xor(r, y))
		},
		"wide": func(b *nyanjit.Builder, _ bool) {
			x, y, s := b.ParamBits(64), b.ParamBits(64), b.ParamBits(64)
			q := b.Div(x, b.Or(y, b.ConstBits(64, 1)))
			r := b.RemSigned(x, b.Or(y, b.ConstBits(64, 3)))
			b.Return(b.Xor(b.ShiftLeftBy(q, s), b.ShiftRightBy(r, s)))
		},
		"returns": func(b *nyanjit.Builder, tail bool) {
			f, x := b.ParamNative(), b.ParamBits(64)
			y := b.CallC(f, x)
			other := b.NewLabel()
			b.Branch(b.Compare(y, ir.BranchLess, x), other)
			b.Return(b.Add(y, x))
			b.Bind(other)
			if tail {
				b.TailCallC(f, y)
				return
			}
			b.Return(b.Sub(y, x))
		},
		"large": func(b *nyanjit.Builder, _ bool) {
			f, x := b.ParamNative(), b.ParamBits(64)
			var vs []nyanjit.Value
			for i := range 1200 {
				vs = append(vs, b.Mul(x, b.ConstBits(64, uint64(2*i+3))))
			}
			acc := b.CallC(f, x)
			for _, v := range vs {
				acc = b.Add(acc, v)
			}
			b.Return(acc)
		},
	}
	checked, saved := 0, 0
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "386", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for fname, f := range funcs {
			for pname, build := range programs {
				for _, tail := range []bool{false, true} {
					if tail && f.Context != compile.ContextForeign && f.Context != compile.ContextExternal {
						continue
					}
					if f.Context == compile.ContextNative && (pname == "call" || pname == "returns" || pname == "large") {
						continue // outbound calls need an external boundary
					}
					b := nyanjit.NewBuilderFor(target, f)
					build(b, tail)
					u, err := b.Lower()
					if err != nil {
						t.Errorf("tier %d %s %s tail %t: %v", tier, fname, pname, tail, err)
						continue
					}
					n, err := compile.I386FramePushes(u)
					if err != nil {
						listing, _ := u.Listing()
						t.Errorf("tier %d %s %s tail %t: %v\n%s", tier, fname, pname, tail, err, listing)
					}
					checked += n
					if fname != "managed" && fname != "go" {
						saved += n
					}
				}
			}
		}
	}
	if checked < 100 || saved < 50 {
		t.Errorf("checked %d frame operations, %d of saved-set frames", checked, saved)
	}
}
