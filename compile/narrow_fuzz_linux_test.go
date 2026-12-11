//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"math/rand"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// narrowFuzzValues are the 64-bit register contents the programs run on:
// 32-bit boundaries, with garbage in the upper half.
var narrowFuzzValues = []uint64{
	0, 1, 2, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0x7fffffff, 0x80000000, 0x80000001, 0xffffffff,
	0x100000000, 0x100000001, 0xdeadbeef00000001, 0xdeadbeef80000000, 0xffffffff00000000, 0xffffffff7fffffff,
	0xffffffffffffffff, 0x1234567800000fff, 0x1234567800001000, 0x8000000000000000, 0x7fffffffffffffff,
}

var narrowFuzzConsts = []uint64{
	0, 1, 2, 0x7f, 0x80, 0xff, 0xfff, 0x1000, 0x7fff, 0x8000, 0xffff, 0x10000, 0x7fffffff, 0x80000000, 0xffffffff,
	0x100000000, 0x100000001, 0xffffffff80000000, 0xffffffffffffffff, 0x4000000, 0x40000000,
}

var narrowBufs [2][2]uint64

type narrowVal struct {
	id   int
	bits uint8
}

// narrowFuzzProgram builds a random program over the 64-bit parameters x and y.
func narrowFuzzProgram(seed int64) (*ir.SealedProgram, error) {
	rng := rand.New(rand.NewSource(seed))
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	cur := e
	add := func(ins ir.Instruction) int { return pb.Append(cur, ins) }
	pool := []narrowVal{{pb.Param(e, abi.Word{Bits: 64}), 64}, {pb.Param(e, abi.Word{Bits: 64}), 64}, {pb.Param(e, abi.Word{Bits: 32}), 32}, {pb.Param(e, abi.Word{Bits: 32}), 32}}
	ptr := pb.Param(e, abi.Word{Bits: 64})
	if rng.Intn(2) == 0 {
		// The program runs in a second block that reads two Vars, and
		// often the two 32-bit parameters through Vars as well.
		vx, vy := pb.Var(e, ir.Scalar(64), pool[0].id), pb.Var(e, ir.Scalar(64), pool[1].id)
		var narrow [2]int
		viaVars := rng.Intn(3) != 0
		if viaVars {
			narrow = [2]int{pb.Var(e, ir.Scalar(32), pool[2].id), pb.Var(e, ir.Scalar(32), pool[3].id)}
		}
		cur = pb.NewBlock()
		pb.Jump(e, cur)
		pool[0].id = add(ir.Instruction{Op: ir.OpGet, Bits: 64, Type: ir.Scalar(64), Variable: vx})
		pool[1].id = add(ir.Instruction{Op: ir.OpGet, Bits: 64, Type: ir.Scalar(64), Variable: vy})
		if viaVars {
			pool[2].id = add(ir.Instruction{Op: ir.OpGet, Bits: 32, Type: ir.Scalar(32), Variable: narrow[0]})
			pool[3].id = add(ir.Instruction{Op: ir.OpGet, Bits: 32, Type: ir.Scalar(32), Variable: narrow[1]})
		}
	}
	pick := func(bits uint8) narrowVal {
		var c []narrowVal
		for _, v := range pool {
			if v.bits == bits {
				c = append(c, v)
			}
		}
		if len(c) == 0 {
			return narrowVal{}
		}
		return c[rng.Intn(len(c))]
	}
	widths := []uint8{32, 32, 32, 64, 64, 16, 8}
	constant := func(bits uint8) narrowVal {
		v := narrowFuzzConsts[rng.Intn(len(narrowFuzzConsts))]
		if bits < 64 {
			v &= 1<<bits - 1
		}
		return narrowVal{add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: v}), bits}
	}
	of := func(bits uint8) narrowVal {
		if v := pick(bits); v.bits != 0 && rng.Intn(4) != 0 {
			return v
		}
		if rng.Intn(3) == 0 {
			return constant(bits)
		}
		src := pick(64)
		return narrowVal{add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: bits, A: src.id}), bits}
	}
	for steps := 2 + rng.Intn(5); steps > 0; steps-- {
		w := widths[rng.Intn(len(widths))]
		switch rng.Intn(10) {
		case 0:
			src := of(64)
			pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: w, A: src.id}), w})
		case 1:
			pool = append(pool, constant(w))
		case 2:
			if v := of(32); true {
				pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: v.id, Imm: 32}), 64})
			}
		case 3:
			if v := of(16); rng.Intn(2) == 0 {
				pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: v.id, Imm: 16}), 32})
			} else {
				v = of(8)
				pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: v.id, Imm: 8}), 32})
			}
		case 4, 5:
			ops := []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor}
			a, b := of(w), of(w)
			pool = append(pool, narrowVal{add(ir.Instruction{Op: ops[rng.Intn(len(ops))], Bits: w, A: a.id, B: b.id}), w})
		case 6:
			a := of(w)
			ops := []ir.Opcode{ir.OpShiftLeft, ir.OpShiftRight}
			pool = append(pool, narrowVal{add(ir.Instruction{Op: ops[rng.Intn(2)], Bits: w, A: a.id, Imm: uint64(rng.Intn(int(w)))}), w})
		case 8, 9:
			a, b := of(w), of(w)
			c := add(ir.Instruction{Op: ir.OpCompare, Bits: w, A: a.id, B: b.id, Imm: uint64(rng.Intn(10))})
			w2 := widths[rng.Intn(len(widths))]
			x, y := of(w2), of(w2)
			pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpSelect, Bits: w2, A: c, B: x.id, C: y.id}), w2})
		case 7:
			if rng.Intn(2) == 0 {
				// A 64-bit compare of two sign-extended 32-bit values.
				a, b := of(32), of(32)
				sa := add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: a.id, Imm: 32})
				sb := add(ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: b.id, Imm: 32})
				pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpCompare, Bits: 64, A: sa, B: sb, Imm: uint64(rng.Intn(10))}), 64})
				break
			}
			a, b := of(w), of(w)
			c := ir.BranchCondition(rng.Intn(10))
			pool = append(pool, narrowVal{add(ir.Instruction{Op: ir.OpCompare, Bits: w, A: a.id, B: b.id, Imm: uint64(c)}), w})
		}
	}
	// A terminator: a branch on a leaf (or a conjunction), or a return.
	k := func(v uint64) int { return add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	leaf := func() *ir.PredicateExpr {
		w := widths[rng.Intn(len(widths))]
		a := of(w)
		c := ir.BranchCondition(rng.Intn(10))
		if rng.Intn(3) == 0 {
			imm := int64(int32(narrowFuzzConsts[rng.Intn(len(narrowFuzzConsts))]))
			if c >= ir.BranchBelow || c <= ir.BranchNotEqual {
				imm = int64(uint64(imm) & (1<<min(w, 31) - 1))
			}
			return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: a.id, Immediate: imm}
		}
		b := of(w)
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: a.id, WithValue: true, Other: b.id}
	}
	if rng.Intn(4) == 0 {
		// Stores of narrow values, then the word they land in.
		ops := map[uint8]ir.Opcode{8: ir.OpStore8, 16: ir.OpStore16, 32: ir.OpStore32}
		for n := 1 + rng.Intn(3); n > 0; n-- {
			w := []uint8{8, 16, 32}[rng.Intn(3)]
			v := of(w)
			add(ir.Instruction{Op: ops[w], Bits: w, A: ptr, B: v.id})
		}
		pb.Return(cur, add(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: ptr}))
		return pb.Seal()
	}
	if rng.Intn(3) == 0 {
		v := pool[rng.Intn(len(pool))]
		r := v.id
		if v.bits != 64 {
			r = add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v.id})
		}
		pb.Return(cur, r)
		return pb.Seal()
	}
	pred := leaf()
	if rng.Intn(3) == 0 {
		kind := ir.PredicateAnd
		if rng.Intn(2) == 0 {
			kind = ir.PredicateOr
		}
		pred = &ir.PredicateExpr{Kind: kind, Left: pred, Right: leaf()}
	}
	t, f := pb.NewBlock(), pb.NewBlock()
	pb.Branch(cur, pred, t, nil, f, nil)
	pb.Return(t, pb.Append(t, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 11}))
	pb.Return(f, pb.Append(f, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 22}))
	_ = k
	return pb.Seal()
}

