package compile_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// switchProgram switches a w-bit selector over n cases, of which the
// targets function gives each one's target among targets labels.
func switchProgram(t *testing.T, w uint8, n, targets int, target func(int) int) *ir.SealedProgram {
	t.Helper()
	b := nyanjit.NewBuilder()
	selector, x := b.ParamBits(w), b.Param()
	labels := make([]nyanjit.Label, targets)
	for i := range labels {
		labels[i] = b.NewLabel()
	}
	otherwise := b.NewLabel()
	list := make([]nyanjit.Label, n)
	for i := range list {
		list[i] = labels[target(i)]
	}
	b.Switch(selector, list, otherwise)
	for i, l := range labels {
		b.Bind(l)
		b.Return(b.Add(x, b.Const(uint64(3*i+1))))
	}
	b.Bind(otherwise)
	b.Return(x)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// switchSequences are, per architecture, a mnemonic of the jump table's
// index clamp and one of its indirect jump or its table address.
var switchSequences = map[string][2]string{
	"amd64":   {"cmovb ", "notrack jmp "},
	"386":     {"cmovb ", "jmp E"},
	"arm64":   {"csel ", "br X16"},
	"riscv64": {"sltu ", "addi x30, x30, 28"},
	"loong64": {"masknez ", "pcaddi r19, 5"},
	"ppc64le": {"isel ", "bctr\n"},
}

func switchListing(t *testing.T, arch string, tier compile.Tier, harden bool, program *ir.SealedProgram) (string, error) {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C, Harden: harden})
	if err != nil {
		return "", err
	}
	return unit.Listing()
}

// A dense switch of many ranges becomes a jump table whose index is clamped
// without a branch, in the SSA pipeline (TierOptimized here) and in the
// baseline engine alike; Harden keeps compare trees, so it emits no indirect
// jump.
func TestSwitchJumpTableListings(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline: the SSA pipeline's jump tables
	dense := switchProgram(t, 32, 16, 16, func(i int) int { return i })
	for arch, sequence := range switchSequences {
		t.Run(arch, func(t *testing.T) {
			for _, harden := range []bool{false, true} {
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					listing, err := switchListing(t, arch, tier, harden, dense)
					if harden && errors.Is(err, compile.ErrUnsupported) && (arch == "riscv64" || arch == "loong64") {
						continue // no speculation barrier for hardened control flow
					}
					if err != nil {
						t.Fatalf("tier %d harden %v: %v", tier, harden, err)
					}
					if harden {
						if strings.Contains(listing, sequence[1]) {
							t.Fatalf("tier %d harden %v has an indirect jump:\n%s", tier, harden, listing)
						}
						continue
					}
					clamp := strings.Index(listing, sequence[0])
					jump := strings.Index(listing, sequence[1])
					if clamp < 0 || jump < clamp {
						t.Fatalf("tier %d: no clamped jump table (%q before %q):\n%s", tier, sequence[0], sequence[1], listing)
					}
				}
			}
		})
	}
}

// Below the thresholds, and for a 64-bit selector on 386, the SSA pipeline
// and the baseline engine keep a compare tree.
func TestSwitchJumpTableThresholds(t *testing.T) {
	t.Run("options", switchOptions)
	t.Run("indexed", indexedTableLoads)
	t.Run("entry", switchEntryFallback)
	compile.WithSSAPipeline(t)
	t.Run("thresholds", jumpThresholds)
	cases := []struct {
		name    string
		program *ir.SealedProgram
		arch    string
		table   bool
	}{
		{"seven-ranges", switchProgram(t, 64, 7, 7, func(i int) int { return i }), "arm64", false},
		{"eight-ranges", switchProgram(t, 64, 8, 8, func(i int) int { return i }), "arm64", true},
		{"sparse-ranges", switchProgram(t, 64, 100, 8, func(i int) int { return i / 13 }), "arm64", false},
		{"duplicates", switchProgram(t, 64, 20, 2, func(i int) int { return i % 2 }), "arm64", true},
		{"386-wide", switchProgram(t, 64, 16, 16, func(i int) int { return i }), "386", false},
		{"386-narrow", switchProgram(t, 16, 16, 16, func(i int) int { return i }), "386", true},
	}
	for _, c := range cases {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			listing, err := switchListing(t, c.arch, tier, false, c.program)
			if err != nil {
				t.Fatalf("%s tier %d: %v", c.name, tier, err)
			}
			if got := strings.Contains(listing, switchSequences[c.arch][1]); got != c.table {
				t.Errorf("%s tier %d: jump table %v, want %v:\n%s", c.name, tier, got, c.table, listing)
			}
		}
	}
}

