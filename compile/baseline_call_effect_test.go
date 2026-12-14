package compile

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineCallEffectSavesCalleeSaved checks that a C entry whose call's
// effect clobbers a callee-saved register the engine allocates saves and
// restores it: the report does not list it, and on arm64 the listing stores
// and reloads it.
func TestBaselineCallEffectSavesCalleeSaved(t *testing.T) {
	for _, c := range []struct{ arch, reg string }{
		{"arm64", "X19"}, {"amd64", "RBX"}, {"riscv64", "X18"}, {"loong64", "R24"}, {"ppc64le", "R14"},
	} {
		base, err := abi.PreflightCall(callSpec(c.arch, abi.FunctionCall, abi.C, 1, nil, 0))
		if err != nil {
			t.Fatal(err)
		}
		effect := base.Clone()
		effect.ClobberedRegisters = append(effect.ClobberedRegisters, c.reg)
		b := builder.NewBuilder()
		x := must(b.Param())
		mustDo(b.Return(must(oneValue(b.CallWithEffect(must(b.ConstNative(0x1234)), effect, x)))))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		f := Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
		u, err := lowerUnit(p, TargetSpec{Architecture: c.arch, Tier: TierBaseline}, f)
		if err != nil {
			t.Fatalf("%s: %v", c.arch, err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(u.Report().ClobberedRegisters(), c.reg) {
			t.Errorf("%s: callee-saved %s reported as clobbered: %v\n%s", c.arch, c.reg, u.Report().ClobberedRegisters(), listing)
		}
		if c.arch == "arm64" && (!strings.Contains(listing, "str X19,") || !strings.Contains(listing, "ldr X19,")) {
			t.Errorf("arm64: X19 not saved and restored:\n%s", listing)
		}
	}
}

// TestCallEffectResultCheck checks a custom effect's result check on every
// target, at both tiers and through the SSA pipeline: an effect as
// PreflightCall describes the call is accepted, one that does not list a
// register its result arrives in among its clobbers is refused. 386 C
// integer results have no result register, only a location in EAX:EDX, and
// a float result arrives in x87 ST0; both used to be refused whatever the
// effect said.
func TestCallEffectResultCheck(t *testing.T) {
	without := func(list []string, name string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(n string) bool { return n == name })
	}
	type mutation struct {
		name   string
		mutate func(*abi.CallEffect)
	}
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, float := range []bool{false, true} {
			sig := abi.Signature{Params: []abi.Word{{Bits: 32}}, Results: []abi.Word{{Bits: 32}}}
			if float {
				sig.Results[0] = abi.Word{Kind: abi.WordFloat, Bits: 64}
			}
			effect, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: sig})
			if err != nil {
				t.Fatal(err)
			}
			wrong := []mutation{{"no clobbers", func(e *abi.CallEffect) { e.ClobberedRegisters, e.ClobberedFPRegisters = nil, nil }}}
			switch {
			case arch == "386" && !float:
				wrong = append(wrong,
					mutation{"EAX not clobbered", func(e *abi.CallEffect) { e.ClobberedRegisters = without(e.ClobberedRegisters, "EAX") }},
					mutation{"EDX not clobbered", func(e *abi.CallEffect) { e.ClobberedRegisters = without(e.ClobberedRegisters, "EDX") }},
					mutation{"result in ECX", func(e *abi.CallEffect) {
						e.ResultLocations = []abi.ValueLocation{{Words: []abi.WordLocation{{Storage: abi.Register, Register: "ECX"}}}}
					}})
			case arch == "386":
				wrong = wrong[:0]
			case float:
				reg := effect.ResultRegisters[0]
				wrong = append(wrong, mutation{reg + " not clobbered", func(e *abi.CallEffect) { e.ClobberedFPRegisters = without(e.ClobberedFPRegisters, reg) }})
			default:
				reg := effect.ResultRegisters[0]
				wrong = append(wrong, mutation{reg + " not clobbered", func(e *abi.CallEffect) { e.ClobberedRegisters = without(e.ClobberedRegisters, reg) }})
			}
			lower := func(effect abi.CallEffect, tier Tier) error {
				b := builder.NewBuilder()
				x := must(b.Param())
				r := must(oneValue(b.CallWithEffect(must(b.ConstNative(0x1234)), effect, must(b.CastUnsigned(x, 32)))))
				mustDo(b.Return(r))
				p, err := b.Finish()
				if err != nil {
					return err
				}
				f := Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
				_, err = lowerUnit(p, TargetSpec{Architecture: arch, Tier: tier}, f)
				return err
			}
			for _, tier := range []struct {
				name string
				tier Tier
				ssa  bool
			}{{"baseline", TierBaseline, false}, {"optimized", TierOptimized, false}, {"ssa", TierOptimized, true}} {
				old := optimizedSSA
				optimizedSSA = tier.ssa
				if err := lower(effect, tier.tier); err != nil {
					t.Errorf("%s %s float %v: preflight effect refused: %v", arch, tier.name, float, err)
				}
				for _, m := range wrong {
					e := effect.Clone()
					m.mutate(&e)
					if err := lower(e, tier.tier); !errors.Is(err, ErrInvalidFunction) {
						t.Errorf("%s %s float %v: effect with %s: err = %v, want ErrInvalidFunction", arch, tier.name, float, m.name, err)
					}
				}
				optimizedSSA = old
			}
		}
	}
}

