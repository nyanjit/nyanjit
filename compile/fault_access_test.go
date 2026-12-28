package compile

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

var faultArchitectures = []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"}

// faultTestProgram is f(address, x): x+x, a guarded Load64 of address, the
// continuation returning the load plus x+x, the handler the fault address
// plus x+x. edit adjusts it; the result is not validated.
func faultTestProgram(edit func(p *ir.Program)) *ir.Program {
	p := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: ir.NativeWidth}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpAdd, A: 1, B: 1, Bits: 64},
		{Op: ir.OpLoad64, A: 0, Bits: 64},
		{Op: ir.OpAdd, A: 3, B: 2, Bits: 64},
		{Op: ir.OpFaultAddress, Bits: ir.NativeWidth},
		{Op: ir.OpCastUnsigned, A: 5, Bits: 64},
		{Op: ir.OpAdd, A: 6, B: 2, Bits: 64},
	}, Result: -1, Control: &ir.Control{
		Labels: []bool{true, true, true}, LabelScopes: []int{0, 0, 0}, Params: []int{0, 0, 0}, ParamBits: [][]uint8{nil, nil, nil},
		Steps: []ir.ControlStep{
			{IsLabel: true, Label: 0},
			{Term: ir.TermAccess, Start: 0, End: 4, Arity: 2, To: 1, Other: 2, Result: -1},
			{IsLabel: true, Label: 1},
			{Term: ir.TermReturn, Start: 4, End: 5, Result: 4, To: -1, Other: -1},
			{IsLabel: true, Label: 2},
			{Term: ir.TermReturn, Start: 5, End: 8, Result: 7, To: -1, Other: -1},
		},
	}}
	if edit != nil {
		edit(p)
	}
	return p
}

func faultTarget(t *testing.T, arch string, tier Tier) Target {
	t.Helper()
	target, err := NewTarget(TargetSpec{Architecture: arch, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// TestFaultAccessTables lowers a guarded load on every target at both tiers
// and checks the fault table against the code.
func TestFaultAccessTables(t *testing.T) {
	t.Run("entry", faultStackEntry)
	want := map[string]uint16{"arm64": 16, "amd64": 11, "386": 1, "riscv64": 28, "loong64": 12, "ppc64le": 12}
	for _, arch := range faultArchitectures {
		for _, tier := range []Tier{TierBaseline, TierOptimized} {
			for _, f := range []Func{{ABI: abi.C}, {ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}},
				{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}, {ABI: abi.Go}} {
				name := fmt.Sprintf("%s/%v/%v/%v", arch, tier, f.Context, f.ABI)
				sealed, err := ir.Seal(faultTestProgram(nil))
				if err != nil {
					t.Fatal(err)
				}
				u, err := Lower(faultTarget(t, arch, tier), sealed, f)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				table, err := u.FaultTable()
				if err != nil {
					t.Fatal(err)
				}
				if table.AddressRegister != want[arch] || len(table.Entries) != 1 {
					t.Fatalf("%s: table %+v", name, table)
				}
				e := table.Entries[0]
				size := len(u.baseline.code)
				if e.Start >= e.End || e.End > size || e.Target >= size || e.Target >= e.Start && e.Target < e.End {
					t.Errorf("%s: entry %+v in %d bytes of code", name, e, size)
				}
				if u.baseline == nil {
					t.Errorf("%s: not lowered by the engine", name)
				}
			}
		}
	}
	if _, err := (*Unit)(nil).FaultTable(); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("nil Unit: %v", err)
	}
	// A unit without faulting accesses, from either pipeline, has an empty
	// table.
	plain := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: 64}, {Op: ir.OpAdd, A: 0, B: 0, Bits: 64}}, Result: 1}
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		u, err := Lower(faultTarget(t, "amd64", tier), plain, Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		if table, err := u.FaultTable(); err != nil || len(table.Entries) != 0 || table.AddressRegister != 11 {
			t.Errorf("%v: plain unit's table %+v, %v", tier, table, err)
		}
	}
}

