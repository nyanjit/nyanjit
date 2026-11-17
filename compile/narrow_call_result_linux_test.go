//go:build linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"reflect"
	"syscall"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

func narrowCallGoTarget(x uint32) uint64 { return uint64(x)*0x9e3779b97f4a7c15 ^ 0xffff0000ffff0000 }

func TestNarrowCallResult(t *testing.T) {
	const k1, k2 uint64 = 0x9e3779b97f4a7c15, 0xffff0000ffff0000
	total, wrong := 0, 0
	for _, mode := range []struct {
		op      ir.Opcode
		flavor  abi.Flavor
		context compile.Context
		name    string
	}{
		{ir.OpCallC, abi.C, compile.ContextForeign, "C"},
		{ir.OpCallC, abi.C, compile.ContextGoManaged, "managed-C"},
		{ir.OpCallGo, abi.Go, compile.ContextGoManaged, "Go"},
	} {
		callOp, flavor, context := mode.op, mode.flavor, mode.context
		if context == compile.ContextGoManaged && !goregister.Supported() {
			t.Logf("%s calls unavailable on this target", mode.name)
			continue
		}
		addr := reflect.ValueOf(narrowCallGoTarget).Pointer()
		var closeCallee func()
		if callOp == ir.OpCallC {
			cb := ir.NewProgramBuilder()
			ce := cb.Entry()
			cx := cb.Param(ce, ir.Scalar(32))
			cx64 := cb.Append(ce, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: cx})
			a := cb.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: k1})
			b := cb.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: k2})
			m := cb.Append(ce, ir.Instruction{Op: ir.OpMul, Bits: 64, A: cx64, B: a})
			cb.Return(ce, cb.Append(ce, ir.Instruction{Op: ir.OpXor, Bits: 64, A: m, B: b}))
			callee, err := cb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			ctg, err := compile.NewTarget(compile.TargetSpec{})
			if err != nil {
				t.Fatal(err)
			}
			cu, err := compile.Lower(ctg, callee, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true})
			if err != nil {
				t.Fatal(err)
			}
			tpl, err := cu.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			addr, err = code.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			closeCallee = func() { code.Close() }
		}
		for _, bits := range []uint8{8, 16, 32} {
			for _, use := range []string{"cast", "narrow-op", "return", "label", "var", "live-call", "dead"} {
				pb := ir.NewProgramBuilder()
				e := pb.Entry()
				x := pb.Param(e, ir.Scalar(32))
				target := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(addr)})
				zero := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 0})
				v := -1
				if use == "var" {
					v = pb.Var(e, ir.Scalar(bits), zero)
				}
				call := pb.Append(e, ir.Instruction{Op: callOp, Bits: bits, Args: []int{target, x}})
				result := call
				switch use {
				case "dead":
					result = zero
				case "narrow-op":
					result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: bits, A: call, B: zero})
				case "label":
					next := pb.NewBlock(ir.Scalar(bits))
					pb.Jump(e, next, call)
					e = next
					result = pb.BlockParam(next, 0)
				case "var":
					pb.Append(e, ir.Instruction{Op: ir.OpSet, Bits: bits, Type: ir.Scalar(bits), Variable: v, A: call})
					result = pb.Append(e, ir.Instruction{Op: ir.OpGet, Bits: bits, Type: ir.Scalar(bits), Variable: v})
				case "live-call":
					second := pb.Append(e, ir.Instruction{Op: callOp, Bits: 64, Args: []int{target, x}})
					one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
					parity := pb.Append(e, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: second, B: one})
					wide := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call})
					result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: wide, B: parity})
				}
				if use != "return" && use != "live-call" {
					result = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result})
				}
				pb.Return(e, result)
				p, err := pb.Seal()
				if err != nil {
					t.Fatalf("%v %d %s seal: %v", callOp, bits, use, err)
				}
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					tierName := "optimized"
					if tier == compile.TierBaseline {
						tierName = "baseline"
					}
					tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(tg, p, compile.Func{ABI: flavor, Context: context, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true})
					if err != nil {
						t.Fatalf("%v %d %s tier %s lower: %v", callOp, bits, use, tierName, err)
					}
					tp, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					c, err := tp.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					for _, input := range []uint64{1, 0x1234, 0xdeadbeef} {
						want, err := irinterp.Run(p, []uint64{input}, &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return c.Args[0]*k1 ^ k2, nil }})
						if err != nil {
							t.Fatal(err)
						}
						got, err := c.Call(uintptr(input))
						if err != nil {
							t.Fatal(err)
						}
						total++
						if uint64(got) != want.Lo {
							wrong++
							t.Errorf("%v bits %d %s tier %s x %#x got %#x want %#x", callOp, bits, use, tierName, input, got, want.Lo)
						}
					}
					c.Close()
				}
			}
		}
		if closeCallee != nil {
			closeCallee()
		}
	}
	t.Logf("NARROW summary %d wrong / %d cases", wrong, total)
}

