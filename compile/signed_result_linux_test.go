//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

var signedResultBuf [2]uint64

func signedWord(bits uint8) abi.Word { return abi.Word{Kind: abi.WordSigned, Bits: bits} }

func signedResultFunc(tier compile.Tier) compile.Func {
	return compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true}
}

func compileSignedResult(t *testing.T, p *ir.SealedProgram, tier compile.Tier) *execution.Code {
	t.Helper()
	code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, signedResultFunc(tier))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// TestSignedResultCaller: a JIT caller of a C function whose result word is
// a 32-bit WordSigned (a callee that leaves any upper half, since no psABI
// of arm64 or amd64 fixes it) reads the result as the zero-extended 32-bit
// value in every 64-bit use: an address addend, a 64-bit compare, a 64-bit
// store and an argument of another call. The callee returns a 64-bit
// pattern with garbage above bit 31.
func TestSignedResultCaller(t *testing.T) {
	requireForeign(t)
	const k1, k2 uint64 = 0x9e3779b97f4a7c15, 0xffff0000ffff0000
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		cb := ir.NewProgramBuilder()
		ce := cb.Entry()
		cx := cb.Param(ce, signedWord(32))
		cx64 := cb.Append(ce, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: cx})
		m := cb.Append(ce, ir.Instruction{Op: ir.OpMul, Bits: 64, A: cx64, B: cb.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: k1})})
		cb.Return(ce, cb.Append(ce, ir.Instruction{Op: ir.OpXor, Bits: 64, A: m, B: cb.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: k2})}))
		callee, err := cb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		cc := compileSignedResult(t, callee, tier)
		ca, err := cc.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		// id returns its 64-bit argument.
		ib := ir.NewProgramBuilder()
		ie := ib.Entry()
		ib.Return(ie, ib.Param(ie, abi.Word{Bits: 64}))
		idp, err := ib.Seal()
		if err != nil {
			t.Fatal(err)
		}
		ic := compileSignedResult(t, idp, tier)
		ia, err := ic.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		for _, useVar := range []bool{false, true} {
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			x := pb.Param(e, signedWord(32))
			ptr := pb.Param(e, abi.Word{Bits: 64})
			buf := pb.Param(e, abi.Word{Bits: 64})
			target := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(ca)})
			idt := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(ia)})
			sig := &abi.Signature{Params: []abi.Word{signedWord(32)}, Results: []abi.Word{signedWord(32)}}
			call := pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: 32, Args: []int{target, x}, Signature: sig})
			if useVar {
				v := pb.Var(e, ir.Scalar(32), call)
				blk := pb.NewBlock()
				pb.Jump(e, blk)
				e = blk
				call = pb.Append(e, ir.Instruction{Op: ir.OpGet, Bits: 32, Type: ir.Scalar(32), Variable: v})
			}
			wide := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: call})
			sum := pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: ptr, B: wide})
			cmp := pb.Append(e, ir.Instruction{Op: ir.OpCompare, Bits: 64, A: wide, B: ptr, Imm: uint64(ir.BranchBelow)})
			cmp64 := pb.Append(e, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: cmp})
			pb.Append(e, ir.Instruction{Op: ir.OpStore64, Bits: 64, A: buf, B: wide})
			stored := pb.Append(e, ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: buf})
			again := pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{idt, wide}})
			r := pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: sum, B: cmp64})
			r = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: r, B: stored})
			r = pb.Append(e, ir.Instruction{Op: ir.OpXor, Bits: 64, A: r, B: again})
			pb.Return(e, r)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			code := compileSignedResult(t, p, tier)
			for _, xv := range []uint64{0, 1, 0x7fffffff, 0x80000000, 0xfffffffb, 0xdeadbeefffffff85, 0x1234567880000000} {
				for _, pv := range []uint64{0, 0x100000000, 0xffffffff80000000, 0xfffffffffffffff0} {
					signedResultBuf[0] = 0
					g := uint64(uint32(uint64(uint32(xv))*k1 ^ k2))
					wantCmp := uint64(0)
					if g < pv {
						wantCmp = 1
					}
					want := (pv + g) ^ wantCmp ^ g ^ g
					got, err := code.Call(execution.Words(xv, pv, uintptr(unsafe.Pointer(&signedResultBuf[0])))...)
					runtime.KeepAlive(&signedResultBuf)
					if err != nil || uint64(got) != want {
						t.Errorf("tier %v var %v f(%#x, %#x) = %#x, %v; want %#x", tier, useVar, xv, pv, uint64(got), err, want)
					}
				}
			}
			code.Close()
		}
		cc.Close()
		ic.Close()
	}
}

