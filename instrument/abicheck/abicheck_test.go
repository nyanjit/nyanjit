package abicheck_test

import (
	"errors"
	"math/bits"
	"runtime"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/abicheck"
	"github.com/moriyoshi/nyanjit/ir"
)

const pressureVars = 30

// pressure keeps pressureVars values live across a loop edge so allocation
// reaches the registers an entry must preserve. It returns
// 4*(pressureVars*x + pressureVars*(pressureVars-1)/2).
func pressure(t *testing.T) ir.Input {
	t.Helper()
	b := n.NewBuilder()
	x := b.Param()
	vars := make([]n.Var, pressureVars)
	for k := range vars {
		vars[k] = b.Var(b.Add(x, b.Const(uint64(k))))
	}
	loop, done := b.NewLabel(), b.NewLabel()
	b.Jump(loop)
	b.Bind(loop)
	values := make([]n.Value, pressureVars)
	for k := range vars {
		values[k] = b.Get(vars[k])
	}
	for k := range vars {
		b.Set(vars[k], b.Add(b.Mul(values[k], b.Const(3)), values[(k+1)%pressureVars]))
	}
	b.Jump(done)
	b.Bind(done)
	sum := b.Get(vars[0])
	for _, v := range vars[1:] {
		sum = b.Add(sum, b.Get(v))
	}
	b.Return(sum)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func lower(p ir.Input, fn compile.Func) (*execution.Template, error) {
	target, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		return nil, err
	}
	u, err := compile.Lower(target, p, fn)
	if err != nil {
		return nil, err
	}
	return u.Template()
}

func TestCheckPreservedPressure(t *testing.T) {
	p := pressure(t)
	want := uintptr(4 * (pressureVars*11 + pressureVars*(pressureVars-1)/2))
	cases := map[string]compile.Func{
		"native/workspace": {Context: compile.ContextNative, Stack: compile.StackPolicy{Practice: abi.StackNoUse}},
		"native/frame":     {Context: compile.ContextNative, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}},
		// Go-managed entries need a platform frame.
		"managed/frame": {Context: compile.ContextGoManaged, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true},
	}
	for flavorName, flavor := range map[string]abi.Flavor{"C": abi.C, "Go": abi.Go} {
		for name, fn := range cases {
			fn.ABI = flavor
			t.Run(flavorName+"/"+name, func(t *testing.T) {
				tmpl, err := lower(p, fn)
				if runtime.GOARCH == "386" && fn.Context == compile.ContextGoManaged && errors.Is(err, compile.ErrBackendLimit) {
					t.Skip("the managed frame exceeds the 386 stack limit:", err)
				}
				if err != nil {
					t.Fatal(err)
				}
				r := tmpl.Report()
				res, err := abicheck.CheckPreserved(tmpl, execution.Words(uint64(11))...)
				if fn.Context == compile.ContextGoManaged && !goregister.Supported() {
					if !errors.Is(err, abicheck.ErrUnsupported) {
						t.Fatalf("managed entry without goregister: got %v, want ErrUnsupported", err)
					}
					t.Skip("Go-managed entries need goregister")
				}
				if r.StackBytes()+r.CallStackBytes() > 240 && runtime.GOARCH == "386" {
					// A 386 NOSPLIT caller cannot host this frame.
					if !errors.Is(err, abicheck.ErrUnsupported) {
						t.Fatalf("%d-byte frame: got %v, want ErrUnsupported", r.StackBytes(), err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if res.Return != want || len(res.Clobbered) != 0 {
					t.Fatalf("got %d clobbering %v, want %d", res.Return, res.Clobbered, want)
				}
			})
		}
	}
}

func TestCheckPreservedRejects(t *testing.T) {
	tmpl, err := lower(pressure(t), compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackNoUse}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := abicheck.CheckPreserved(tmpl); !errors.Is(err, execution.ErrArity) {
		t.Fatalf("no arguments: got %v, want ErrArity", err)
	}
	if _, err := abicheck.CheckPreserved(nil); !errors.Is(err, abicheck.ErrUnsupported) {
		t.Fatalf("nil template: got %v, want ErrUnsupported", err)
	}
}

// TestCheckPreservedLabelHomes runs a loop that carries more values in
// label parameters than there are volatile registers, so that its label
// homes take preserved registers, and checks that the entry saves them.
func TestCheckPreservedLabelHomes(t *testing.T) {
	const k = 24
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	x := pb.Param(entry, abi.Word{Bits: 64})
	types := make([]ir.Type, k+1)
	for i := range types {
		types[i] = ir.Scalar(64)
	}
	head, body, exit := pb.NewBlock(types...), pb.NewBlock(types...), pb.NewBlock(ir.Scalar(64))
	initial := []int{x}
	for i := range k {
		initial = append(initial, pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(i + 1)}))
	}
	pb.Jump(entry, head, initial...)
	// The body lists the head's values rotated by one, as threading orders
	// parameters per label.
	args := []int{pb.BlockParam(head, 0)}
	for j := range k {
		args = append(args, pb.BlockParam(head, 1+(j+1)%k))
	}
	sum := pb.BlockParam(head, 1)
	for i := 2; i <= k; i++ {
		sum = pb.Append(head, ir.Instruction{Op: ir.OpXor, Bits: 64, A: sum, B: pb.BlockParam(head, i)})
	}
	pb.Branch(head, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: pb.BlockParam(head, 0)}, exit, []int{sum}, body, args)
	values := make([]int, k)
	for j := range k {
		values[(j+1)%k] = pb.BlockParam(body, 1+j)
	}
	one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
	next := []int{pb.Append(body, ir.Instruction{Op: ir.OpSub, Bits: 64, A: pb.BlockParam(body, 0), B: one})}
	for i := range k {
		next = append(next, pb.Append(body, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: values[i], B: values[(i+k-1)%k]}))
	}
	pb.Jump(body, head, next...)
	pb.Return(exit, pb.BlockParam(exit, 0))
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	const n = 9
	state := make([]uint64, k)
	for i := range state {
		state[i] = uint64(i + 1)
	}
	for range n {
		old := append([]uint64(nil), state...)
		for i := range state {
			state[i] = old[i] + old[(i+k-1)%k]
		}
	}
	var want uint64
	for _, v := range state {
		want ^= v
	}
	for flavorName, flavor := range map[string]abi.Flavor{"C": abi.C, "Go": abi.Go} {
		t.Run(flavorName, func(t *testing.T) {
			tmpl, err := lower(p, compile.Func{ABI: flavor, Context: compile.ContextNative, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			res, err := abicheck.CheckPreserved(tmpl, execution.Words(uint64(n))...)
			if errors.Is(err, abicheck.ErrUnsupported) {
				t.Skip(err)
			}
			if err != nil {
				t.Fatal(err)
			}
			// A 32-bit host returns the result's low word.
			got, expect := uint64(res.Return), want
			if bits.UintSize == 32 {
				expect = uint64(uint32(want))
			}
			if got != expect || len(res.Clobbered) != 0 {
				t.Fatalf("got %#x clobbering %v, want %#x", res.Return, res.Clobbered, want)
			}
		})
	}
}
