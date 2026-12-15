//go:build linux && arm64

package compile_test

import (
	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestARM64FMOVImmediateDifferential(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, width := range []uint8{32, 64} {
		for sign := 0; sign < 2; sign++ {
			for exponent := -3; exponent <= 4; exponent++ {
				for mantissa := 0; mantissa < 16; mantissa++ {
					value := math.Ldexp(float64(16+mantissa)/16, exponent)
					if sign != 0 {
						value = -value
					}
					var raw uint64
					var inputs []uint64
					if width == 32 {
						raw = uint64(math.Float32bits(float32(value)))
						inputs = []uint64{0, 0x3f800000, 0xbf800000}
					} else {
						raw = math.Float64bits(value)
						inputs = []uint64{0, 0x3ff0000000000000, 0xbff0000000000000}
					}
					for shape := 0; shape < 9; shape++ {
						b := n.NewBuilder()
						x, y := b.ParamBits(width), b.ParamBits(width)
						c := b.ConstBits(width, raw)
						switch shape {
						case 0:
							b.Return(b.FAdd(x, c))
						case 1:
							b.Return(b.FAdd(c, x))
						case 2:
							b.Return(b.FMul(x, c))
						case 3:
							b.Return(b.FMul(c, x))
						case 4:
							b.Return(b.FMA(c, x, y))
						case 5:
							b.Return(b.FMA(x, c, y))
						case 6:
							b.Return(b.FMA(x, y, c))
						case 7:
							b.Return(b.FCompare(c, ir.FloatLess, x))
						case 8:
							b.Return(b.FCompare(x, ir.FloatUnorderedLess, c))
						}
						p, e := b.Finish()
						if e != nil {
							t.Fatal(e)
						}
						u, e := compile.Lower(target, p, compile.Func{ABI: abi.C})
						if e != nil {
							t.Fatalf("width=%d raw=%x shape=%d: %v", width, raw, shape, e)
						}
						tpl, e := u.Template()
						if e != nil {
							t.Fatal(e)
						}
						code, e := tpl.Bind(nil)
						if e != nil {
							t.Fatal(e)
						}
						for _, v := range inputs {
							args := []uint64{v, inputs[1]}
							want, e := irinterp.Run(p, args, nil)
							if e != nil {
								t.Fatal(e)
							}
							got, e := code.Call(uintptr(args[0]), uintptr(args[1]))
							count++
							if e != nil || !want.Matches(uint64(got), 0) {
								code.Close()
								t.Fatalf("width=%d raw=%x shape=%d args=%x got=%x want=%+v err=%v", width, raw, shape, args, got, want, e)
							}
						}
						code.Close()
					}
				}
			}
		}
	}
	t.Logf("encodable constants=512, shapes=9, native executions=%d", count)
	if count != 512*9*3 {
		t.Fatalf("unexpected coverage %d", count)
	}
}

func TestARM64FMOVImmediateFloatPair(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has FMOV #imm8 float constants (TODO.md)
	for _, width := range []uint8{32, 64} {
		for _, and := range []bool{false, true} {
			b := n.NewBuilder()
			x, y := b.ParamBits(width), b.ParamBits(width)
			var one, half uint64
			var values []uint64
			if width == 32 {
				one = 0x3f800000
				half = 0x3f000000
				values = []uint64{0, half, one, 0xbf800000, 0x7fc00001}
			} else {
				one = 0x3ff0000000000000
				half = 0x3fe0000000000000
				values = []uint64{0, half, one, 0xbff0000000000000, 0x7ff8000000000001}
			}
			left := b.FComparePredicate(x, ir.FloatLess, b.ConstBits(width, one))
			right := b.FComparePredicate(y, ir.FloatGreater, b.ConstBits(width, half))
			pred := left.Or(right)
			if and {
				pred = left.And(right)
			}
			yes := b.NewLabel()
			b.Branch(pred, yes)
			b.Return(b.Const(0))
			b.Bind(yes)
			b.Return(b.Const(1))
			p, e := b.Finish()
			if e != nil {
				t.Fatal(e)
			}
			target, e := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
			if e != nil {
				t.Fatal(e)
			}
			u, e := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if e != nil {
				t.Fatal(e)
			}
			listing, e := u.Listing()
			if e != nil || !strings.Contains(listing, "fmov ") || !strings.Contains(listing, "#1") {
				t.Fatalf("missing immediate setup: %v\n%s", e, listing)
			}
			tpl, e := u.Template()
			if e != nil {
				t.Fatal(e)
			}
			code, e := tpl.Bind(nil)
			if e != nil {
				t.Fatal(e)
			}
			for _, a := range values {
				for _, c := range values {
					want, e := irinterp.Run(p, []uint64{a, c}, nil)
					if e != nil {
						t.Fatal(e)
					}
					got, e := code.Call(uintptr(a), uintptr(c))
					if e != nil || !want.Matches(uint64(got), 0) {
						code.Close()
						t.Fatalf("width=%d and=%v args=%x/%x got=%x want=%+v err=%v\n%s", width, and, a, c, got, want, e, listing)
					}
				}
			}
			code.Close()
		}
	}
}

func TestARM64FMOVImmediateReportedClobber(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has FMOV #imm8 float constants (TODO.md)
	b := n.NewBuilder()
	x := b.ParamBits(64)
	b.Return(b.FAdd(x, b.Float64(1)))
	p, e := b.Finish()
	if e != nil {
		t.Fatal(e)
	}
	target, e := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
	if e != nil {
		t.Fatal(e)
	}
	u, e := compile.Lower(target, p, compile.Func{ABI: abi.C})
	if e != nil {
		t.Fatal(e)
	}
	listing, e := u.Listing()
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(listing, ".byte ") {
		t.Fatalf("encodable-only function still has literal data:\n%s", listing)
	}
	match := regexp.MustCompile(`fmov [SD]([0-9]+), #`).FindStringSubmatch(listing)
	if match == nil {
		t.Fatalf("no immediate FP constant:\n%s", listing)
	}
	name := "V" + match[1]
	if !slices.Contains(u.Report().ClobberedFPRegisters(), name) {
		t.Fatalf("%s missing from clobber report %v\n%s", name, u.Report().ClobberedFPRegisters(), listing)
	}
}

func TestARM64FMOVImmediateFPPressure(t *testing.T) {
	requireForeign(t)

	b := n.NewBuilder()
	x := b.ParamBits(64)
	homes := make([]n.Var, 0, 28)
	for i := 0; i < 28; i++ {
		homes = append(homes, b.Var(b.FAdd(x, b.Float64(float64(i%4+1)))))
	}
	k := b.Var(b.Const(2))
	head, done := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(k)), done)
	for _, h := range homes {
		b.Set(h, b.FAdd(b.Get(h), b.Float64(0.5)))
	}
	b.Set(k, b.Sub(b.Get(k), b.Const(1)))
	b.Jump(head)
	b.Bind(done)
	acc := b.Get(homes[0])
	for i := 1; i < len(homes); i++ {
		acc = b.FAdd(acc, b.Get(homes[i]))
	}
	b.Return(acc)
	p, e := b.Finish()
	if e != nil {
		t.Fatal(e)
	}
	target, e := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
	if e != nil {
		t.Fatal(e)
	}
	fn := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
	u, e := compile.Lower(target, p, fn)
	if e != nil {
		t.Fatal(e)
	}
	listing, e := u.Listing()
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(listing, "fmov D") || !strings.Contains(listing, "[SP") {
		t.Fatalf("FP pressure fixture lacks immediate setup or stack traffic:\n%s", listing)
	}
	tpl, e := u.Template()
	if e != nil {
		t.Fatal(e)
	}
	code, e := tpl.Bind(nil)
	if e != nil {
		t.Fatal(e)
	}
	defer code.Close()
	for _, v := range []uint64{0, 0x3ff0000000000000, 0xbff0000000000000, 0x7ff8000000000001} {
		want, e := irinterp.Run(p, []uint64{v}, nil)
		if e != nil {
			t.Fatal(e)
		}
		got, e := code.Call(uintptr(v))
		if e != nil || !want.Matches(uint64(got), 0) {
			t.Fatalf("x=%x got=%x want=%+v err=%v\n%s", v, got, want, e, listing)
		}
	}
}