// constantSwitch includes a repeated destination and a hole that uses
// the default. Neither changes the number of addressable indices.
func constantSwitch(t *testing.T, width, result uint8, count int) *ir.SealedProgram {
	t.Helper()
	b := nyanjit.NewBuilder()
	x := b.ParamBits(width)
	fallback := b.NewLabel()
	labels := make([]nyanjit.Label, count)
	for i := range labels {
		switch i {
		case 1:
			labels[i] = labels[0]
		case 2:
			labels[i] = fallback
		default:
			labels[i] = b.NewLabel()
		}
	}
	b.Switch(x, labels, fallback)
	mask := ^uint64(0) >> (64 - result)
	for i, l := range labels {
		if i == 1 || i == 2 {
			continue
		}
		b.Bind(l)
		b.Return(b.ConstBits(result, (0x8877665544332211+uint64(i*i+3*i))&mask))
	}
	b.Bind(fallback)
	b.Return(b.ConstBits(result, mask))
	return finishBuild(t, b)
}

func jumpThresholds(t *testing.T) {
	dense := switchProgram(t, 32, 7, 7, func(i int) int { return i })
	sparse := switchProgram(t, 32, 100, 8, func(i int) int { return i / 13 })
	large := switchProgram(t, 32, 16, 16, func(i int) int { return i })
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		spec := compile.TargetSpec{Architecture: "arm64", Tier: tier}
		for _, tc := range []struct {
			p       *ir.SealedProgram
			minimum int
			jump    bool
		}{
			{dense, 7, true}, {dense, 8, false}, {sparse, 2, false}, {large, -1, false}, {large, 1 << 30, false},
		} {
			f := compile.Func{MinJumpTableRanges: tc.minimum, MinValueTableCases: 1}
			l, err := lowerListing(tc.p, spec, f)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(l, switchSequences["arm64"][1]) != tc.jump || strings.Contains(l, "# literal") {
				t.Fatalf("tier %v minimum %d want jump %v\n%s", tier, tc.minimum, tc.jump, l)
			}
		}
	}
}

func switchOptions(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	p := constantSwitch(t, 32, 32, 7)
	for _, f := range []compile.Func{{MinJumpTableRanges: -2}, {MinValueTableCases: -2}} {
		if _, err := compile.Lower(target, p, f); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Fatalf("Lower %+v: %v", f, err)
		}
		if _, err := compile.NewStream(target, f); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Fatalf("NewStream %+v: %v", f, err)
		}
	}
	for _, f := range []compile.Func{{MinJumpTableRanges: 1, MinValueTableCases: 1, Harden: true}, {MinJumpTableRanges: -1, MinValueTableCases: 257}} {
		u, err := compile.Lower(target, constantSwitch(t, 8, 32, 259), f)
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil || u.Report().MayReadMemory() || strings.Contains(l, switchSequences["arm64"][1]) {
			t.Fatalf("expected tree for %+v: %v\n%s", f, err, l)
		}
	}
	// All results are literals, but one arm must also write to memory.
	b := nyanjit.NewBuilder()
	x, ptr := b.Param(), b.Param()
	arm, def := b.NewLabel(), b.NewLabel()
	b.Switch(x, []nyanjit.Label{arm}, def)
	b.Bind(arm)
	b.Store64(ptr, x)
	b.Return(b.Const(123))
	b.Bind(def)
	b.Return(b.Const(456))
	l, err := lowerListing(finishBuild(t, b), compile.TargetSpec{Architecture: "arm64"}, compile.Func{MinValueTableCases: 1})
	if err != nil || !strings.Contains(l, "str X") || strings.Contains(l, "# literal") {
		t.Fatalf("switch lost its conditional store: %v\n%s", err, l)
	}

	for _, tc := range []struct {
		jump, value int
		want        string
	}{
		{0, 0, "tree"}, {6, 0, "jump"}, {7, 0, "tree"}, {-1, -1, "tree"}, {6, 8, "jump"}, {6, 7, "value"}, {-1, 7, "value"}, {-1, 8, "tree"},
	} {
		for arch, sequence := range switchSequences {
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				f := compile.Func{ABI: abi.C, MinJumpTableRanges: tc.jump, MinValueTableCases: tc.value, CheckSegments: true}
				u, err := compile.Lower(target, p, f)
				if err != nil {
					t.Fatalf("%s %v %+v: %v", arch, tier, tc, err)
				}
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				got := "tree"
				if strings.Contains(l, sequence[1]) {
					got = "jump"
				} else if u.Report().MayReadMemory() {
					got = "value"
				}
				if got != tc.want {
					t.Fatalf("%s %v %+v: got %s\n%s", arch, tier, tc, got, l)
				}
				streamed, err := streamUnit(target, p, f)
				if err != nil {
					t.Fatal(err)
				}
				if s, err := streamed.Listing(); err != nil || s != l {
					t.Fatalf("%s %v %+v: stream %v\n%s\nwhole\n%s", arch, tier, tc, err, s, l)
				}
			}
		}
	}
}

