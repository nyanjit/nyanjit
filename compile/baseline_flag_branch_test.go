package compile_test

import (
	"fmt"
	"regexp"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// flagBranchCase is a function of two parameters of width bits that
// branches on a predicate the flags of its arithmetic may decide.
type flagBranchCase struct {
	name string
	bits uint8
	// build returns the branch's predicate over parameters x and y.
	build func(b *n.Builder, x, y n.Value) n.Predicate
	// clobber computes and keeps values between the arithmetic and the
	// branch, so that the flags no longer decide the predicate: 1, an
	// integer compare, which becomes the flag source; 2, an XOR (which
	// sets amd64's flags) and a float compare (arm64's), which do not.
	clobber int
	// want and avoid are arm64 and amd64 listing patterns of the unclobbered
	// case outside Harden.
	want, avoid [2]string
}

func (c flagBranchCase) String() string {
	return fmt.Sprintf("%s/%d/clobber=%d", c.name, c.bits, c.clobber)
}

// program builds the case: yes returns 1 plus the clobber value, no 2.
func (c flagBranchCase) program(t *testing.T) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	x, y := b.ParamBits(c.bits), b.ParamBits(c.bits)
	p := c.build(b, x, y)
	keep := b.Const(0)
	switch c.clobber {
	case 1:
		keep = b.CastUnsigned(b.CompareValue(x, ir.BranchLess, y), 64)
	case 2:
		f := b.FCompare(b.FFromUnsigned(x, 64), ir.FloatLess, b.FFromUnsigned(y, 64))
		keep = b.Add(b.CastUnsigned(b.Xor(x, y), 64), b.CastUnsigned(f, 64))
	}
	yes := b.NewLabel()
	b.Branch(p, yes)
	b.Return(b.Add(keep, b.Const(2)))
	b.Bind(yes)
	b.Return(b.Add(keep, b.Const(1)))
	prog, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

// flagBranchCases are the shapes whose flags decide a branch: zero and
// sign tests of results and of their aliases, comparisons of an OpSub's
// operands, carries and overflows.
func flagBranchCases() []flagBranchCase {
	var cases []flagBranchCase
	for _, w := range []uint8{32, 64} {
		cases = append(cases,
			flagBranchCase{name: "sub-zero", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.IsZero(b.Sub(x, y))
			}, want: [2]string{`subs [XW]`, `sub [RE]\w+, [RE]\w+\n\s*\w+\s+je `}, avoid: [2]string{`cmp `, `cmp `}},
			flagBranchCase{name: "dec-nonzero", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.CompareImmediate(b.Sub(x, b.ConstBits(w, 1)), ir.BranchNotEqual, 0)
			}, want: [2]string{`subs [XW]\d+, [XW]\d+, #1`, `(dec|sub) [RE]\w+(, 1)?\n\s*\w+\s+j(ne|nz) `}, avoid: [2]string{`cmp `, `cmp |lea `}},
			flagBranchCase{name: "add-negative", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.IsNegative(b.Add(x, y))
			}, want: [2]string{`adds [XW]`, `js `}, avoid: [2]string{`cmp `, `cmp |lea `}},
			flagBranchCase{name: "add-imm-not-negative", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.IsNegative(b.Add(x, b.ConstBits(w, 7))).Not()
			}, want: [2]string{`adds [XW]\d+, [XW]\d+, #7`, `j(s|ns) `}, avoid: [2]string{`cmp `, `cmp |lea `}},
			flagBranchCase{name: "and-negative", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.IsNegative(b.And(x, y))
			}, want: [2]string{`ands [XW]`, `js `}, avoid: [2]string{`cmp `, `cmp `}},
			// arm64 encodes a 32-bit AND of 0xffffffff in the 64-bit form,
			// whose N is bit 63: its sign test compares.
			flagBranchCase{name: "and-ones-negative", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.IsNegative(b.And(b.Or(x, y), b.ConstBits(w, ^uint64(0)>>(64-w))))
			}},
			flagBranchCase{name: "alias-or", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				s := b.Add(x, y)
				return b.IsNegative(b.CastUnsigned(s, w)).Or(b.IsZero(s))
			}, want: [2]string{`adds [XW]`, `js `}, avoid: [2]string{`cmp `, `cmp `}},
			flagBranchCase{name: "sub-compare", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				d := b.Sub(x, y)
				return b.Compare(x, ir.BranchBelow, y).And(b.CompareImmediate(d, ir.BranchNotEqual, 0))
			}, want: [2]string{`subs [XW]`, `j(b|ae) `}, avoid: [2]string{`cmp `, `cmp `}},
			flagBranchCase{name: "sub-imm-below", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				d := b.Sub(x, b.ConstBits(w, 9))
				return b.CompareImmediate(x, ir.BranchBelow, 9).Or(b.IsZero(d))
			}, want: [2]string{`subs [XW]\d+, [XW]\d+, #9`, `sub [RE]\w+, 9\n\s*\w+\s+jb `}, avoid: [2]string{`cmp `, `cmp `}},
			// The SUB's flags are those of CMP x, 9, not CMP x, 8.
			flagBranchCase{name: "sub-imm-other", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				d := b.Sub(x, b.ConstBits(w, 9))
				return b.CompareImmediate(x, ir.BranchBelow, 8).Or(b.IsZero(d))
			}},
			flagBranchCase{name: "carry", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.Carry(b.Add(x, y))
			}, want: [2]string{`adds [XW]`, `jb `}, avoid: [2]string{`cmp `, `cmp |lea `}},
			flagBranchCase{name: "carry-imm", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.Carry(b.Add(x, b.ConstBits(w, 5)))
			}, want: [2]string{`adds [XW]\d+, [XW]\d+, #5`, `jb `}, avoid: [2]string{`cmp `, `cmp |lea `}},
			// arm64 encodes x + (-5) as SUB #5, with the same carry.
			flagBranchCase{name: "carry-negative-imm", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.Carry(b.Add(x, b.ConstBits(w, ^uint64(4)>>(64-w))))
			}},
			flagBranchCase{name: "overflow-add", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.Overflow(b.Add(x, y))
			}, want: [2]string{`adds [XW]`, `jo `}, avoid: [2]string{`cmp |eor `, `cmp |xor `}},
			flagBranchCase{name: "overflow-sub", bits: w, build: func(b *n.Builder, x, y n.Value) n.Predicate {
				return b.Overflow(b.Sub(x, y)).Not()
			}, want: [2]string{`subs [XW]`, `j(o|no) `}, avoid: [2]string{`cmp |eor `, `cmp |xor `}},
		)
	}
	// A zero-extended 32-bit result is never negative: the sign of the
	// 32-bit operation does not decide it.
	cases = append(cases, flagBranchCase{name: "zext-negative", bits: 32, build: func(b *n.Builder, x, y n.Value) n.Predicate {
		return b.IsNegative(b.CastUnsigned(b.Add(x, y), 64))
	}})
	// INC would not set the carry.
	cases = append(cases, flagBranchCase{name: "carry-one", bits: 64, build: func(b *n.Builder, x, y n.Value) n.Predicate {
		return b.Carry(b.Add(x, b.Const(1)))
	}, want: [2]string{`adds X\d+, X\d+, #1`, `add R\w+, 1\n\s*\w+\s+jb `}, avoid: [2]string{`cmp `, `cmp |inc `}})
	cases = append(cases, flagBranchCase{name: "overflow-mul", bits: 64, build: func(b *n.Builder, x, y n.Value) n.Predicate {
		return b.Overflow(b.Mul(x, y))
	}, want: [2]string{``, `imul R\w+, R\w+\n(\s*\w+\s+mov [^\n]*\n)*\s*\w+\s+jo `}, avoid: [2]string{``, `cmp |sar `}})
	// The overflow test's values used elsewhere are computed, and the
	// branch still reads the flags.
	cases = append(cases, flagBranchCase{name: "overflow-shared", bits: 64, build: func(b *n.Builder, x, y n.Value) n.Predicate {
		s := b.Add(x, y)
		o := b.Overflow(s)
		return o.And(b.IsZero(b.And(b.Xor(x, s), b.Const(1))))
	}})
	// A float compare (arm64) and an XOR (amd64) between the computed sum
	// and the branch leave flags that do not decide its overflow.
	cases = append(cases, flagBranchCase{name: "overflow-clobbered", bits: 64, build: func(b *n.Builder, x, y n.Value) n.Predicate {
		s := b.Add(x, y)
		f := b.FCompare(b.FFromUnsigned(x, 64), ir.FloatLess, b.FFromUnsigned(y, 64))
		return b.Overflow(s).Or(b.IsZero(b.Xor(s, b.CastUnsigned(f, 64))))
	}})
	var all []flagBranchCase
	for _, c := range cases {
		all = append(all, c)
		c.want, c.avoid = [2]string{}, [2]string{}
		for k := 1; k <= 2; k++ {
			c.clobber = k
			all = append(all, c)
		}
	}
	return all
}