func TestNarrowSyscallResult(t *testing.T) {
	total, wrong := 0, 0
	for _, bits := range []uint8{8, 16, 32} {
		for _, use := range []string{"cast", "narrow-op", "return", "live-call"} {
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			number := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(syscall.SYS_CLOSE)})
			badFD := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: ^uint64(0)})
			zero := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 0})
			result := pb.Append(e, ir.Instruction{Op: ir.OpSyscall, Bits: bits, Args: []int{number, badFD}})
			switch use {
			case "narrow-op":
				result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: bits, A: result, B: zero})
			case "live-call":
				second := pb.Append(e, ir.Instruction{Op: ir.OpSyscall, Bits: 64, Args: []int{number, badFD}})
				one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
				parity := pb.Append(e, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: second, B: one})
				wide := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result})
				result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: wide, B: parity})
			}
			if use != "return" && use != "live-call" {
				result = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result})
			}
			pb.Return(e, result)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				name := "optimized"
				if tier == compile.TierBaseline {
					name = "baseline"
				}
				tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
				if err != nil {
					t.Errorf("bits %d %s %s lower: %v", bits, use, name, err)
					wrong++
					total++
					continue
				}
				tp, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				raw, err := tp.Bytes(nil)
				if err != nil {
					t.Fatal(err)
				}
				code, err := execution.NewCode(raw, execution.CodeOptions{ABI: abi.C}, nil)
				if err != nil {
					t.Fatal(err)
				}
				want, err := irinterp.Run(p, nil, &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return ^uint64(8), nil }})
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call()
				code.Close()
				total++
				if err != nil || uint64(got) != want.Lo {
					wrong++
					t.Errorf("bits %d %s %s got %#x want %#x: %v", bits, use, name, got, want.Lo, err)
				}
			}
		}
	}
	t.Logf("SYSCALL summary %d wrong / %d cases", wrong, total)
}

// Narrow and 64-bit system call results through label parameters, Vars, a
// dead result, six arguments (386 passes the sixth in EBP), a second system
// call in one arm of a branch, and a branch on the narrow result. 386 sign-
// extends a 64-bit result from EAX.
func TestNarrowSyscallShapes(t *testing.T) {
	total, wrong := 0, 0
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, use := range []string{"label", "var", "dead", "six", "branch", "cmp"} {
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			number := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(syscall.SYS_CLOSE)})
			badFD := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: ^uint64(0)})
			zero := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 0})
			variable := -1
			if use == "var" {
				variable = pb.Var(e, ir.Scalar(bits), zero)
			}
			args := []int{number, badFD}
			if use == "six" {
				z := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 0})
				args = []int{number, badFD, z, z, z, z, z}
			}
			result := pb.Append(e, ir.Instruction{Op: ir.OpSyscall, Bits: bits, Args: args})
			switch use {
			case "dead":
				result = zero
			case "label":
				next := pb.NewBlock(ir.Scalar(bits))
				pb.Jump(e, next, result)
				e = next
				result = pb.BlockParam(next, 0)
			case "var":
				pb.Append(e, ir.Instruction{Op: ir.OpSet, Bits: bits, Type: ir.Scalar(bits), Variable: variable, A: result})
				result = pb.Append(e, ir.Instruction{Op: ir.OpGet, Bits: bits, Type: ir.Scalar(bits), Variable: variable})
			case "branch":
				then, otherwise := pb.NewBlock(), pb.NewBlock()
				join := pb.NewBlock(ir.Scalar(64))
				wide := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result})
				one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
				parity := pb.Append(e, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: wide, B: one})
				pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: parity}, then, nil, otherwise, nil)
				second := pb.Append(then, ir.Instruction{Op: ir.OpSyscall, Bits: 16, Args: []int{number, badFD}})
				secondWide := pb.Append(then, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: second})
				pb.Jump(then, join, pb.Append(then, ir.Instruction{Op: ir.OpXor, Bits: 64, A: wide, B: secondWide}))
				pb.Jump(otherwise, join, wide)
				e = join
				result = pb.BlockParam(join, 0)
			case "cmp":
				yes, no := pb.NewBlock(), pb.NewBlock()
				join := pb.NewBlock(ir.Scalar(bits))
				image := ^uint64(8) >> (64 - bits)
				pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: result, Immediate: int64(image)}, yes, nil, no, nil)
				pb.Jump(yes, join, pb.Append(yes, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 1}))
				pb.Jump(no, join, pb.Append(no, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 2}))
				e = join
				result = pb.BlockParam(join, 0)
			}
			if bits != 64 {
				result = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: result})
			} else {
				// Code.Call returns a uintptr, 32 bits on 386: fold the
				// high word into the low one.
				high := pb.Append(e, ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: result, Imm: 32})
				result = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: result, B: high})
			}
			pb.Return(e, result)
			p, err := pb.Seal()
			if err != nil {
				t.Fatalf("bits %d %s: %v", bits, use, err)
			}
			want, err := irinterp.Run(p, nil, &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return ^uint64(8), nil }})
			if err != nil {
				t.Fatal(err)
			}
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				name := "optimized"
				if tier == compile.TierBaseline {
					name = "baseline"
				}
				tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
				if err != nil {
					t.Errorf("bits %d %s %s lower: %v", bits, use, name, err)
					continue
				}
				tp, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				raw, err := tp.Bytes(nil)
				if err != nil {
					t.Fatal(err)
				}
				code, err := execution.NewCode(raw, execution.CodeOptions{ABI: abi.C}, nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call()
				code.Close()
				total++
				if err != nil || uint64(got) != uint64(uintptr(want.Lo)) {
					wrong++
					t.Errorf("bits %d %s %s got %#x want %#x: %v", bits, use, name, got, want.Lo, err)
				}
			}
		}
	}
	t.Logf("syscall shapes: %d wrong / %d cases", wrong, total)
}
