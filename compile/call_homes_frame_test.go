package compile_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// callLoopVars carries n Vars through a loop that makes one C call (or,
// with syscall, one system call) per iteration.
func callLoopVars(t *testing.T, n int, syscall bool) *ir.SealedProgram {
	b := builder.NewBuilder()
	must := func(v builder.Value, err error) builder.Value {
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	x := must(b.Param())
	vars := make([]builder.Var, n)
	for i := range vars {
		v, err := b.Var(must(b.Add(x, must(b.Const(uint64(i*977+3))))))
		if err != nil {
			t.Fatal(err)
		}
		vars[i] = v
	}
	k, _ := b.Var(x)
	loop, done := b.NewLabel(), b.NewLabel()
	b.Jump(loop)
	b.Bind(loop)
	zero, _ := b.IsZero(must(b.Get(k)))
	b.Branch(zero, done)
	var r builder.Value
	if syscall {
		r = must(b.Syscall(must(b.Const(39))))
	} else {
		r = must(b.CallC(must(b.ConstBits(builder.NativeBits, 0x123450)), must(b.Get(vars[n-1]))))
	}
	for i := range vars {
		b.Set(vars[i], must(b.Add(must(b.Xor(must(b.Get(vars[i])), r)), must(b.Get(vars[(i+1)%n])))))
	}
	b.Set(k, must(b.Sub(must(b.Get(k)), must(b.Const(1)))))
	b.Jump(loop)
	b.Bind(done)
	acc := must(b.Get(vars[0]))
	for i := 1; i < n; i++ {
		acc = must(b.Add(acc, must(b.Get(vars[i]))))
	}
	b.Return(acc)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestVarHomesAroundCallsFitSmallFrames checks that preserved Var homes
// around calls in loops never make a function need a larger stack budget:
// each program lowers with the smallest BytesAvailable that 785a6e4, which
// had no such homes, needed. A frame that the preserved homes' saves
// outgrow is lowered again without them.
func TestVarHomesAroundCallsFitSmallFrames(t *testing.T) {
	for _, c := range []struct {
		arch    string
		syscall bool
		vars    int
		bytes   int
	}{
		{"amd64", false, 4, 64},
		{"amd64", false, 6, 80},
		{"amd64", false, 12, 160},
		{"amd64", false, 16, 224},
		{"amd64", true, 4, 16},
		{"amd64", true, 6, 16},
		{"amd64", true, 12, 160},
		{"amd64", true, 16, 224},
		{"arm64", false, 4, 64},
		{"arm64", false, 6, 80},
		{"arm64", false, 12, 128},
		{"arm64", false, 16, 160},
		{"arm64", true, 4, 64},
		{"arm64", true, 6, 80},
		{"arm64", true, 12, 128},
		{"arm64", true, 16, 160},
		{"386", false, 4, 144},
		{"386", false, 6, 176},
		{"386", false, 12, 272},
		{"386", false, 16, 336},
		{"386", true, 4, 112},
		{"386", true, 6, 144},
		{"386", true, 12, 240},
		{"386", true, 16, 304},
		{"riscv64", false, 4, 64},
		{"riscv64", false, 6, 80},
		{"riscv64", false, 12, 208},
		{"riscv64", false, 16, 240},
		{"riscv64", true, 4, 48},
		{"riscv64", true, 6, 64},
		{"riscv64", true, 12, 192},
		{"riscv64", true, 16, 224},
		{"ppc64le", false, 4, 176},
		{"ppc64le", false, 6, 192},
		{"ppc64le", false, 12, 240},
		{"ppc64le", false, 16, 416},
		{"ppc64le", true, 4, 176},
		{"ppc64le", true, 6, 192},
		{"ppc64le", true, 12, 240},
		{"ppc64le", true, 16, 400},
		{"loong64", false, 4, 64},
		{"loong64", false, 6, 80},
		{"loong64", false, 12, 176},
		{"loong64", false, 16, 208},
		{"loong64", true, 4, 48},
		{"loong64", true, 6, 64},
		{"loong64", true, 12, 160},
		{"loong64", true, 16, 192},
	} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch})
		if err != nil {
			t.Fatal(err)
		}
		_, err = compile.Lower(target, callLoopVars(t, c.vars, c.syscall), compile.Func{ABI: abi.C, Context: compile.ContextExternal,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: c.bytes}})
		if err != nil {
			t.Errorf("%s, %d Vars, syscall %v, %d bytes: %v", c.arch, c.vars, c.syscall, c.bytes, err)
		}
	}
}
