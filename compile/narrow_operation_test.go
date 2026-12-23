package compile_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// narrowOperationProgram returns the zero extension of the low 32 bits of
// a 64-bit o of its two parameters. kind "other" also reads the 64-bit
// result: its high half times 3 is added. "constant" makes the second
// operand the constant 0xfffffffe00000003. "low" doubles the cast with a
// 32-bit add, a reader of only its low bits (markLowCasts).
func narrowOperationProgram(o ir.Opcode, kind string) *ir.Program {
	ops := []ir.Instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64}}
	if kind == "constant" {
		ops[1] = ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 0xfffffffe00000003}
	}
	ops = append(ops,
		ir.Instruction{Op: o, Bits: 64, A: 0, B: 1},
		ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: 2},
	)
	switch kind {
	case "low":
		ops = append(ops, ir.Instruction{Op: ir.OpAdd, Bits: 32, A: 3, B: 3}, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 4})
	case "other":
		ops = append(ops,
			ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 3},
			ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: 2, Imm: 32},
			ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 3},
			ir.Instruction{Op: ir.OpMul, Bits: 64, A: 5, B: 6},
			ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 4, B: 7},
		)
	default:
		ops = append(ops, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 3})
	}
	return &ir.Program{Instructions: ops, Result: len(ops) - 1}
}

// narrowOperationBuilt is narrowOperationProgram's form for operands the
// operation reads from outside its block, and for readers of the 64-bit
// result outside the records. kind "block" computes it in a block after
// the entry, from the entry's parameters. "var" runs a loop twice that
// replaces a Var with the zero extension of the low 32 bits of o of the
// Var and the second parameter, and returns the Var. "branch", "call",
// "later", "edge" and "result" also read the 64-bit result in the branch,
// as a call argument, in a later block, as an edge argument and as the
// result.
func narrowOperationBuilt(t testing.TB, o ir.Opcode, kind string) *ir.SealedProgram {
	t.Helper()
	if kind == "edge" {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		x, y := pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64})
		v := pb.Append(entry, ir.Instruction{Op: o, Bits: 64, A: x, B: y})
		c := pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: v})
		c = pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: c})
		label := pb.NewBlock(ir.Scalar(64))
		pb.Jump(entry, label, v)
		pb.Return(label, pb.Append(label, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: c, B: pb.BlockParam(label, 0)}))
		p, err := pb.Seal()
		if err != nil {
			t.Fatalf("%v %s: %v", o, kind, err)
		}
		return p
	}
	b := n.NewBuilder()
	x, y := b.ParamBits(64), b.ParamBits(64)
	apply := func(x, y n.Value) n.Value {
		switch o {
		case ir.OpAdd:
			return b.Add(x, y)
		case ir.OpSub:
			return b.Sub(x, y)
		case ir.OpMul:
			return b.Mul(x, y)
		case ir.OpAnd:
			return b.And(x, y)
		case ir.OpOr:
			return b.Or(x, y)
		}
		return b.Xor(x, y)
	}
	switch kind {
	case "block":
		next := b.NewLabel()
		b.Jump(next)
		b.Bind(next)
		b.Return(b.CastUnsigned(b.CastUnsigned(apply(x, y), 32), 64))
	case "var":
		v, k := b.Var(x), b.Var(b.ConstBits(64, 0))
		loop := b.NewLabel()
		b.Bind(loop)
		b.Set(v, b.CastUnsigned(b.CastUnsigned(apply(b.Get(v), y), 32), 64))
		b.Set(k, b.Add(b.Get(k), b.ConstBits(64, 1)))
		b.Branch(b.Compare(b.Get(k), ir.BranchBelow, b.ConstBits(64, 2)), loop)
		b.Return(b.Get(v))
	case "branch", "call", "later", "edge", "result":
		// The 64-bit result's other reader: the branch, a call argument,
		// a later block, or the result, with the cast stored. "edge",
		// in IR with a label parameter, passes it as an edge argument.
		var address n.Value
		if kind == "result" {
			address = b.ParamBits(64)
		}
		v := apply(x, y)
		c := b.CastUnsigned(b.CastUnsigned(v, 32), 64)
		switch kind {
		case "result":
			b.Store64(address, c)
			b.Return(v)
		case "branch":
			other := b.NewLabel()
			b.Branch(b.Compare(v, ir.BranchNotEqual, b.ConstBits(64, 0)), other)
			b.Return(c)
			b.Bind(other)
			b.Return(b.Add(c, b.ConstBits(64, 1)))
		case "call":
			b.Return(b.Add(c, b.CallC(b.ConstNative(0x1000), v)))
		default:
			next := b.NewLabel()
			b.Jump(next)
			b.Bind(next)
			b.Return(b.Add(c, v))
		}
	default:
		t.Fatalf("kind %q", kind)
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatalf("%v %s: %v", o, kind, err)
	}
	return p
}

