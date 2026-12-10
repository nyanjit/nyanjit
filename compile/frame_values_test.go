package compile_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

var frameValueArchitectures = []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"}

// frameValueProgram is f(h) returning op's value: read after a call of h
// with call, and otherwise in a leaf. A large one keeps 80 values live
// across the call. bits is the native width.
func frameValueProgram(t *testing.T, o ir.Opcode, bits uint8, call, large bool) *ir.SealedProgram {
	t.Helper()
	code := []ir.Instruction{{Op: ir.OpParam, Bits: bits}}
	var live []int
	if large {
		for k := range 80 {
			code = append(code, ir.Instruction{Op: ir.OpConst, Imm: uint64(2*k + 3), Bits: bits}, ir.Instruction{Op: ir.OpMul, A: 0, B: len(code), Bits: bits})
			live = append(live, len(code)-1)
		}
	}
	if call {
		code = append(code, ir.Instruction{Op: ir.OpCallC, Args: []int{0, 0}, Bits: bits})
		live = append(live, len(code)-1)
	}
	code = append(code, ir.Instruction{Op: o, Bits: bits})
	result := len(code) - 1
	for _, v := range live {
		code = append(code, ir.Instruction{Op: ir.OpAdd, A: result, B: v, Bits: bits})
		result = len(code) - 1
	}
	p, err := ir.Seal(&ir.Program{Instructions: code, Result: result})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func frameValueBits(arch string) uint8 {
	if arch == "386" {
		return 32
	}
	return 64
}

// TestFrameValuesLower lowers both frame values, in a leaf and after a
// call, on every target and tier with Lower and a Stream, whose listings
// agree; the Emitter, which takes the SSA pipeline, refuses them.
func TestFrameValuesLower(t *testing.T) {
	for _, arch := range frameValueArchitectures {
		bits := frameValueBits(arch)
		for _, o := range []ir.Opcode{ir.OpReturnAddress, ir.OpFrameAddress} {
			for _, call := range []bool{false, true} {
				program := frameValueProgram(t, o, bits, call, false)
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, program, tailForeign)
					if err != nil {
						t.Errorf("%s tier %d %v call %t: Lower returned %v", arch, tier, o, call, err)
						continue
					}
					want, err := u.Listing()
					if err != nil {
						t.Errorf("%s tier %d %v call %t: Listing returned %v", arch, tier, o, call, err)
						continue
					}
					for _, check := range []bool{false, true} {
						f := tailForeign
						f.CheckSegments = check
						stream, err := compile.NewStream(target, f)
						if err != nil {
							t.Fatal(err)
						}
						err = stream.Segment(&ir.Segment{Code: program.Instructions(), Step: ir.ControlStep{Term: ir.TermReturn, End: len(program.Instructions()), Result: program.Result(), To: -1, Other: -1, Arity: 1}})
						var su *compile.Unit
						if err == nil {
							su, err = stream.Unit()
						}
						if err != nil {
							t.Errorf("%s tier %d %v call %t CheckSegments %t: Stream returned %v", arch, tier, o, call, check, err)
							continue
						}
						if got, _ := su.Listing(); got != want {
							t.Errorf("%s tier %d %v call %t CheckSegments %t: Stream listing differs from Lower's:\n%s\nwant\n%s", arch, tier, o, call, check, got, want)
						}
					}
				}
			}
		}
	}
	for _, o := range []ir.Opcode{ir.OpReturnAddress, ir.OpFrameAddress} {
		fragment, err := ir.Seal(&ir.Program{Instructions: []ir.Instruction{{Op: o}}, Result: 0})
		if err != nil {
			t.Fatal(err)
		}
		if err := compile.NewEmitter().AppendProgram(fragment); !errors.Is(err, compile.ErrUnsupported) {
			t.Errorf("Emitter.AppendProgram of %v returned %v", o, err)
		}
	}
}