// TestBaselineFlagBranchListing checks on arm64 and amd64 that the baseline
// tier branches on the flags of the arithmetic that decides a predicate,
// and that hardened code compares instead.
func TestBaselineFlagBranchListing(t *testing.T) {
	for _, c := range flagBranchCases() {
		p := c.program(t)
		for k, arch := range []string{"arm64", "amd64"} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
			if err != nil {
				t.Fatal(err)
			}
			for _, harden := range []bool{false, true} {
				u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Harden: harden})
				if err != nil {
					t.Fatalf("%v %s: %v", c, arch, err)
				}
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if harden {
					if c.want[k] != "" && !regexp.MustCompile(`cmp `).MatchString(l) {
						t.Errorf("%v %s Harden: no compare:\n%s", c, arch, l)
					}
					continue
				}
				if c.want[k] != "" && !regexp.MustCompile(c.want[k]).MatchString(l) {
					t.Errorf("%v %s: no %q:\n%s", c, arch, c.want[k], l)
				}
				if c.avoid[k] != "" && regexp.MustCompile(c.avoid[k]).MatchString(l) {
					t.Errorf("%v %s: has %q:\n%s", c, arch, c.avoid[k], l)
				}
			}
		}
	}
}

// overflowUseCase is a raw-IR overflow test, the branch's predicate, whose
// own value pick is also read elsewhere: the successor returns it, as a
// block argument (use 0) or by dominance (use 1), or a second leaf of the
// predicate compares it (use 2).
type overflowUseCase struct {
	name string
	bits uint8
	prog *ir.SealedProgram
}

