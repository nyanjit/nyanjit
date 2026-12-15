//go:build linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"errors"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func narrowCallGoTarget(x uint32) uint64 { return uint64(x)*0x9e3779b97f4a7c15 ^ 0xffff0000ffff0000 }

func TestNarrowCallResult(t *testing.T) {
	requireForeign(t)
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
			cx := cb.Param(ce, abi.Word{Bits: 32})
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
			for _, use := range []string{"cast", "narrow-op", "narrow-add", "narrow-sub", "narrow-mul", "compare", "compare-signed", "compare-select", "cast-down", "branch-zero", "mixed-wide", "return", "label", "var", "live-call", "spill-call", "edge-other", "and", "or", "xor", "shift-left", "shift-right", "dead"} {
				pb := ir.NewProgramBuilder()
				e := pb.Entry()
				x := pb.Param(e, abi.Word{Bits: 32})
				target := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(addr)})
				zero := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 0})
				v := -1
				if use == "var" {
					v = pb.Var(e, ir.Scalar(bits), zero)
				}
				var pressure []int
				if use == "spill-call" {
					count := 24
					if context == compile.ContextGoManaged {
						count = 2
					}
					for j := 0; j < count; j++ {
						pressure = append(pressure, pb.Append(e, ir.Instruction{Op: callOp, Bits: 64, Args: []int{target, x}}))
					}
				}
				call := pb.Append(e, ir.Instruction{Op: callOp, Bits: bits, Args: []int{target, x}})
				result := call
				switch use {
				case "dead":
					result = zero
				case "narrow-op":
					result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: bits, A: call, B: zero})
				case "narrow-add":
					one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 1})
					result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: bits, A: call, B: one})
				case "narrow-sub", "narrow-mul":
					one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 3})
					op := ir.OpSub
					if use == "narrow-mul" {
						op = ir.OpMul
					}
					result = pb.Append(e, ir.Instruction{Op: op, Bits: bits, A: call, B: one})
				case "compare", "compare-signed", "compare-select":
					mask := uint64(1)<<bits - 1
					constant := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: (k1 ^ k2) & mask})
					condition := ir.BranchEqual
					if use == "compare-signed" {
						condition = ir.BranchLess
					}
					result = pb.Append(e, ir.Instruction{Op: ir.OpCompare, Bits: bits, A: call, B: constant, Imm: uint64(condition)})
					if use == "compare-select" {
						one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 1})
						result = pb.Append(e, ir.Instruction{Op: ir.OpSelect, Bits: bits, A: result, B: one, C: zero})
					}
				case "cast-down":
					if bits > 8 {
						result = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 8, A: call})
					}
				case "branch-zero":
					yes, no := pb.NewBlock(), pb.NewBlock()
					join := pb.NewBlock(ir.Scalar(bits))
					pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: call}, yes, nil, no, nil)
					one := pb.Append(yes, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 1})
					pb.Jump(yes, join, one)
					two := pb.Append(no, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 2})
					pb.Jump(no, join, two)
					e = join
					result = pb.BlockParam(join, 0)
				case "edge-other":
					yes, no := pb.NewBlock(ir.Scalar(bits)), pb.NewBlock(ir.Scalar(bits))
					join := pb.NewBlock(ir.Scalar(bits))
					pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, yes, []int{call}, no, []int{call})
					pb.Jump(yes, join, pb.BlockParam(yes, 0))
					pb.Jump(no, join, pb.BlockParam(no, 0))
					e = join
					result = pb.BlockParam(join, 0)
				case "and", "or", "xor", "shift-left", "shift-right":
					op := map[string]ir.Opcode{"and": ir.OpAnd, "or": ir.OpOr, "xor": ir.OpXor, "shift-left": ir.OpShiftLeft, "shift-right": ir.OpShiftRight}[use]
					testOp := ir.Instruction{Op: op, Bits: bits, A: call, B: call}
					if use == "shift-left" || use == "shift-right" {
						testOp.B, testOp.Imm = 0, 1
					}
					result = pb.Append(e, testOp)
				case "mixed-wide":
					one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 1})
					partial := pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: bits, A: call, B: one})
					wideCall := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call})
					widePartial := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: partial})
					result = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: wideCall, B: widePartial})
				case "label":
					next := pb.NewBlock(ir.Scalar(bits))
					pb.Jump(e, next, call)
					e = next
					result = pb.BlockParam(next, 0)
				case "var":
					pb.Append(e, ir.Instruction{Op: ir.OpSet, Bits: bits, Type: ir.Scalar(bits), Variable: v, A: call})
					result = pb.Append(e, ir.Instruction{Op: ir.OpGet, Bits: bits, Type: ir.Scalar(bits), Variable: v})
				case "spill-call":
					second := pb.Append(e, ir.Instruction{Op: callOp, Bits: 64, Args: []int{target, x}})
					result = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call})
					result = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: result, B: second})
					for _, v := range pressure {
						result = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: result, B: v})
					}
					// Raw Code.Call returns one native word on 386; fold the high
					// half down so a dirty upper half remains observable there.
					hi := pb.Append(e, ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: result, Imm: 32})
					result = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: result, B: hi})
					result = pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: result})

				case "live-call":
					second := pb.Append(e, ir.Instruction{Op: callOp, Bits: 64, Args: []int{target, x}})
					one := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
					parity := pb.Append(e, ir.Instruction{Op: ir.OpAnd, Bits: 64, A: second, B: one})
					wide := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call})
					result = pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: wide, B: parity})
				}
				if use != "return" && use != "live-call" && use != "spill-call" && use != "mixed-wide" {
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
					for _, input := range []uint64{1, 0x1234, 0xdeadbeef, 0x8cc30000} {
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
				// The Signature lets Code.Call zero-extend a 32-bit result,
				// which riscv64 and loong64 C entries return sign-extended.
				code, err := execution.NewCode(raw, execution.CodeOptions{ABI: abi.C, Signature: u.Report().Signature()}, nil)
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
				code, err := execution.NewCode(raw, execution.CodeOptions{ABI: abi.C, Signature: u.Report().Signature()}, nil)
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

// The close syscall returns a negative errno, so its high result bits are
// dirty. A narrow store must consume only the requested low bits.
func TestNarrowSyscallStoreOnly(t *testing.T) {
	total := 0
	for _, width := range []uint8{8, 16, 32} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			ptrBits := uint8(unsafe.Sizeof(uintptr(0)) * 8)
			ptr := pb.Param(e, abi.Word{Bits: ptrBits})
			nr := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(syscall.SYS_CLOSE)})
			fd := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: ^uint64(0)})
			x := pb.Append(e, ir.Instruction{Op: ir.OpSyscall, Bits: width, Args: []int{nr, fd}})
			store, load := ir.OpStore8, ir.OpLoad8
			if width == 16 {
				store, load = ir.OpStore16, ir.OpLoad16
			} else if width == 32 {
				store, load = ir.OpStore32, ir.OpLoad32
			}
			pb.Append(e, ir.Instruction{Op: store, Bits: width, A: ptr, B: x, Aligned: width != 8})
			v := pb.Append(e, ir.Instruction{Op: load, Bits: width, A: ptr, Aligned: width != 8})
			wide := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v})
			pb.Return(e, wide)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			tp, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := tp.Bytes(nil)
			if err != nil {
				t.Fatal(err)
			}
			c, err := execution.NewCode(raw, execution.CodeOptions{ABI: abi.C, Signature: nativeSignature(1)}, nil)
			if err != nil {
				t.Fatal(err)
			}
			memory := uint64(0xfeedface01234567)
			var pin runtime.Pinner
			pin.Pin(&memory)
			got, err := c.Call(uintptr(unsafe.Pointer(&memory)))
			pin.Unpin()
			c.Close()
			mask := uint64(1)<<width - 1
			want := ^uint64(8) & mask
			total++
			if err != nil || uint64(got) != want || memory != (uint64(0xfeedface01234567)&^mask)|want {
				t.Errorf("width=%d tier=%d got=%x memory=%x want=%x err=%v", width, tier, got, memory, want, err)
			}
		}
	}
	t.Logf("narrow syscall store-only: %d cases", total)
}

