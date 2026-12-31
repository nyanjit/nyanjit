package compile_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// carrylessFunc is the convention of the carryless multiplication tests:
// a foreign C function on the platform stack.
var carrylessFunc = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 2048}}

// carrylessProgram builds, in b, a function of the addresses x, y and out
// and a flag that multiplies Vec(lanes, 64) operands loaded from x and y
// with selector (x's lane in bit 0, y's in bit 1) and stores the product to
// out. Shape 0 multiplies once in straight-line code. Shape 1 multiplies
// three times in a loop, through a vector Var. Shape 2 sets a vector Var (first y) in
// either arm of a diamond on the flag, one arm with the operands and
// selectors swapped, and multiplies the Var by y again after the join.
// Shape 3 keeps 36 products of x, each XORed with a different splat, live
// through one sum of them for a second, stored after the first.
func carrylessProgram(b *n.Builder, lanes, selector uint16, shape int) {
	x, y, out, flag := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
	t := ir.Vec(lanes, 64)
	vx, vy := b.VLoad(t, x), b.VLoad(t, y)
	xs, ys := selector&1, selector>>1
	switch shape {
	case 0:
		b.VStore(out, b.CarrylessMul(vx, vy, xs, ys))
	case 1:
		v, c := b.Var(vx), b.Var(b.ConstNative(3))
		loop := b.NewLabel()
		b.Bind(loop)
		b.Set(v, b.CarrylessMul(b.Get(v), vy, xs, ys))
		m := b.Sub(b.Get(c), b.ConstNative(1))
		b.Set(c, m)
		b.Branch(b.CompareImmediate(m, ir.BranchNotEqual, 0), loop)
		b.VStore(out, b.Get(v))
	case 2:
		v := b.Var(vy)
		other, join := b.NewLabel(), b.NewLabel()
		b.Branch(b.CompareImmediate(flag, ir.BranchEqual, 0), other)
		b.Set(v, b.CarrylessMul(vx, vy, xs, ys))
		b.Jump(join)
		b.Bind(other)
		b.Set(v, b.CarrylessMul(vy, vx, ys, xs))
		b.Bind(join)
		b.VStore(out, b.CarrylessMul(b.Get(v), vy, xs, ys))
	case 3:
		// More products live at once than the bank has registers.
		var products []n.Value
		for k := range uint64(36) {
			products = append(products, b.CarrylessMul(b.Xor(vx, b.Splat(t, b.Const(k*0x9e3779b97f4a7c15))), vy, xs, ys))
		}
		sum := products[0]
		for _, p := range products[1:] {
			sum = b.Xor(sum, p)
		}
		b.VStore(out, sum)
		// Every product stays live through the first sum for the second,
		// which adds them shifted by one place.
		sum = products[len(products)-1]
		for k := len(products) - 2; k >= 0; k-- {
			sum = b.Xor(b.CarrylessMul(sum, b.Splat(t, b.Const(2)), 0, 0), products[k])
		}
		b.VStore(b.Add(out, b.ConstNative(uint64(lanes)*8)), sum)
	}
	b.Return(b.ConstNative(0))
}

// carrylessExpands reports whether the SSA pipeline, which expands vectors
// in programs with labels or Vars, lowers shape at tier: when the tests
// force it for TierOptimized.
func carrylessExpands(tier compile.Tier, shape int) bool {
	return tier == compile.TierOptimized && (shape == 1 || shape == 2) && os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa"
}

// carrylessUnit lowers carrylessProgram for target: sealed, or recorded
// by a Builder bound to the target (a Stream).
func carrylessUnit(target compile.Target, lanes, selector uint16, shape int, sealed bool) (*compile.Unit, error) {
	if !sealed {
		b := n.NewBuilderFor(target, carrylessFunc)
		carrylessProgram(b, lanes, selector, shape)
		return b.Lower()
	}
	b := n.NewBuilder()
	carrylessProgram(b, lanes, selector, shape)
	p, err := b.Finish()
	if err != nil {
		return nil, err
	}
	return compile.Lower(target, p, carrylessFunc)
}

// carrylessListingLines renders instructions of four bytes each as a
// listing.
func carrylessListingLines(lines ...string) string {
	var s strings.Builder
	for k, line := range lines {
		fmt.Fprintf(&s, "%04x  %s\n", 4*k, line)
	}
	return s.String()
}

