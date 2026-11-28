package compile_test

import (
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestFloatPredicateTreeTrailingCompare(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has fused float predicate trees (TODO.md)
	for _, arch := range []string{"arm64", "amd64"} {
		for _, bits := range []uint8{32, 64} {
			for cond := ir.FloatEqual; cond <= ir.FloatUnorderedEqual; cond++ {
				for _, shape := range []string{"or", "and", "not-leaf", "not-root", "mixed", "nested", "three", "reversed"} {
					t.Run(fmt.Sprintf("%s/%d/%d/%s", arch, bits, cond, shape), func(t *testing.T) {
						b := n.NewBuilder()
						x, y, z := b.ParamBits(bits), b.ParamBits(bits), b.ParamBits(bits)
						left := b.FComparePredicate(x, ir.FloatLess, y)
						right := b.FComparePredicate(y, cond, z)
						if shape == "reversed" {
							right = b.FComparePredicate(z, cond, y)
						}
						p := left.Or(right)
						switch shape {
						case "and":
							p = left.And(right)
						case "not-leaf":
							p = left.Or(right.Not())
						case "not-root":
							p = left.Or(right).Not()
						case "mixed":
							p = b.IsZero(x).Or(right)
						case "nested":
							p = b.IsZero(x).And(left.Or(right))
						case "three":
							third := b.FComparePredicate(z, ir.FloatUnorderedLess, x)
							p = left.Or(third).And(right)
						}
						yes := b.NewLabel()
						b.Branch(p, yes)
						b.Return(b.Const(0))
						b.Bind(yes)
						b.Return(b.Const(1))
						program, err := b.Finish()
						if err != nil {
							t.Fatal(err)
						}
						target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
						if err != nil {
							t.Fatal(err)
						}
						u, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
						if err != nil {
							t.Fatal(err)
						}
						if !u.Report().FPStatusModified() {
							t.Fatal("float comparison lost its FP-status report")
						}
						listing, err := u.Listing()
						if err != nil {
							t.Fatal(err)
						}
						// This shape is known to end with an independently exported
						// comparison; the eligible target forms must avoid its retest.
						if shape == "or" && cond == ir.FloatGreaterEqual {
							wantRetests := 1
							if bits == 64 {
								wantRetests = 0
							}
							if arch == "arm64" && bits == 64 {
								lines := strings.Split(listing, "\n")
								for i, line := range lines {
									if strings.Contains(line, "  fcmp ") && (i+1 >= len(lines) || !strings.Contains(lines[i+1], "  b.")) {
										t.Fatalf("compare not immediately followed by its branch:\n%s", listing)
									}
								}
							}
							if arch == "arm64" && strings.Count(listing, "cset ") != wantRetests {
								t.Fatalf("expected one remaining boolean:\n%s", listing)
							}
							if arch == "amd64" && strings.Count(listing, "cmp R") != wantRetests {
								t.Fatalf("expected one remaining boolean test:\n%s", listing)
							}
						}
						if runtime.GOOS != "linux" || runtime.GOARCH != arch {
							return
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
						values := []uint64{0, 1 << 63, math.Float64bits(-1), math.Float64bits(1), math.Float64bits(math.Inf(-1)), math.Float64bits(math.Inf(1)), 0x7ff8000000000123, 0x7ff0000000000001}
						if bits == 32 {
							values = []uint64{0, 1 << 31, uint64(math.Float32bits(-1)), uint64(math.Float32bits(1)), 0xff800000, 0x7f800000, 0x7fc00123, 0x7f800001}
						}
						for _, a := range values {
							for _, c := range values {
								for _, d := range []uint64{values[0], values[len(values)-1], a} {
									args := []uint64{a, c, d}
									want, err := irinterp.Run(program, args, nil)
									if err != nil {
										t.Fatal(err)
									}
									got, err := code.Call(uintptr(a), uintptr(c), uintptr(d))
									if err != nil || !want.Matches(uint64(got), 0) {
										t.Fatalf("args=%x got=%x err=%v want=%+v\n%s", args, got, err, want, listing)
									}
								}
							}
						}
					})
				}
			}
		}
	}
}

func TestFloatPredicateTreeKeepsSharedBoolean(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has fused float predicate trees (TODO.md)
	for _, arch := range []string{"arm64", "amd64"} {
		for _, shape := range []string{"successor", "later", "other-leaf"} {
			t.Run(arch+"/"+shape, func(t *testing.T) {
				b := n.NewBuilder()
				x, y, z := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
				first := b.FComparePredicate(x, ir.FloatLess, y)
				value := b.FCompare(y, ir.FloatGreaterEqual, z)
				second := b.IsZero(value).Not()
				p := first.Or(second)
				if shape == "later" {
					value = b.Add(value, b.ConstBits(32, 0))
				}
				if shape == "other-leaf" {
					p = p.And(second)
				}
				yes := b.NewLabel()
				b.Branch(p, yes)
				if shape == "other-leaf" {
					b.Return(b.Const(0))
				} else {
					b.Return(value)
				}
				b.Bind(yes)
				if shape == "other-leaf" {
					b.Return(b.Const(1))
				} else {
					b.Return(value)
				}
				program, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
				if err != nil {
					t.Fatal(err)
				}
				unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				listing, err := unit.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if arch == "arm64" && strings.Count(listing, "cset ") < 2 {
					t.Fatalf("shared boolean was removed:\n%s", listing)
				}
				if arch == "amd64" && strings.Count(listing, "set") < 2 {
					t.Fatalf("shared boolean was removed:\n%s", listing)
				}
				if runtime.GOOS != "linux" || runtime.GOARCH != arch {
					return
				}
				tpl, err := unit.Template()
				if err != nil {
					t.Fatal(err)
				}
				code, err := tpl.Bind(nil)
				if err != nil {
					t.Fatal(err)
				}
				defer code.Close()
				values := []uint64{0, 0x80000000, 0x3f800000, 0xbf800000, 0x7f800000, 0xff800000, 0x7fc00123}
				for _, a := range values {
					for _, c := range values {
						for _, d := range []uint64{0, 0x7fc00123, a} {
							args := []uint64{a, c, d}
							want, err := irinterp.Run(program, args, nil)
							if err != nil {
								t.Fatal(err)
							}
							got, err := code.Call(uintptr(a), uintptr(c), uintptr(d))
							if err != nil || !want.Matches(uint64(got), 0) {
								t.Fatalf("args=%x got=%x err=%v want=%+v\n%s", args, got, err, want, listing)
							}
						}
					}
				}
			})
		}
	}
}

func TestFloatPredicateTreeKeepFlagWrites(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has fused float predicate trees (TODO.md)
	for _, arch := range []string{"arm64", "amd64"} {
		for _, keep := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/keep=%v", arch, keep), func(t *testing.T) {
				b := n.NewBuilder()
				x, y, z := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
				p := b.FComparePredicate(x, ir.FloatLess, y).Or(b.FComparePredicate(y, ir.FloatGreaterEqual, z))
				yes := b.NewLabel()
				b.Branch(p, yes)
				b.Return(b.Const(0))
				b.Bind(yes)
				b.Return(b.Const(1))
				prog, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				spec := compile.TargetSpec{Architecture: arch}
				var target compile.Target
				if keep {
					target, err = compile.KeepFlagWrites(spec)
				} else {
					target, err = compile.NewTarget(spec)
				}
				if err != nil {
					t.Fatal(err)
				}
				unit, err := compile.Lower(target, prog, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				listing, err := unit.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if arch == "arm64" && (strings.Count(listing, "fcmp ") != 2 || strings.Count(listing, "cset ") != 1) {
					t.Fatalf("missing fused comparison:\n%s", listing)
				}
				if runtime.GOARCH != arch || runtime.GOOS != "linux" {
					return
				}
				tpl, err := unit.Template()
				if err != nil {
					t.Fatal(err)
				}
				code, err := tpl.Bind(nil)
				if err != nil {
					t.Fatal(err)
				}
				defer code.Close()
				for _, args := range [][3]uint64{{0, 0, 0x7fc00123}, {0x3f800000, 0, 0x7fc00123}, {0, 0x3f800000, 0}} {
					want, err := irinterp.Run(prog, args[:], nil)
					if err != nil {
						t.Fatal(err)
					}
					got, err := code.Call(uintptr(args[0]), uintptr(args[1]), uintptr(args[2]))
					if err != nil || !want.Matches(uint64(got), 0) {
						t.Fatalf("keep=%v args=%x got=%d err=%v want=%+v", keep, args, got, err, want)
					}
				}
			})
		}
	}
}