func Test386PreflightCallEffect(t *testing.T) {
	for _, argBits := range []uint8{32, 64} {
		for _, resultBits := range []uint8{32, 64} {
			sig := abi.Signature{Params: []abi.Word{{Bits: argBits}}, Results: []abi.Word{{Bits: resultBits}}}
			effect, err := PreflightCall(abi.CallSpec{Architecture: "386", Kind: abi.FunctionCall, ABI: abi.C, Signature: sig})
			if err != nil {
				t.Fatal(err)
			}
			b := builder.NewBuilder()
			x := must(b.ParamBits(argBits))
			mustDo(b.Return(must(oneValue(b.CallWithEffect(must(b.ConstNative(0x1234)), effect, x)))))
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			f := Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			if _, err = lowerUnit(p, TargetSpec{Architecture: "386", Tier: TierBaseline}, f); err != nil {
				t.Errorf("C call %d -> %d: %v", argBits, resultBits, err)
			}
		}
	}
}

func TestPPC64CallPreservesTOC(t *testing.T) {
	for _, op := range []ir.Opcode{ir.OpCallC, ir.OpCallGo} {
		p := &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpConst, Bits: 64, Imm: 4096},
			{Op: op, Bits: 64, Args: []int{0}},
		}, Result: 1}
		f := Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
		if op == ir.OpCallGo {
			f.ABI = abi.Go
		}
		for _, tier := range []Tier{TierBaseline, TierOptimized} {
			u, err := lowerUnit(p, TargetSpec{Architecture: "ppc64le", Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			regs := u.Report().ClobberedRegisters()
			before, after, call := strings.Cut(l, "bctrl")
			if !call || !strings.Contains(before, "std r2, 24(r1)") || !strings.Contains(after, "ld r2, 24(r1)") {
				t.Errorf("%v tier %d: missing TOC preservation around call\n%s", op, tier, l)
			}
			if slices.Contains(regs, "R2") || !slices.Contains(regs, "R3") {
				t.Errorf("%v tier %d clobbers %v\n%s", op, tier, regs, l)
			}
		}
	}
}

func TestExternalCEntryRejectsGoCall(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		w := uint8(64)
		if arch == "386" {
			w = 32
		}
		p := &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpConst, Bits: w, Imm: 4096},
			{Op: ir.OpCallGo, Bits: w, Args: []int{0}},
		}, Result: 1}
		f := Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
		for _, tier := range []Tier{TierBaseline, TierOptimized} {
			if _, err := lowerUnit(p, TargetSpec{Architecture: arch, Tier: tier}, f); !errors.Is(err, ErrExternalCallOnly) {
				t.Errorf("%s tier %d: got %v, want ErrExternalCallOnly", arch, tier, err)
			}
		}
	}
}

// A preceding returning call must not hide the tail callee's TOC clobber.
func TestPPC64TailCallTOC(t *testing.T) {
	for _, firstCall := range []bool{false, true} {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		target := pb.Param(entry, abi.Word{Bits: 64})
		if firstCall {
			pb.Append(entry, ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{target}})
		}
		pb.TailCall(entry, target)
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		f := Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
		u, err := lowerUnit(p, TargetSpec{Architecture: "ppc64le", Tier: TierBaseline}, f)
		if err != nil {
			t.Fatal(err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(l, "bctrl") != firstCall || !slices.Contains(u.Report().ClobberedRegisters(), "R2") {
			t.Errorf("preceding call %v: clobbers %v\n%s", firstCall, u.Report().ClobberedRegisters(), l)
		}
	}
}