// TestCarrylessMulListing checks the whole listing of a carryless multiply
// for each selector pair at both tiers, in straight-line code and in a loop
// that keeps the product in a vector Var: PMULL for selectors 00, PMULL2 for
// 11, and an EXT of the selected input into V31 then PMULL for 01 and 10 on
// arm64; one PCLMULQDQ with the selectors in immediate bits 0 and 4 on
// amd64. Before, TierBaseline and the loop at TierOptimized multiplied
// lane by lane, in about 455 instructions.
func TestCarrylessMulListing(t *testing.T) {
	skipForcedSSA(t)
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes the baseline engine's vectors")
	}
	arm64Multiply := [4][]string{
		{"pmull V0.1Q, V0.1D, V1.1D"},
		{"ext V31.16B, V0.16B, V0.16B, #8", "pmull V0.1Q, V31.1D, V1.1D"},
		{"ext V31.16B, V1.16B, V1.16B, #8", "pmull V0.1Q, V0.1D, V31.1D"},
		{"pmull2 V0.1Q, V0.2D, V1.2D"},
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		arm64, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier, Vectors: compile.VectorsRequire("pmull")})
		if err != nil {
			t.Fatal(err)
		}
		amd64, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: tier, Vectors: compile.VectorsRequire("pclmulqdq")})
		if err != nil {
			t.Fatal(err)
		}
		for selector := uint16(0); selector < 4; selector++ {
			mul := arm64Multiply[selector]
			wants := map[string][2]string{
				"arm64": {
					carrylessListingLines(append(append([]string{"ldr Q0, [X0]", "ldr Q1, [X1]"}, mul...), "str Q0, [X2]", "movz X0, #0x0", "ret")...),
					carrylessListingLines(append(append([]string{"ldr Q0, [X0]", "ldr Q1, [X1]", "movz X15, #0x3", ".byte 1f 20 03 d5"}, mul...),
						"subs X15, X15, #1", "b.ne 0x10", "str Q0, [X2]", "movz X0, #0x0", "ret")...),
				},
			}
			// PCLMULQDQ is two-address: the product overwrites x's
			// register. The SSA pipeline allocates straight-line code from
			// XMM3.
			x, y := "xmm1", "xmm2"
			if tier == compile.TierOptimized {
				x, y = "xmm3", "xmm4"
			}
			immediate := fmt.Sprintf("%#x", selector&1|(selector&2)<<3)
			wants["amd64"] = [2]string{
				fmt.Sprintf("0000  movdqu %[1]s, [RDI]\n0004  movdqu %[2]s, [RSI]\n0008  pclmulqdq %[1]s, %[2]s, %[3]s\n000e  movdqu [RDX], %[1]s\n0012  mov EAX, 0x0\n0017  ret\n", x, y, immediate),
				fmt.Sprintf("0000  movdqu xmm1, [RDI]\n0004  movdqu xmm2, [RSI]\n0008  mov R9D, 0x3\n000e  .byte 66 90\n0010  pclmulqdq xmm1, xmm2, %s\n0016  dec R9\n0019  jnz 0x10\n001f  movdqu [RDX], xmm1\n0023  mov EAX, 0x0\n0028  ret\n", immediate),
			}
			for arch, target := range map[string]compile.Target{"arm64": arm64, "amd64": amd64} {
				for shape := range 2 {
					u, err := carrylessUnit(target, 2, selector, shape, true)
					if err != nil {
						t.Fatal(err)
					}
					l, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					if want := wants[arch][shape]; l != want {
						t.Errorf("%s, tier %v, selector %02b, shape %d:\n%s\nwant\n%s", arch, tier, selector, shape, l, want)
					}
				}
			}
		}
	}
}