// TestFaultAccessRefusals checks the stage-1 limits.
func TestFaultAccessRefusals(t *testing.T) {
	sealed, err := ir.Seal(faultTestProgram(nil))
	if err != nil {
		t.Fatal(err)
	}
	// The SSA pipeline and the Emitter refuse faulting accesses; Lower
	// never takes the SSA pipeline for them.
	var view ir.Program
	sealedView(sealed, &view)
	if err := programCheckpoints(&view); !errors.Is(err, ErrUnsupported) {
		t.Errorf("SSA refusal: %v", err)
	}
	if _, err := lowerSSA(faultTarget(t, "arm64", TierOptimized), sealed, Func{ABI: abi.C}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("lowerSSA: %v", err)
	}
	// Go-managed functions.
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		for _, arch := range []string{"arm64", "amd64"} {
			_, err := Lower(faultTarget(t, arch, tier), sealed, Func{ABI: abi.Go, Context: ContextGoManaged, AssumePointerFree: true,
				Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "Go-managed") {
				t.Errorf("%s %v: Go-managed: %v", arch, tier, err)
			}
		}
	}
	// A vector access split into several: no native vectors, or wider than
	// a native vector.
	vector := func(t ir.Type) *ir.Program {
		return faultTestProgram(func(p *ir.Program) {
			p.Instructions[3] = ir.Instruction{Op: ir.OpVLoad, A: 0, Type: t, Bits: 64}
			p.Instructions[4] = ir.Instruction{Op: ir.OpVExtract, A: 3, Imm: 0, Bits: 64}
		})
	}
	for _, arch := range faultArchitectures {
		for _, tier := range []Tier{TierBaseline, TierOptimized} {
			// A loong64 target has LSX only with the CPU features that
			// enable it, which the default cross target lacks.
			native := arch == "arm64" || arch == "amd64" || arch == "ppc64le"
			_, err := Lower(faultTarget(t, arch, tier), vector(ir.Vec(2, 64)), Func{ABI: abi.C})
			if native && !allocationCheckEnabled && err != nil || (!native || allocationCheckEnabled) && !errors.Is(err, ErrUnsupported) {
				t.Errorf("%s %v: 128-bit vector access: %v", arch, tier, err)
			}
			if _, err := Lower(faultTarget(t, arch, tier), vector(ir.Vec(4, 64)), Func{ABI: abi.C}); !errors.Is(err, ErrUnsupported) {
				t.Errorf("%s %v: 256-bit vector access: %v", arch, tier, err)
			}
		}
	}
}

// TestFaultAccessStreams feeds invalid programs to Streams segment by
// segment: with CheckSegments, and at TierOptimized, the checker rejects
// what Seal would; without it the engine rejects what it relies on.
func TestFaultAccessStreams(t *testing.T) {
	cases := map[string]func(p *ir.Program){
		"value in the handler": func(p *ir.Program) { p.Instructions[7].B = 3 },
		"fault address after a jump": func(p *ir.Program) {
			p.Control.Steps[1].To, p.Control.Steps[1].Other = 2, 1
			p.Instructions[4].A = 2
			p.Instructions[7].B = 2
		},
		"same edges": func(p *ir.Program) { p.Control.Steps[1].Other = 1 },
		"value on the fault edge": func(p *ir.Program) {
			p.Control.Steps[1].OtherArgs = []int{3}
		},
		"not an access": func(p *ir.Program) {
			p.Instructions[3] = ir.Instruction{Op: ir.OpAdd, A: 1, B: 1, Bits: 64}
		},
		"fault address not first": func(p *ir.Program) {
			p.Instructions[5], p.Instructions[6] = ir.Instruction{Op: ir.OpAdd, A: 2, B: 2, Bits: 64}, ir.Instruction{Op: ir.OpFaultAddress, Bits: ir.NativeWidth}
			p.Instructions[7] = ir.Instruction{Op: ir.OpCastUnsigned, A: 6, Bits: 64}
		},
	}
	// The low 32 bits alone name the valid continuation and handler.
	if high := uint64(1) << 32; uint64(int(high)) == high {
		cases["wrapped continuation"] = func(p *ir.Program) { p.Control.Steps[1].To += int(high) }
		cases["wrapped handler"] = func(p *ir.Program) { p.Control.Steps[1].Other += int(high) }
	}
	valid := faultTestProgram(nil)
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		for _, check := range []bool{false, true} {
			f := Func{ABI: abi.C, CheckSegments: check}
			s, err := NewStream(faultTarget(t, "arm64", tier), f)
			if err != nil {
				t.Fatal(err)
			}
			if err := programSegments(valid, s.Segment); err != nil {
				t.Fatalf("%v %v: valid program: %v", tier, check, err)
			}
			u, err := s.Unit()
			if err != nil {
				t.Fatalf("%v %v: valid program: %v", tier, check, err)
			}
			if table, err := u.FaultTable(); err != nil || len(table.Entries) != 1 {
				t.Errorf("%v %v: table %+v, %v", tier, check, table, err)
			}
			for name, edit := range cases {
				if _, err := ir.Seal(faultTestProgram(edit)); err == nil {
					t.Fatalf("%s: Seal accepts it", name)
				}
				s, err := NewStream(faultTarget(t, "arm64", tier), f)
				if err != nil {
					t.Fatal(err)
				}
				err = programSegments(faultTestProgram(edit), s.Segment)
				if err == nil {
					_, err = s.Unit()
				}
				if !errors.Is(err, ErrInvalidFunction) {
					t.Errorf("%v check %v: %s: %v", tier, check, name, err)
				}
			}
		}
	}
}