// TestFrameValueContexts checks the context rules at both tiers:
// ReturnAddress lowers in every ABI and context, FrameAddress only in C-ABI
// functions of ContextForeign or ContextExternal with a platform stack, and
// Lower returns ErrUnsupported elsewhere.
func TestFrameValueContexts(t *testing.T) {
	platform := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}
	refused := map[string]compile.Func{
		"Go ABI":           {ABI: abi.Go, Stack: platform},
		"ContextNative":    {ABI: abi.C, Context: compile.ContextNative, Stack: platform},
		"ContextGoManaged": {ABI: abi.C, Context: compile.ContextGoManaged, Stack: platform, AssumePointerFree: true},
		"StackNoUse":       {ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackNoUse}},
	}
	accepted := map[string]compile.Func{
		"ContextForeign":  tailForeign,
		"ContextExternal": {ABI: abi.C, Context: compile.ContextExternal, Stack: platform},
		"Harden":          {ABI: abi.C, Context: compile.ContextForeign, Stack: platform, Harden: true},
	}
	for _, arch := range frameValueArchitectures {
		bits := frameValueBits(arch)
		returnAddress := frameValueProgram(t, ir.OpReturnAddress, bits, false, false)
		frameAddress := frameValueProgram(t, ir.OpFrameAddress, bits, false, false)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for name, f := range refused {
				if _, err := compile.Lower(target, frameAddress, f); !errors.Is(err, compile.ErrUnsupported) {
					t.Errorf("%s tier %d %s: Lower of FrameAddress returned %v", arch, tier, name, err)
				}
				if name == "StackNoUse" {
					// A ContextForeign function needs a stack.
					f.Context = compile.ContextNative
				}
				if _, err := compile.Lower(target, returnAddress, f); err != nil {
					t.Errorf("%s tier %d %s: Lower of ReturnAddress returned %v", arch, tier, name, err)
				}
			}
			for name, f := range accepted {
				for _, p := range []*ir.SealedProgram{returnAddress, frameAddress} {
					if _, err := compile.Lower(target, p, f); err != nil {
						t.Errorf("%s tier %d %s: Lower returned %v", arch, tier, name, err)
					}
				}
			}
		}
	}
}

// TestFrameValueWidth checks that lowering takes frame values of the
// native width only.
func TestFrameValueWidth(t *testing.T) {
	for _, arch := range frameValueArchitectures {
		bits := 96 - frameValueBits(arch)
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range []ir.Opcode{ir.OpReturnAddress, ir.OpFrameAddress} {
			p, err := ir.Seal(&ir.Program{Instructions: []ir.Instruction{{Op: o, Bits: bits}}, Result: 0})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := compile.Lower(target, p, tailForeign); !errors.Is(err, compile.ErrBackendLimit) {
				t.Errorf("%s %v of %d bits: Lower returned %v", arch, o, bits, err)
			}
		}
	}
}