func TestNarrowFuzz(t *testing.T) {
	var from, to int64 = 0, 3000
	if s := envInt("NARROWFUZZ_FROM"); s >= 0 {
		from = s
	}
	if s := envInt("NARROWFUZZ_TO"); s >= 0 {
		to = s
	}
	built, bad := 0, 0
	for seed := from; seed < to; seed++ {
		p, err := narrowFuzzProgram(seed)
		if err != nil {
			continue
		}
		built++
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("seed %d tier %v: %v", seed, tier, err)
			}
			failed := false
			for _, x := range narrowFuzzValues {
				if failed {
					break
				}
				for _, y := range narrowFuzzValues {
					if failed {
						break
					}
					// Package-level: a stack buffer could move while the
					// interpreter holds its address as an integer.
					wantBuf, gotBuf := &narrowBufs[0], &narrowBufs[1]
					wantBuf[0], gotBuf[0] = 0x1122334455667788, 0x1122334455667788
					want, err := irinterp.Run(p, []uint64{x, y, y, x, uint64(uintptr(unsafe.Pointer(wantBuf)))}, nil)
					if err != nil {
						t.Fatalf("seed %d interp: %v", seed, err)
					}
					got, err := code.Call(execution.Words(x, y, y, x, uintptr(unsafe.Pointer(gotBuf)))...)
					runtime.KeepAlive(gotBuf)
					if err != nil || uint64(got) != want.Lo {
						bad++
						failed = true
						if bad < 40 {
							t.Errorf("seed %d tier %v f(%#x, %#x) = %#x, %v; want %#x", seed, tier, x, y, uint64(got), err, want.Lo)
						}
					}
				}
			}
			code.Close()
		}
	}
	t.Logf("%d programs built (%d seeds)", built, to-from)
}

func envInt(name string) int64 {
	var v int64 = -1
	if s := getenv(name); s != "" {
		fmt.Sscan(s, &v)
	}
	return v
}