// TestSignedParameterUpperBits: a callee whose 32-bit WordSigned parameter
// goes through a Var to a 64-bit reader (or only to low-word readers) sees
// the value zero-extended however the caller left the upper bits, whether
// called through Code.Call or from a JIT caller that forwards its own
// parameter, which holds garbage above bit 31.
func TestSignedParameterUpperBits(t *testing.T) {
	requireForeign(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, shape := range []string{"wide", "wide-add", "wide-compare", "add", "compare", "slt-wide", "two-gets", "same-block", "same-block-add"} {
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			x := pb.Param(e, signedWord(32))
			y := pb.Param(e, signedWord(32))
			vx, vy := pb.Var(e, ir.Scalar(32), x), pb.Var(e, ir.Scalar(32), y)
			b := e
			if shape != "same-block" && shape != "same-block-add" {
				b = pb.NewBlock()
				pb.Jump(e, b)
			}
			get := func(v int) int {
				return pb.Append(b, ir.Instruction{Op: ir.OpGet, Bits: 32, Type: ir.Scalar(32), Variable: v})
			}
			gx, gy := get(vx), get(vy)
			var r int
			switch shape {
			case "wide":
				r = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gx})
			case "same-block":
				// Read in the entry block, where the Get is the parameter.
				wx := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gx})
				r = pb.Append(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: wx, B: pb.Append(b, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})})
			case "same-block-add":
				wx := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gx})
				wy := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gy})
				r = pb.Append(b, ir.Instruction{Op: ir.OpXor, Bits: 64, A: wx, B: wy})
			case "wide-add":
				wx := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gx})
				wy := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gy})
				r = pb.Append(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: wx, B: wy})
			case "wide-compare":
				wx := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gx})
				wy := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: gy})
				c := pb.Append(b, ir.Instruction{Op: ir.OpCompare, Bits: 64, A: wx, B: wy, Imm: uint64(ir.BranchBelow)})
				r = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: c})
			case "add":
				s := pb.Append(b, ir.Instruction{Op: ir.OpAdd, Bits: 32, A: gx, B: gy})
				r = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: s})
			case "compare":
				c := pb.Append(b, ir.Instruction{Op: ir.OpCompare, Bits: 32, A: gx, B: gy, Imm: uint64(ir.BranchLess)})
				r = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: c})
			case "slt-wide":
				sx := pb.Append(b, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: gx, Imm: 32})
				sy := pb.Append(b, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: gy, Imm: 32})
				c := pb.Append(b, ir.Instruction{Op: ir.OpCompare, Bits: 64, A: sx, B: sy, Imm: uint64(ir.BranchLess)})
				r = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: c})
			case "two-gets":
				// One Get read by a low-word reader, another by a wide one.
				s := pb.Append(b, ir.Instruction{Op: ir.OpAdd, Bits: 32, A: gx, B: gy})
				w := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: get(vy)})
				r = pb.Append(b, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: w, B: pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: s})})
			}
			pb.Return(b, r)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			code := compileSignedResult(t, p, tier)
			addr, err := code.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			// The JIT caller forwards its two garbage-upper parameters.
			qb := ir.NewProgramBuilder()
			qe := qb.Entry()
			qx, qy := qb.Param(qe, signedWord(32)), qb.Param(qe, signedWord(32))
			target := qb.Append(qe, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(addr)})
			sig := &abi.Signature{Params: []abi.Word{signedWord(32), signedWord(32)}, Results: []abi.Word{{Bits: 64}}}
			qb.Return(qe, qb.Append(qe, ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{target, qx, qy}, Signature: sig}))
			qp, err := qb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			caller := compileSignedResult(t, qp, tier)
			for _, xv := range []uint64{0, 1, 0x7fffffff, 0x80000000, 0xfffffffb, 0xdeadbeefffffff85, 0x1234567880000000, 0xffffffff00000001} {
				for _, yv := range []uint64{0, 5, 0x80000000, 0xffffffff, 0xcafebabe00000007, 0xffffffffffffff00} {
					x32, y32 := uint32(xv), uint32(yv)
					var want uint64
					switch shape {
					case "wide":
						want = uint64(x32)
					case "same-block":
						want = uint64(x32) + 1
					case "same-block-add":
						want = uint64(x32) ^ uint64(y32)
					case "wide-add":
						want = uint64(x32) + uint64(y32)
					case "wide-compare":
						if x32 < y32 {
							want = 1
						}
					case "add":
						want = uint64(x32 + y32)
					case "compare", "slt-wide":
						if int32(x32) < int32(y32) {
							want = 1
						}
					case "two-gets":
						want = uint64(y32) + uint64(x32+y32)
					}
					for name, c := range map[string]*execution.Code{"direct": code, "caller": caller} {
						got, err := c.Call(execution.Words(xv, yv)...)
						if err != nil || uint64(got) != want {
							t.Errorf("tier %v %s %s f(%#x, %#x) = %#x, %v; want %#x", tier, shape, name, xv, yv, uint64(got), err, want)
						}
					}
				}
			}
			caller.Close()
			code.Close()
		}
	}
}