// overflowUseCases are the overflow shapes markOverflowLeaves fuses, of
// OpMul (its high product and sign word), OpAdd and OpSub (their XORs and
// AND, and at 32 bits the sign extension), with each value used elsewhere.
func overflowUseCases() []overflowUseCase {
	var cases []overflowUseCase
	for _, shape := range []struct {
		name   string
		op     ir.Opcode
		bits   uint8
		values int
	}{{"mul", ir.OpMul, 64, 2}, {"add", ir.OpAdd, 64, 3}, {"sub", ir.OpSub, 64, 3}, {"add", ir.OpAdd, 32, 4}, {"sub", ir.OpSub, 32, 4}} {
		for pick := 0; pick < shape.values; pick++ {
			for use := 0; use < 3; use++ {
				for _, not := range []bool{false, true} {
					name := fmt.Sprintf("%s%d/value=%d/use=%d/not=%v", shape.name, shape.bits, pick, use, not)
					cases = append(cases, overflowUseCase{name, shape.bits, overflowUseProgram(shape.op, shape.bits, pick, use, not)})
				}
			}
		}
	}
	return cases
}

func overflowUseProgram(op ir.Opcode, w uint8, pick, use int, not bool) *ir.SealedProgram {
	r := newRawIR()
	pb := r.pb
	entry := pb.Entry()
	x, y := pb.Param(entry, abi.Word{Bits: w}), pb.Param(entry, abi.Word{Bits: w})
	s := r.op(entry, op, w, x, y)
	var values []int
	p := &ir.PredicateExpr{Kind: ir.PredicateCompare, HasAnchor: true, Anchor: s}
	switch op {
	case ir.OpMul:
		high := r.op(entry, ir.OpMulHighSigned, w, x, y)
		sign := pb.Append(entry, ir.Instruction{Op: ir.OpShiftRightArithmetic, Bits: w, A: s, Imm: 63})
		values = []int{high, sign}
		p.Condition, p.Value, p.WithValue, p.Other = ir.BranchNotEqual, high, true, sign
	default:
		first, second := r.op(entry, ir.OpXor, w, x, s), r.op(entry, ir.OpXor, w, y, s)
		if op == ir.OpSub {
			first, second = r.op(entry, ir.OpXor, w, x, y), r.op(entry, ir.OpXor, w, x, s)
		}
		both := r.op(entry, ir.OpAnd, w, first, second)
		values = []int{first, second, both}
		if w < 64 {
			both = pb.Append(entry, ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: both, Imm: uint64(w)})
			values = append(values, both)
		}
		p.Condition, p.Value = ir.BranchLess, both
	}
	v, vw := values[pick], w
	if pick == 3 {
		vw = 64
	}
	if not {
		p = &ir.PredicateExpr{Kind: ir.PredicateNot, Left: p}
	}
	if use == 2 {
		p = &ir.PredicateExpr{Kind: ir.PredicateOr, Left: p, Right: &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: v, Immediate: 5}}
	}
	wide := func(b ir.Block, v int) int {
		if vw == 64 {
			return v
		}
		return pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v})
	}
	var yes ir.Block
	var args []int
	switch use {
	case 0:
		yes, args = pb.NewBlock(ir.Scalar(vw)), []int{v}
		pb.Return(yes, wide(yes, pb.BlockParam(yes, 0)))
	case 1:
		yes = pb.NewBlock()
		pb.Return(yes, wide(yes, v))
	default:
		yes = pb.NewBlock()
		pb.Return(yes, r.constant(yes, 64, 1))
	}
	no := pb.NewBlock()
	pb.Branch(entry, p, yes, args, no, nil)
	pb.Return(no, r.constant(no, 64, 7))
	return r.seal()
}

// TestBaselineOverflowValueUses lowers overflowUseCases on arm64 and amd64
// at both tiers: a value the fused overflow test reads that is also used
// elsewhere keeps its code (it lost it, and lowering panicked, before
// 2026-11-29).
func TestBaselineOverflowValueUses(t *testing.T) {
	cases := overflowUseCases()
	for _, arch := range []string{"arm64", "amd64"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range cases {
				func() {
					defer func() {
						if r := recover(); r != nil {
							t.Errorf("%s %s %v: panic: %v", c.name, arch, tier, r)
						}
					}()
					if _, err := compile.Lower(target, c.prog, compile.Func{ABI: abi.C}); err != nil {
						t.Errorf("%s %s %v: %v", c.name, arch, tier, err)
					}
				}()
			}
		}
	}
}