// TestCarrylessMulStreamListing checks a Builder bound to a TierBaseline
// target: its Stream keeps vector lanes in general registers between
// segments, so each product packs both operands, multiplies them with one
// native instruction (and the EXT of a mixed arm64 selector) and extracts
// the product, in straight-line code, in a loop with a vector Var and
// across a diamond. Wider types multiply each 128-bit chunk.
func TestCarrylessMulStreamListing(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes the baseline engine's vectors")
	}
	// SSE2 inserts a 64-bit lane with masks: about 40 instructions a
	// product on amd64, against about 455 lane by lane.
	for _, c := range []struct {
		arch, extension, multiply, swap string
		limit                           int
	}{
		{"arm64", "pmull", `(?m)^[0-9a-f]{4}  pmull2? V\d+\.1Q, `, `(?m)^[0-9a-f]{4}  ext V31\.16B, `, 24},
		{"amd64", "pclmulqdq", `(?m)^[0-9a-f]{4}  pclmulqdq `, `^$`, 60},
	} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: compile.TierBaseline, Vectors: compile.VectorsRequire(c.extension)})
		if err != nil {
			t.Fatal(err)
		}
		for _, lanes := range []uint16{2, 4} {
			for selector := uint16(0); selector < 4; selector++ {
				for shape, products := range []int{1, 1, 3} {
					u, err := carrylessUnit(target, lanes, selector, shape, false)
					if err != nil {
						t.Fatal(err)
					}
					l, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					chunks := products * int(lanes) / 2
					swaps := 0
					if c.arch == "arm64" && (selector == 1 || selector == 2) {
						swaps = chunks
					}
					size := strings.Count(l, "\n")
					if got := len(regexp.MustCompile(c.multiply).FindAllString(l, -1)); got != chunks || size > c.limit*chunks {
						t.Errorf("%s, %d lanes, selector %02b, shape %d: %d products in %d instructions, want %d:\n%s", c.arch, lanes, selector, shape, got, size, chunks, l)
					}
					if got := len(regexp.MustCompile(c.swap).FindAllString(l, -1)); c.arch == "arm64" && got != swaps {
						t.Errorf("%s, %d lanes, selector %02b, shape %d: %d EXT, want %d", c.arch, lanes, selector, shape, got, swaps)
					}
				}
			}
		}
	}
}

// TestCarrylessMulBaselineReport checks the vector report and the native
// instruction count of every tier, input, shape and width on arm64 and
// amd64, and that targets without the extension still expand the product.
func TestCarrylessMulBaselineReport(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes the baseline engine's vectors")
	}
	for _, c := range []struct {
		arch, policy, multiply string
		vectors                compile.VectorPolicy
		native                 bool
	}{
		{"arm64", "pmull", `(?m)  pmull2? `, compile.VectorsRequire("pmull"), true},
		{"amd64", "pclmulqdq", `(?m)  pclmulqdq `, compile.VectorsRequire("pclmulqdq"), true},
		{"arm64", "neon", `(?m)  pmull2? `, compile.VectorsRequire("neon"), false},
		{"amd64", "sse2", `(?m)  pclmulqdq `, compile.VectorsRequire("sse2"), false},
		{"arm64", "off", `(?m)  pmull2? `, compile.VectorsOff(), false},
	} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: tier, Vectors: c.vectors})
			if err != nil {
				t.Fatal(err)
			}
			for _, sealed := range []bool{true, false} {
				for _, lanes := range []uint16{2, 4} {
					for shape, products := range []int{1, 1, 3} {
						u, err := carrylessUnit(target, lanes, 1, shape, sealed)
						if err != nil {
							t.Fatal(err)
						}
						l, err := u.Listing()
						if err != nil {
							t.Fatal(err)
						}
						want, instructions := abi.Scalarized, 0
						if c.native && !carrylessExpands(tier, shape) {
							want, instructions = abi.Native, products*int(lanes)/2
							if lanes > 2 {
								want = abi.Split
							}
						}
						name := fmt.Sprintf("%s %s, tier %v, sealed %v, %d lanes, shape %d", c.arch, c.policy, tier, sealed, lanes, shape)
						if got := len(regexp.MustCompile(c.multiply).FindAllString(l, -1)); got != instructions {
							t.Errorf("%s: %d native products, want %d", name, got, instructions)
						}
						reported := 0
						for _, o := range u.Report().VectorOperations() {
							if ir.Opcode(o.Operation) != op.OpVCarrylessMul {
								continue
							}
							reported++
							if o.Lowering != want {
								t.Errorf("%s: reported %v, want %v", name, o.Lowering, want)
							}
						}
						if reported != products {
							t.Errorf("%s: %d reported products, want %d", name, reported, products)
						}
					}
				}
			}
		}
	}
}