// TestSignedResultRegister reads the raw result register of a C entry with
// a 32-bit WordSigned result through a call of 64 bits: riscv64, loong64
// and ppc64le callers rely on the callee's sign extension, arm64 and amd64
// leave the upper half unspecified (only the low word is checked there).
func TestSignedResultRegister(t *testing.T) {
	requireForeign(t)
	signExtends := map[string]bool{"riscv64": true, "loong64": true, "ppc64le": true}[runtime.GOARCH]
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, unsigned := range []bool{false, true} {
			cb := ir.NewProgramBuilder()
			ce := cb.Entry()
			x := cb.Param(ce, signedWord(32))
			one := cb.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 1})
			if unsigned {
				cb.Results(abi.Word{Bits: 32})
			} else {
				cb.Results(signedWord(32))
			}
			cb.Return(ce, cb.Append(ce, ir.Instruction{Op: ir.OpAdd, Bits: 32, A: x, B: one}))
			callee, err := cb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			cc := compileSignedResult(t, callee, tier)
			addr, err := cc.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			px := pb.Param(e, signedWord(32))
			target := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(addr)})
			pb.Return(e, pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{target, px}}))
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			caller := compileSignedResult(t, p, tier)
			for _, xv := range []uint64{0, 1, 0x7ffffffe, 0x7fffffff, 0x80000000, 0xfffffffa, 0xffffffff} {
				w := uint32(xv) + 1
				want := uint64(w)
				if (!unsigned || runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") && signExtends {
					want = uint64(int64(int32(w)))
				}
				got, err := caller.Call(execution.Words(xv)...)
				if err != nil {
					t.Fatal(err)
				}
				if signExtends && uint64(got) != want || !signExtends && uint32(got) != uint32(want) {
					t.Errorf("tier %v unsigned %v f(%#x) raw = %#x, want %#x", tier, unsigned, xv, uint64(got), want)
				}
			}
			caller.Close()
			cc.Close()
		}
	}
}