// A dirty 64-bit return with low word zero distinguishes W from X branches.
// The edge form also carries the value to the successor, requiring the
// normal zero-extended home even though the predicate itself is narrow.
func TestNarrowCallBranchHardeningAndEdges(t *testing.T) {
	requireForeign(t)
	cb := ir.NewProgramBuilder()
	ce := cb.Entry()
	v := cb.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1 << 32})
	cb.Return(ce, v)
	callee, err := cb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	tg, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(tg, callee, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		t.Fatal(err)
	}
	tp, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	c, err := tp.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	addr, err := c.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	total, refused := 0, 0
	for _, edge := range []bool{false, true} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, hard := range []bool{false, true} {
				pb := ir.NewProgramBuilder()
				e := pb.Entry()
				target := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(addr)})
				call := pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: 32, Args: []int{target}})
				yes, no := pb.NewBlock(), pb.NewBlock()
				var yargs, nargs []int
				if edge {
					yes = pb.NewBlock(ir.Scalar(32))
					no = pb.NewBlock(ir.Scalar(32))
					yargs = []int{call}
					nargs = []int{call}
				}
				pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: call}, yes, yargs, no, nargs)
				if edge {
					pb.Return(yes, pb.Append(yes, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: pb.BlockParam(yes, 0)}))
					pb.Return(no, pb.Append(no, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 2}))
				} else {
					pb.Return(yes, pb.Append(yes, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1}))
					pb.Return(no, pb.Append(no, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 2}))
				}
				p, err := pb.Seal()
				if err != nil {
					t.Fatal(err)
				}
				targetConfig, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				unit, err := compile.Lower(targetConfig, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, Harden: hard})
				if hard && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") {
					if !errors.Is(err, compile.ErrUnsupported) {
						t.Fatalf("expected unsupported hardening: %v", err)
					}
					refused++
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				template, err := unit.Template()
				if err != nil {
					t.Fatal(err)
				}
				code, err := template.Bind(nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call()
				code.Close()
				total++
				want := uintptr(1)
				if edge {
					want = 0
				}
				if err != nil || got != want {
					t.Errorf("edge=%v tier=%d hard=%v got=%x want=%x err=%v", edge, tier, hard, got, want, err)
				}
			}
		}
	}
	t.Logf("branch hardening and edge: %d cases, %d expected refusals", total, refused)
}
