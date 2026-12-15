//go:build linux && arm64

package compile_test

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func TestARM64FloatConstantDifferential(t *testing.T) {
	values32 := []uint64{0, 0x80000000, 0x437f0000, 0x3f800000, 0x12345678, 0x7fc01234, 1, 0xffffffff}
	values64 := []uint64{0, 0x8000000000000000, 0x3ff0000000000000, 0xffffffffffff1234, 0x123456789abcdef0, 0x7ff8123456789abc, 1, 0xffffffffffffffff}
	count := 0
	for _, bits := range []uint8{32, 64} {
		values := values64
		inputs := []uint64{0, 0x8000000000000000, 0x3ff0000000000000, 0x7ff0000000000000, 0x7ff8000000000123}
		if bits == 32 {
			values = values32
			inputs = []uint64{0, 0x80000000, 0x3f800000, 0x7f800000, 0x7fc00123}
		}
		for _, raw := range values {
			for shape := 0; shape < 8; shape++ {
				t.Run(fmt.Sprintf("%d/%x/%d", bits, raw, shape), func(t *testing.T) {
					b := n.NewBuilder()
					x, y := b.ParamBits(bits), b.ParamBits(bits)
					c := b.ConstBits(bits, raw)
					switch shape {
					case 0:
						b.Return(b.FAdd(x, c))
					case 1:
						b.Return(b.FAdd(c, x))
					case 2:
						b.Return(b.FNeg(c))
					case 3:
						b.Return(b.FMA(c, x, y))
					case 4:
						b.Return(b.FMA(x, c, y))
					case 5:
						b.Return(b.FMA(x, y, c))
					case 6:
						b.Return(b.FCompare(c, ir.FloatLess, x))
					case 7:
						b.Return(b.FCompare(x, ir.FloatUnorderedLess, c))
					}
					program, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
					if err != nil {
						t.Fatal(err)
					}
					tpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := tpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					for _, a := range inputs {
						for _, v := range inputs {
							want, err := irinterp.Run(program, []uint64{a, v}, nil)
							if err != nil {
								t.Fatal(err)
							}
							got, err := code.Call(uintptr(a), uintptr(v))
							count++
							if err != nil || !want.Matches(uint64(got), 0) {
								listing, _ := u.Listing()
								t.Fatalf("bits=%d raw=%x args=%x/%x got=%x want=%+v err=%v\n%s", bits, raw, a, v, got, want, err, listing)
							}
							if shape == 2 {
								mask := uint64(1) << uint(bits-1)
								if uint64(got) != (raw ^ mask) {
									t.Fatalf("FNeg changed bits: got=%x want=%x", got, raw^mask)
								}
							}
						}
					}
				})
			}
		}
	}
	t.Logf("executions=%d", count)
}

func TestARM64FloatConstantAcrossCallAndLoop(t *testing.T) {
	requireForeign(t)

	leaf := n.NewBuilder()
	leaf.Return(leaf.Const(17))
	leafProgram, err := leaf.Finish()
	if err != nil {
		t.Fatal(err)
	}
	fn := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
	callee, err := n.Compile(leafProgram, compile.TargetSpec{}, fn)
	if err != nil {
		t.Fatal(err)
	}
	defer callee.Close()
	addr, err := callee.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	target, count := b.Param(), b.Param()
	var vars []n.Var
	for i := 0; i < 6; i++ {
		vars = append(vars, b.Var(b.Param()))
	}
	for i := 0; i < 12; i++ {
		vars = append(vars, b.Var(b.Add(b.Get(vars[i%6]), b.Const(uint64(i+1)))))
	}
	k := b.Var(count)
	floatHome := b.Var(b.Float64(255))
	head, done := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(k)), done)
	result := b.CallC(target)
	b.Set(vars[0], b.Add(b.Get(vars[0]), result))
	b.Set(floatHome, b.FAdd(b.Get(floatHome), b.Float64(1)))
	b.Set(k, b.Sub(b.Get(k), b.Const(1)))
	b.Jump(head)
	b.Bind(done)
	r := b.Get(floatHome)
	for _, v := range vars {
		r = b.Xor(r, b.Get(v))
	}
	b.Return(r)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	targetSpec, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(targetSpec, program, fn)
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	opts := &irinterp.Options{Call: func(c irinterp.Call) (uint64, error) { return 17, nil }}
	for count := uint64(0); count < 8; count++ {
		args := []uint64{uint64(addr), count, 3, 5, 7, 11, 13, 19}
		want, err := irinterp.Run(program, args, opts)
		if err != nil {
			t.Fatal(err)
		}
		got, err := code.Call(uintptr(args[0]), uintptr(args[1]), uintptr(args[2]), uintptr(args[3]), uintptr(args[4]), uintptr(args[5]), uintptr(args[6]), uintptr(args[7]))
		if err != nil || !want.Matches(uint64(got), 0) {
			listing, _ := u.Listing()
			t.Fatalf("count=%d got=%x want=%v err=%v\n%s", count, got, want, err, listing)
		}
	}
}