// The normal continuation cannot be the entry, but the fault edge
// can. Inspect its destination without triggering a process fault.
func faultStackEntry(t *testing.T) {
	p := &ir.Program{
		StackAreas:   []ir.StackArea{{Bytes: 8, Align: 8}},
		Instructions: []ir.Instruction{{Op: ir.OpStackAddress, Bits: ir.NativeWidth}, {Op: ir.OpLoad64, Bits: 64, A: 0}},
		Result:       -1, Control: &ir.Control{
			Labels: []bool{true, true}, LabelScopes: []int{0, 0}, Params: []int{0, 0}, ParamBits: [][]uint8{nil, nil},
			Steps: []ir.ControlStep{
				{IsLabel: true, Label: 0},
				{Term: ir.TermAccess, End: 2, To: 1, Other: 0, Result: -1},
				{IsLabel: true, Label: 1},
				{Term: ir.TermReturn, Start: 2, End: 2, Result: 1, To: -1, Other: -1},
			},
		},
	}
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"default", "ssa"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "ssa" {
				WithSSAPipeline(t)
			}
			for _, tier := range []Tier{TierBaseline, TierOptimized} {
				u, err := Lower(faultTarget(t, "arm64", tier), sealed, Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				table, err := u.FaultTable()
				if err != nil || len(table.Entries) != 1 {
					t.Fatalf("tier %v table %+v: %v", tier, table, err)
				}
			}
		})
	}
	// Model the leading zero stores inserted by legalization.
	c := p.Control
	c.Steps[1].Start = 2
	c.Steps[1].End += 2
	c.Steps[3].Start += 2
	c.Steps[3].End += 2
	placeStackZero(c)
	s := c.Steps
	if len(s) != 6 || s[0].Label == 0 || s[1].Term != ir.TermJump || s[1].End != 2 || s[1].To != 0 || s[2].Label != 0 || s[3].Start != 2 || s[3].Other != 0 {
		t.Fatalf("fault edge must bypass initialization: %+v", s)
	}
}

// TestFaultAccessNarrowLegalized lowers, on every target, a faulting narrow
// access that the vector legalizer's fallback would split (unaligned on
// riscv64, loong64 and ppc64le, or big-endian anywhere) in a program whose
// vector operation sends it through the legalizer: the access stays one
// instruction, which the baseline engine lowers inside its fault range.
func TestFaultAccessNarrowLegalized(t *testing.T) {
	native := abi.Word{Kind: abi.WordUnsigned, Bits: ir.NativeWidth}
	word := abi.Word{Kind: abi.WordUnsigned, Bits: 64}
	for _, variant := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le", "arm64/optimized", "riscv64/optimized"} {
		arch, optimized := strings.CutSuffix(variant, "/optimized")
		tier := TierBaseline
		if optimized {
			tier = TierOptimized
		}
		for _, order := range []ir.ByteOrder{ir.ByteOrderNative, ir.ByteOrderBigEndian} {
			for _, store := range []bool{false, true} {
				for _, bits := range []uint8{16, 32} {
					name := fmt.Sprintf("%s/order%d/store=%v/%d", variant, order, store, bits)
					pb := ir.NewProgramBuilder()
					entry := pb.Entry()
					address, x := pb.Param(entry, native), pb.Param(entry, word)
					next, handler := pb.NewBlock(), pb.NewBlock()
					v := pb.Append(entry, ir.Instruction{Op: ir.OpVSplat, A: x, Type: ir.Vec(2, 64), Bits: 64})
					lane := pb.Append(entry, ir.Instruction{Op: ir.OpVExtract, A: v, Imm: 1, Type: ir.Scalar(64), Bits: 64})
					load, st := ir.OpLoad16, ir.OpStore16
					if bits == 32 {
						load, st = ir.OpLoad32, ir.OpStore32
					}
					result := lane
					if store {
						n := pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, A: lane, Bits: bits})
						pb.Append(entry, ir.Instruction{Op: st, A: address, B: n, Bits: bits, ByteOrder: order})
						pb.Access(entry, next, nil, handler, nil)
					} else {
						a := pb.Append(entry, ir.Instruction{Op: load, A: address, Bits: bits, ByteOrder: order})
						pb.Access(entry, next, nil, handler, nil)
						result = pb.Append(next, ir.Instruction{Op: ir.OpCastUnsigned, A: a, Bits: 64})
					}
					pb.Return(next, result)
					pb.Return(handler, x)
					p, err := pb.Seal()
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					target, err := NewTarget(TargetSpec{Architecture: arch, Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
					if err != nil {
						t.Errorf("%s: %v", name, err)
						continue
					}
					if table, err := u.FaultTable(); err != nil || len(table.Entries) != 1 {
						t.Errorf("%s: fault table %+v, %v", name, table, err)
					}
				}
			}
		}
	}
}