// TestFrameValueListings checks where the frame values come from in each
// frame shape: the link register in a leaf, the saved one in a frame, and
// the CFA from SP and the final frame size.
func TestFrameValueListings(t *testing.T) {
	managed := compile.Func{ABI: abi.C, Context: compile.ContextGoManaged, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}, AssumePointerFree: true}
	cases := []struct {
		arch        string
		o           ir.Opcode
		f           compile.Func
		call, large bool
		want        []string
	}{
		{arch: "arm64", o: ir.OpReturnAddress, f: tailForeign, want: []string{"mov X0, X30"}},
		{arch: "arm64", o: ir.OpReturnAddress, f: tailForeign, call: true, want: []string{"stp X29, X30, [SP, #-", "ldr X1, [SP, #8]"}},
		{arch: "arm64", o: ir.OpReturnAddress, f: tailForeign, call: true, large: true, want: []string{"stp X29, X30, [SP]\n", ", [SP, #8]"}},
		{arch: "arm64", o: ir.OpReturnAddress, f: managed, call: true, want: []string{"str X30, [SP, #-", "ldr X1, [SP, #0]"}},
		{arch: "arm64", o: ir.OpFrameAddress, f: tailForeign, want: []string{"mov X0, SP"}},
		{arch: "arm64", o: ir.OpFrameAddress, f: tailForeign, call: true, want: []string{"add X1, SP, #32"}},
		{arch: "amd64", o: ir.OpReturnAddress, f: tailForeign, want: []string{"mov RAX, qword ptr [RSP]"}},
		{arch: "amd64", o: ir.OpReturnAddress, f: tailForeign, call: true, want: []string{"sub RSP, 8", "qword ptr [RSP + 8]"}},
		{arch: "amd64", o: ir.OpFrameAddress, f: tailForeign, call: true, want: []string{"sub RSP, 8", ", RSP\n", ", [R", " + 16]"}},
		{arch: "386", o: ir.OpFrameAddress, f: tailForeign, call: true, want: []string{"push EBX; push EBP; sub ESP, 4", ", ESP\n", " + 16]"}},
		{arch: "riscv64", o: ir.OpReturnAddress, f: tailForeign, want: []string{"addi x10, x1, 0"}},
		{arch: "riscv64", o: ir.OpReturnAddress, f: tailForeign, call: true, want: []string{"ld x5, 0(x2)"}},
		{arch: "loong64", o: ir.OpReturnAddress, f: tailForeign, want: []string{"or r4, r1, r0"}},
		{arch: "loong64", o: ir.OpReturnAddress, f: tailForeign, call: true, want: []string{"ld.d r5, 0(r3)"}},
		{arch: "ppc64le", o: ir.OpReturnAddress, f: tailForeign, want: []string{"mflr r3"}},
		{arch: "ppc64le", o: ir.OpReturnAddress, f: tailForeign, call: true, want: []string{"stdu r1, -128(r1)", "ld r4, 144(r1)"}},
		{arch: "ppc64le", o: ir.OpFrameAddress, f: tailForeign, call: true, want: []string{"addi r4, r1, 128"}},
		{arch: "ppc64le", o: ir.OpFrameAddress, f: tailForeign, want: []string{"mr r3, r1"}},
	}
	for _, c := range cases {
		p := frameValueProgram(t, c.o, frameValueBits(c.arch), c.call, c.large)
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, c.f)
		if err != nil {
			t.Errorf("%s %v call %t large %t: Lower returned %v", c.arch, c.o, c.call, c.large, err)
			continue
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range c.want {
			if !strings.Contains(listing, text) {
				t.Errorf("%s %v call %t large %t: listing has no %q:\n%s", c.arch, c.o, c.call, c.large, text, listing)
			}
		}
		if c.large && u.Report().StackBytes() <= 496 {
			t.Errorf("%s large: a frame of %d bytes", c.arch, u.Report().StackBytes())
		}
	}
}

// TestFrameValueStreamCheck checks that a Stream's checker applies ir's
// rule: a frame value of 32 or 64 bits, without operands.
func TestFrameValueStreamCheck(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range []ir.Opcode{ir.OpReturnAddress, ir.OpFrameAddress} {
			for name, ins := range map[string]ir.Instruction{"16 bits": {Op: o, Bits: 16}, "A": {Op: o, A: 1}, "Imm": {Op: o, Imm: 1}} {
				f := tailForeign
				f.CheckSegments = true
				stream, err := compile.NewStream(target, f)
				if err != nil {
					t.Fatal(err)
				}
				code := []ir.Instruction{{Op: ir.OpParam}, ins}
				err = stream.Segment(&ir.Segment{Code: code, Step: ir.ControlStep{Term: ir.TermReturn, End: 2, Result: 1, To: -1, Other: -1, Arity: 1}})
				if err == nil {
					_, err = stream.Unit()
				}
				if !errors.Is(err, compile.ErrInvalidFunction) {
					t.Errorf("tier %d %v with %s: got %v", tier, o, name, err)
				}
			}
		}
	}
}