var randomDifferentialCells []uint64

func TestFloatPredicateTreeRandomDifferential(t *testing.T) {
	if runtime.GOARCH != "arm64" && runtime.GOARCH != "amd64" {
		t.Skip("execution is required on arm64 and amd64")
	}
	const cases = 128
	r := rand.New(rand.NewSource(20261118))
	fused, partial, none, executions := 0, 0, 0, 0
	for c := 0; c < cases; c++ {
		bits := uint8(64)
		if c%2 == 0 {
			bits = 32
		}
		b := n.NewBuilder()
		ptr := b.Param()
		x, y, z := b.ParamBits(bits), b.ParamBits(bits), b.ParamBits(bits)
		count := 2 + r.Intn(3)
		var tree n.Predicate
		var after n.Value
		floatCount := 0
		for j := 0; j < count; j++ {
			if j == 1 && c%4 == 0 {
				b.Store64(ptr, b.Const(uint64(c+1)))
			}
			if j == 1 && c%4 == 1 {
				after = b.Load64(ptr)
			}
			var leaf n.Predicate
			if j == 0 && c%4 == 2 {
				floatCount++
				after = b.FCompare(x, ir.FloatLess, y)
				leaf = b.IsZero(after).Not()
			} else if r.Intn(4) == 0 {
				leaf = b.IsZero(x)
			} else {
				floatCount++
				cond := ir.FloatCondition(r.Intn(int(ir.FloatUnorderedEqual) + 1))
				if r.Intn(2) == 0 {
					leaf = b.FComparePredicate(x, cond, y)
				} else {
					leaf = b.FComparePredicate(y, cond, z)
				}
			}
			if r.Intn(3) == 0 {
				leaf = leaf.Not()
			}
			if j == 0 {
				tree = leaf
			} else if r.Intn(2) == 0 {
				tree = tree.Or(leaf)
			} else {
				tree = tree.And(leaf)
			}
		}
		if r.Intn(3) == 0 {
			tree = tree.Not()
		}
		yes := b.NewLabel()
		b.Branch(tree, yes)
		if c%4 == 1 || c%4 == 2 {
			b.Return(after)
		} else {
			b.Return(b.Const(0))
		}
		b.Bind(yes)
		if c%4 == 1 || c%4 == 2 {
			b.Return(after)
		} else {
			b.Return(b.Const(1))
		}
		program, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: runtime.GOARCH})
		if err != nil {
			t.Fatal(err)
		}
		unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatalf("case %d: %v", c, err)
		}
		listing, err := unit.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOARCH == "arm64" && floatCount > 0 {
			removed := floatCount - strings.Count(listing, "cset ")
			if removed >= floatCount {
				fused++
			} else if removed > 0 {
				partial++
			} else {
				none++
			}
		}
		tpl, err := unit.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tpl.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		values := []uint64{0, 1 << 63, math.Float64bits(-1), math.Float64bits(1), math.Float64bits(math.Inf(-1)), math.Float64bits(math.Inf(1)), 0x7ff8000000000123, 0x7ff0000000000001}
		if bits == 32 {
			values = []uint64{0, 1 << 31, 0xbf800000, 0x3f800000, 0xff800000, 0x7f800000, 0x7fc00123, 0x7f800001}
		}
		for _, a := range values {
			for _, v := range values {
				for _, w := range []uint64{0, values[len(values)-1], a} {
					cells := make([]uint64, 2)
					randomDifferentialCells = cells // Keep the addresses stable across Go stack growth.
					cells[0], cells[1] = 37, 37
					args := []uint64{uint64(uintptr(unsafe.Pointer(&cells[0]))), a, v, w}
					want, err := irinterp.Run(program, args, nil)
					if err != nil {
						t.Fatal(err)
					}
					got, err := code.Call(uintptr(unsafe.Pointer(&cells[1])), uintptr(a), uintptr(v), uintptr(w))
					runtime.KeepAlive(cells)
					executions++
					if err != nil || !want.Matches(uint64(got), 0) || cells[0] != cells[1] {
						t.Fatalf("case %d args=%x got=%x err=%v want=%+v memory=%x/%x\n%s", c, args, got, err, want, cells[0], cells[1], listing)
					}
				}
			}
		}
		if err := code.Close(); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("cases=%d full=%d partial=%d none=%d executions=%d", cases, fused, partial, none, executions)
}