// Calls stay on the ordinary control-flow path. An external math
// reference already owns the unit's embedded table.
func switchEntryFallback(t *testing.T) {
	for _, kind := range []string{"call", "math"} {
		t.Run(kind, func(t *testing.T) {
			b := nyanjit.NewBuilder()
			x := b.Param()
			var sel nyanjit.Value
			if kind == "call" {
				sel = b.CallC(b.ConstNative(0x2000), x)
			} else {
				sel = b.Add(x, b.Load64(b.Symbol(ir.MathPi4Symbol)))
			}
			a, d := b.NewLabel(), b.NewLabel()
			b.Switch(sel, []nyanjit.Label{a}, d)
			b.Bind(a)
			b.Return(b.Const(100))
			b.Bind(d)
			b.Return(b.Const(101))
			p := finishBuild(t, b)
			for _, tier := range stackTiers {
				spec := compile.TargetSpec{Architecture: "arm64", Tier: tier}
				f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
				want, err := lowerListing(p, spec, f)
				if err != nil {
					t.Fatal(err)
				}
				f.MinValueTableCases = 1
				got, err := lowerListing(p, spec, f)
				if err != nil || got != want {
					t.Errorf("tier %v: changed entry lowering (%v)\n%s", tier, err, got)
				}
			}
		})
	}
}

func indexedTableLoads(t *testing.T) {
	for arch, forms := range map[string][]string{
		"arm64":   {"ldrb W0, [X1, X0]", "ldrh W0, [X1, X0, lsl #1]", "ldr W0, [X1, X0, lsl #2]", "ldr X0, [X1, X0, lsl #3]"},
		"amd64":   {"*1]", "*2]", "*4]", "*8]"},
		"386":     {"*1 + 0]", "*2 + 0]", "*4 + 0]", "*8 + 0]"},
		"loong64": {"ldx.bu "},
		"ppc64le": {"lbzx ", "lhzx ", "lwzx "},
	} {
		for i, form := range forms {
			bits := uint8(8 << i)
			p := constantSwitch(t, 32, bits, 7)
			for _, tier := range stackTiers {
				spec := compile.TargetSpec{Architecture: arch, Tier: tier}
				l, err := lowerListing(p, spec, compile.Func{ABI: abi.C, MinValueTableCases: 1})
				if err != nil || !strings.Contains(l, form) || arch == "arm64" && (!strings.Contains(l, "csel ") || !strings.Contains(l, "adr ") || strings.Contains(l, "add X")) {
					t.Errorf("%s tier %v bits %d: expected clamped indexed load %q, got %v\n%s", arch, tier, bits, form, err, l)
				}
			}
		}
	}
}