func TestARM64FloatConstantPoolForms(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has MOVI #0 and FMOV #imm8 float constants (TODO.md)
	for _, tc := range []struct {
		name string
		bits uint8
		raw  uint64
		want string
		pool bool
	}{
		{"zero32", 32, 0, "movi ", false}, {"zero64", 64, 0, "movi ", false},
		{"single32", 32, 0x437f0000, "# literal", true}, {"single64", 64, 0x3ff0000000000000, "fmov ", false},
		{"two32", 32, 0x12345678, "# literal", true}, {"two64", 64, 0x123456789abcdef0, "# literal", true},
	} {
		for _, align := range []int{1, 64} {
			t.Run(fmt.Sprintf("%s/align%d", tc.name, align), func(t *testing.T) {
				b := n.NewBuilder()
				x := b.ParamBits(tc.bits)
				b.Return(b.FAdd(x, b.ConstBits(tc.bits, tc.raw)))
				program, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", LoopAlignment: align})
				if err != nil {
					t.Fatal(err)
				}
				u, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(listing, tc.want) || strings.Contains(listing, ".byte ") != tc.pool {
					t.Fatalf("want %q pool=%v:\n%s", tc.want, tc.pool, listing)
				}
			})
		}
	}
}

// TestARM64NegativeZeroVarHome sets a float Var to -0.0 inside a loop, so the
// Var-home constant path materializes it; -0.0 is not all-zero bits.
func TestARM64NegativeZeroVarHome(t *testing.T) {
	negative := math.Copysign(0, -1)
	for _, width := range []uint8{32, 64} {
		constant := func(b *n.Builder, v float64) n.Value {
			if width == 32 {
				return b.Float32(float32(v))
			}
			return b.Float64(v)
		}
		bits := func(v float64) uint64 {
			if width == 32 {
				return uint64(math.Float32bits(float32(v)))
			}
			return math.Float64bits(v)
		}
		b := n.NewBuilder()
		buf, count := b.Param(), b.Param()
		v := b.Var(constant(b, 1))
		k := b.Var(count)
		head, done := b.NewLabel(), b.NewLabel()
		b.Jump(head)
		b.Bind(head)
		b.Branch(b.IsZero(b.Get(k)), done)
		b.Set(v, constant(b, negative))
		b.Set(k, b.Sub(b.Get(k), b.Const(1)))
		b.Jump(head)
		b.Bind(done)
		b.StoreBits(buf, b.FMul(b.Get(v), constant(b, 3)))
		b.Return(b.Const(0))
		program, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		code, err := n.Compile(program, compile.TargetSpec{}, compile.Func{})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]uint64, 1)
		for _, count := range []uint64{0, 1, 3} {
			out[0] = 0
			if _, err := code.Call(uintptr(unsafe.Pointer(&out[0])), uintptr(count)); err != nil {
				t.Fatal(err)
			}
			want := bits(3)
			if count != 0 {
				want = bits(negative)
			}
			if got := out[0] & (1<<width - 1); got != want {
				t.Fatalf("width %d count %d: got %#x want %#x", width, count, got, want)
			}
		}
		runtime.KeepAlive(out)
		code.Close()
	}
}