var narrowOperations = []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor}

// On arm64 and amd64 the cast computes the operation in the 32-bit form,
// which zero-extends: no 64-bit form, no UBFM and no MOV of a 32-bit
// register to itself.
func TestNarrowOperationListing(t *testing.T) {
	skipForcedSSA(t)
	arm64 := map[ir.Opcode]string{ir.OpAdd: "add", ir.OpSub: "sub", ir.OpMul: "mul", ir.OpAnd: "and", ir.OpOr: "orr", ir.OpXor: "eor"}
	amd64 := map[ir.Opcode]string{ir.OpAdd: "(?:add|lea)", ir.OpSub: "sub", ir.OpMul: "imul", ir.OpAnd: "and", ir.OpOr: "or", ir.OpXor: "xor"}
	self := regexp.MustCompile(`mov (E[A-Z]+|R\d+D), (E[A-Z]+|R\d+D)\n`)
	for _, arch := range []string{"arm64", "amd64"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, o := range narrowOperations {
				t.Run(fmt.Sprintf("%s/%v/%v", arch, tier, o), func(t *testing.T) {
					l, err := lowerListing(narrowOperationProgram(o, ""), compile.TargetSpec{Architecture: arch, Tier: tier}, compile.Func{})
					if err != nil {
						t.Fatal(err)
					}
					var ok bool
					if arch == "arm64" {
						ok = regexp.MustCompile(arm64[o]+` W\d+, W\d+, W\d+`).MatchString(l) && !strings.Contains(l, arm64[o]+" X") && !strings.Contains(l, "ubfm")
					} else {
						m := self.FindStringSubmatch(l)
						ok = regexp.MustCompile(amd64[o]+` (E[A-Z]+|R\d+D), `).MatchString(l) && (m == nil || m[1] != m[2])
					}
					if !ok {
						t.Errorf("want only the 32-bit %v in\n%s", o, l)
					}
				})
				// Operands from another block and from a Var: the loop's
				// counter is 64-bit, so only the 32-bit form is required.
				for _, kind := range []string{"block", "var"} {
					t.Run(fmt.Sprintf("%s/%v/%v/%s", arch, tier, o, kind), func(t *testing.T) {
						l, err := lowerListing(narrowOperationBuilt(t, o, kind), compile.TargetSpec{Architecture: arch, Tier: tier}, compile.Func{})
						if err != nil {
							t.Fatal(err)
						}
						re := regexp.MustCompile(arm64[o] + ` W\d+, W\d+, W\d+`)
						if arch == "amd64" {
							re = regexp.MustCompile(amd64[o] + ` (E[A-Z]+|R\d+D), `)
						}
						if !re.MatchString(l) {
							t.Errorf("want the 32-bit %v in\n%s", o, l)
						}
					})
				}
			}
		}
	}
}

// A constant operand and hardening keep the cast on arm64, and another
// reader of the 64-bit result keeps it on arm64 and amd64: computing both
// forms would cost amd64 a copy of the first operand, and keep both
// operands live one record longer on arm64.
func TestNarrowOperationKept(t *testing.T) {
	skipForcedSSA(t)
	for _, kind := range []string{"constant", "other", "harden", "other/amd64", "branch", "call", "later", "edge", "result"} {
		t.Run(kind, func(t *testing.T) {
			arch, word := "arm64", regexp.MustCompile(`sub W\d+, W\d+, W\d+`)
			if kind == "other/amd64" {
				kind, arch, word = "other", "amd64", regexp.MustCompile(`sub (E[A-Z]+|R\d+D), `)
			}
			var p ir.Input = narrowOperationProgram(ir.OpSub, kind)
			switch kind {
			case "branch", "call", "later", "edge", "result":
				p = narrowOperationBuilt(t, ir.OpSub, kind)
			}
			f := compile.Func{Harden: kind == "harden"}
			if kind == "call" {
				f = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
			}
			l, err := lowerListing(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierOptimized}, f)
			if err != nil {
				t.Fatal(err)
			}
			if word.MatchString(l) {
				t.Errorf("unexpected 32-bit SUB in\n%s", l)
			}
		})
	}
}

// skipForcedSSA skips a listing test of the baseline engine's selection
// when NYANJIT_INTERNAL_OPTIMIZED=ssa lowers through the SSA pipeline,
// which selects its own forms.
func skipForcedSSA(t *testing.T) {
	if os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
		t.Skip("the SSA pipeline selects its own forms")
	}
}
