//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

var peepTiers = []compile.Tier{compile.TierOptimized, compile.TierBaseline}

// peepDiff compiles p at both tiers for the host and compares every input
// with the IR interpreter.
func peepDiff(t *testing.T, p *ir.SealedProgram, inputs [][]uint64) {
	t.Helper()
	for _, tier := range peepTiers {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
		if err != nil {
			t.Fatalf("tier %d: %v", tier, err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tpl.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range inputs {
			want, err := irinterp.Run(p, in, nil)
			if err != nil {
				t.Fatal(err)
			}
			args := make([]uintptr, len(in))
			for i, v := range in {
				args[i] = uintptr(v)
			}
			got, err := code.Call(args...)
			if err != nil || !want.Matches(uint64(got), 0) {
				listing, _ := u.Listing()
				t.Fatalf("tier %d input=%x got=%x want=%+v err=%v\n%s", tier, in, got, want, err, listing)
			}
		}
		code.Close()
	}
}

func peepWidths() []uint8 {
	if runtime.GOARCH == "386" {
		return []uint8{32}
	}
	return []uint8{32, 64}
}

func peepValues(w uint8, k int) [][]uint64 {
	full := ^uint64(0)
	if w < 64 {
		full = 1<<w - 1
	}
	bit := uint64(1) << k
	return [][]uint64{{bit}, {full &^ bit}, {0}, {full}, {0x5555555555555555 & full}, {0xaaaaaaaaaaaaaaaa & full}, {bit | 1<<(63&(k+7))&full}}
}

func TestPeepBitBranch(t *testing.T) {
	for _, w := range peepWidths() {
		for k := 0; k < int(w); k++ {
			for _, keep := range []bool{false, true} {
				for _, far := range []bool{false, true} {
					if far && k != 0 && k != int(w)-1 && k != 12 {
						continue
					}
					for _, neg := range []bool{false, true} {
						t.Run(fmt.Sprintf("w%d/k%d/keep=%v/far=%v/not=%v", w, k, keep, far, neg), func(t *testing.T) {
							b := n.NewBuilder()
							x := b.ParamBits(w)
							and := b.And(x, b.ConstBits(w, 1<<k))
							pred := b.IsZero(and)
							if neg {
								pred = pred.Not()
							}
							yes := b.NewLabel()
							b.Branch(pred, yes)
							v := b.Const(1)
							if keep {
								v = b.Add(v, b.CastUnsigned(and, 64))
							}
							if far {
								// More than 32 KiB of code between the branch and its target.
								acc := b.CastUnsigned(x, 64)
								for i := 0; i < 9500; i++ {
									acc = b.Add(acc, b.Literal(uint64(i+3)))
								}
								v = b.Add(v, b.And(acc, b.Const(0)))
							}
							b.Return(v)
							b.Bind(yes)
							b.Return(b.Const(2))
							p, err := b.Finish()
							if err != nil {
								t.Fatal(err)
							}
							peepDiff(t, p, peepValues(w, k))
						})
					}
				}
			}
		}
	}
}

// TestPeepBitBranchMasks covers masks that are not a single bit.
func TestPeepBitBranchMasks(t *testing.T) {
	for _, w := range peepWidths() {
		for _, mask := range []uint64{0, 3, 5, 0x8001, 0x30, 1<<w - 1&^1, 1<<(w-1) | 1} {
			for _, neg := range []bool{false, true} {
				b := n.NewBuilder()
				x := b.ParamBits(w)
				pred := b.IsZero(b.And(x, b.ConstBits(w, mask)))
				if neg {
					pred = pred.Not()
				}
				yes := b.NewLabel()
				b.Branch(pred, yes)
				b.Return(b.Const(1))
				b.Bind(yes)
				b.Return(b.Const(2))
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				peepDiff(t, p, [][]uint64{{0}, {1}, {2}, {mask}, {mask &^ 1}, {^uint64(0)}, {mask & 0x5555}})
			}
		}
	}
}

func TestPeepAdd0(t *testing.T) {
	type form struct {
		name string
		f    func(b *n.Builder, x, z n.Value) n.Value
	}
	forms := []form{
		{"add", func(b *n.Builder, x, z n.Value) n.Value { return b.Add(x, z) }},
		{"zadd", func(b *n.Builder, x, z n.Value) n.Value { return b.Add(z, x) }},
		{"sub", func(b *n.Builder, x, z n.Value) n.Value { return b.Sub(x, z) }},
		{"zsub", func(b *n.Builder, x, z n.Value) n.Value { return b.Sub(z, x) }},
		{"or", func(b *n.Builder, x, z n.Value) n.Value { return b.Or(x, z) }},
		{"xor", func(b *n.Builder, x, z n.Value) n.Value { return b.Xor(z, x) }},
	}
	for _, w := range []uint8{8, 16, 32, 64} {
		if w == 64 && runtime.GOARCH == "386" {
			continue
		}
		for _, f := range forms {
			for _, use := range []string{"ret", "zero", "var", "twice"} {
				t.Run(fmt.Sprintf("%d/%s/%s", w, f.name, use), func(t *testing.T) {
					b := n.NewBuilder()
					x := b.ParamBits(w)
					r := f.f(b, x, b.ConstBits(w, 0))
					switch use {
					case "ret":
						b.Return(b.CastUnsigned(r, 64))
					case "zero":
						yes := b.NewLabel()
						b.Branch(b.IsZero(r), yes)
						b.Return(b.CastUnsigned(b.Add(r, x), 64))
						b.Bind(yes)
						b.Return(b.Const(77))
					case "var":
						v := b.Var(r)
						b.Set(v, b.Add(b.Get(v), x))
						b.Return(b.CastUnsigned(b.Get(v), 64))
					case "twice":
						b.Return(b.CastUnsigned(b.Add(r, b.Add(r, x)), 64))
					}
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					full := ^uint64(0)
					if w < 64 {
						full = 1<<w - 1
					}
					peepDiff(t, p, [][]uint64{{0}, {1}, {full}, {1 << (w - 1)}, {full >> 1}, {0x55 & full}})
				})
			}
		}
	}
}

func peepBytes(v []byte) uintptr { return uintptr(unsafe.Pointer(&v[0])) }

// peepVector runs a vector program over a 16-byte input and a 16-byte
// output, with the interpreter's result on its own copy of the memory.
func TestPeepVectorZero(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("vectors")
	}
	in := []byte{0x80, 1, 0, 0xff, 5, 0, 0, 0, 0, 0, 0x80, 0, 0xff, 0xff, 0x7f, 0, 0, 0, 0, 0, 1, 2, 3, 4}
	for _, lane := range []uint8{8, 16, 32, 64} {
		lanes := uint16(128 / int(lane))
		t0 := ir.Vec(lanes, lane)
		build := func(name string, f func(b *n.Builder, x n.Value) n.Value) {
			t.Run(fmt.Sprintf("%s/%d", name, lane), func(t *testing.T) {
				b := n.NewBuilder()
				p := b.Param()
				x := b.VLoad(t0, p)
				b.VStore(b.Add(p, b.Const(16)), f(b, x))
				b.Return(b.Const(0))
				prog, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				for _, tier := range peepTiers {
					target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, prog, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
					if err != nil {
						t.Skipf("tier %d: %v", tier, err)
					}
					tpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := tpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					listing, _ := u.Listing()
					peepCheckVector(t, name, lane, in, listing, func() []byte {
						buf := append(append([]byte(nil), in[:16]...), make([]byte, 16)...)
						if _, err := code.Call(peepBytes(buf)); err != nil {
							t.Fatal(err)
						}
						return buf[16:]
					})
					code.Close()
				}
			})
		}
		for lane1 := uint16(0); lane1 < lanes; lane1++ {
			lane1 := lane1
			build(fmt.Sprintf("ins%d", lane1), func(b *n.Builder, x n.Value) n.Value { return b.InsertLane(x, lane1, b.ConstBits(lane, 0)) })
		}
		for lane1 := uint16(0); lane1 < lanes; lane1++ {
			lane1 := lane1
			build(fmt.Sprintf("insone%d", lane1), func(b *n.Builder, x n.Value) n.Value { return b.InsertLane(x, lane1, b.ConstBits(lane, 1)) })
		}
		for _, c := range []ir.BranchCondition{ir.BranchEqual, ir.BranchNotEqual, ir.BranchLess, ir.BranchLessEqual, ir.BranchGreater, ir.BranchGreaterEqual, ir.BranchBelow, ir.BranchBelowEqual, ir.BranchAbove, ir.BranchAboveEqual} {
			c := c
			build(fmt.Sprintf("cmp%d", c), func(b *n.Builder, x n.Value) n.Value {
				return b.MaskVector(t0, b.VCompare(x, c, b.ConstVector(t0, make([]byte, 16))))
			})
			build(fmt.Sprintf("cmpl%d", c), func(b *n.Builder, x n.Value) n.Value {
				return b.MaskVector(t0, b.VCompare(b.ConstVector(t0, make([]byte, 16)), c, x))
			})
		}
	}
}

// peepCheckVector compares run's output with the lane-wise oracle for name.
func peepCheckVector(t *testing.T, name string, lane uint8, in []byte, listing string, run func() []byte) {
	t.Helper()
	got := run()
	want := make([]byte, 16)
	copy(want, in[:16])
	size := int(lane) / 8
	laneVal := func(b []byte, i int) uint64 {
		var v uint64
		for j := size - 1; j >= 0; j-- {
			v = v<<8 | uint64(b[i*size+j])
		}
		return v
	}
	put := func(b []byte, i int, v uint64) {
		for j := 0; j < size; j++ {
			b[i*size+j] = byte(v >> (8 * j))
		}
	}
	var idx int
	var cond int
	if _, err := fmt.Sscanf(name, "insone%d", &idx); err == nil {
		put(want, idx, 1)
	} else if _, err := fmt.Sscanf(name, "ins%d", &idx); err == nil {
		put(want, idx, 0)
	} else {
		left := true
		if _, err := fmt.Sscanf(name, "cmp%d", &cond); err != nil {
			fmt.Sscanf(name, "cmpl%d", &cond)
			left = false
		}
		for i := 0; i < 16/size; i++ {
			a, z := laneVal(in, i), uint64(0)
			if !left {
				a, z = z, a
			}
			sa, sz := int64(a<<(64-lane))>>(64-lane), int64(z<<(64-lane))>>(64-lane)
			var ok bool
			switch ir.BranchCondition(cond) {
			case ir.BranchEqual:
				ok = a == z
			case ir.BranchNotEqual:
				ok = a != z
			case ir.BranchLess:
				ok = sa < sz
			case ir.BranchLessEqual:
				ok = sa <= sz
			case ir.BranchGreater:
				ok = sa > sz
			case ir.BranchGreaterEqual:
				ok = sa >= sz
			case ir.BranchBelow:
				ok = a < z
			case ir.BranchBelowEqual:
				ok = a <= z
			case ir.BranchAbove:
				ok = a > z
			case ir.BranchAboveEqual:
				ok = a >= z
			}
			v := uint64(0)
			if ok {
				v = ^uint64(0)
			}
			put(want, i, v)
		}
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s lane %d: got %x want %x\n%s", name, lane, got, want, listing)
		}
	}
}
