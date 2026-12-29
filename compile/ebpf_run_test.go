package compile_test

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestEBPFInterpreterCopy keeps compile's copy of the eBPF test interpreter
// identical to backend/target/ebpf/vm_test.go, which other packages cannot
// import.
func TestEBPFInterpreterCopy(t *testing.T) {
	original, err := os.ReadFile("../backend/target/ebpf/vm_test.go")
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile("ebpf_vm_copy_test.go")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(string(original), "package ebpf", "// Code copied from backend/target/ebpf/vm_test.go; TestEBPFInterpreterCopy\n// keeps it identical. DO NOT EDIT.\n\npackage compile_test", 1)
	if string(copied) != want {
		t.Fatal("compile/ebpf_vm_copy_test.go differs from backend/target/ebpf/vm_test.go: copy it again")
	}
}

// ebpfFunc is one function of an eBPF test program.
type ebpfFunc struct {
	name    string
	program ir.Input
}

// ebpfPath is one way a function becomes eBPF code: the baseline tier, the
// optimized tier on the baseline engine, and the optimized tier through the
// SSA pipeline (compile.WithSSAPipeline).
//
// A path may also give the Target a RegionBits and CPU extensions (with).
type ebpfPath struct {
	name       string
	tier       compile.Tier
	ssa        bool
	region     uint8
	extensions []string
}

var ebpfPaths = []ebpfPath{{name: "baseline", tier: compile.TierBaseline}, {name: "engine", tier: compile.TierOptimized}, {name: "ssa", tier: compile.TierOptimized, ssa: true}}

// with is the path with RegionBits region and the CPU extensions.
func (p ebpfPath) with(region uint8, extensions ...string) ebpfPath {
	p.region, p.extensions = region, extensions
	return p
}

// begin makes the rest of t lower as the path does. Tests that use it must
// not run in parallel.
func (p ebpfPath) begin(t *testing.T) {
	if p.ssa {
		compile.WithSSAPipeline(t)
	}
}

// target is the path's eBPF Target.
func (p ebpfPath) target(t *testing.T) compile.Target {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: p.tier, RegionBits: p.region, CPU: abi.CPUProfile{Extensions: p.extensions}})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// check fails t when u did not take the path: the SSA path never lowers on
// the engine, and the engine path does unless the function is one the
// optimized tier hands to SSA (ssaOK).
func (p ebpfPath) check(t *testing.T, name string, u *compile.Unit, ssaOK bool) {
	t.Helper()
	engine := compile.EngineUnit(u)
	switch {
	case p.ssa && engine:
		t.Fatalf("%s: lowered on the engine under the SSA pipeline", name)
	case p.name == "engine" && !engine && !ssaOK:
		t.Fatalf("%s: the optimized tier did not lower on the engine", name)
	}
}

// ebpfProgram lowers functions for path, the first being the entry, and
// links them into one image; calls between them resolve to their starts.
func ebpfProgram(t *testing.T, path ebpfPath, functions ...ebpfFunc) []byte {
	t.Helper()
	return ebpfProgramWith(t, path, ebpfFuncOptions(), false, functions...)
}

// ebpfFuncOptions are the Func options eBPF code is lowered with.
func ebpfFuncOptions() compile.Func {
	return compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
}

// ebpfProgramWith is ebpfProgram with the Func options f; ssaOK lets the
// engine path's functions take the SSA pipeline.
func ebpfProgramWith(t *testing.T, path ebpfPath, f compile.Func, ssaOK bool, functions ...ebpfFunc) []byte {
	t.Helper()
	target := path.target(t)
	var units []*compile.Unit
	for _, fn := range functions {
		u, err := compile.Lower(target, fn.program, f)
		if err != nil {
			t.Fatalf("%s: %v", fn.name, err)
		}
		path.check(t, fn.name, u, ssaOK)
		units = append(units, u)
	}
	return ebpfLink(t, functions, units)
}

// ebpfLink links the units of functions into one image.
func ebpfLink(t *testing.T, functions []ebpfFunc, units []*compile.Unit) []byte {
	t.Helper()
	var image []byte
	var relocations []machine.Relocation
	starts := map[string]uint64{}
	for i, u := range units {
		name := functions[i].name
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		// Placeholder values for the lddw symbols; the link below patches
		// them, and direct calls keep their zero imm until then.
		placeholders := map[string]uint64{}
		for _, r := range tpl.Relocations() {
			placeholders[r.Symbol] = 1
		}
		code, err := tpl.Bytes(placeholders)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		starts[name] = ebpfImageBase + uint64(len(image))
		for _, r := range tpl.Relocations() {
			r.Offset += len(image)
			relocations = append(relocations, r)
		}
		image = append(image, code...)
	}
	used := map[string]uint64{}
	for _, r := range relocations {
		used[r.Symbol] = starts[r.Symbol]
	}
	linked, err := machine.LinkRelocationsAt(image, relocations, used, ebpfImageBase)
	if err != nil {
		t.Fatal(err)
	}
	return linked
}

// ebpfStream lowers the function build makes through a Stream for path
// (nyanjit.NewBuilderFor), with the Func options f.
func ebpfStream(t *testing.T, path ebpfPath, f compile.Func, build func(b *n.Builder)) (*compile.Unit, error) {
	t.Helper()
	b := n.NewBuilderFor(path.target(t), f)
	build(b)
	return b.Lower()
}

// ebpfSameCode fails t unless u, a Stream's unit, encodes as want, Lower's
// unit of the same function, with the same relocations.
func ebpfSameCode(t *testing.T, u, want *compile.Unit) {
	t.Helper()
	code := func(u *compile.Unit) ([]byte, []machine.Relocation) {
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		placeholders := map[string]uint64{}
		for _, r := range tpl.Relocations() {
			placeholders[r.Symbol] = 1
		}
		b, err := tpl.Bytes(placeholders)
		if err != nil {
			t.Fatal(err)
		}
		return b, tpl.Relocations()
	}
	got, gotRelocations := code(u)
	expected, wantRelocations := code(want)
	if !bytes.Equal(got, expected) || !slices.Equal(gotRelocations, wantRelocations) {
		gl, _ := u.Listing()
		wl, _ := want.Listing()
		t.Fatalf("the Stream's code differs from Lower's:\n%s\nwant:\n%s", gl, wl)
	}
}

// ebpfImageBase is where ebpfProgram places a program; the interpreter
// takes only the relative offsets of calls.
const ebpfImageBase = 0x10000

// ebpfPatterns are the operand values of TestEBPFOperations, each truncated
// to the width under test.
var ebpfPatterns = []uint64{0, 1, 2, 3, 7, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff,
	1 << 63, 1<<63 - 1, ^uint64(0), ^uint64(1), 0x0123456789abcdef, 0xfedcba9876543210, 63, 64, 31, 32, 16, 8}

// TestEBPFOperations lowers each integer operation at each width for eBPF
// and compares the interpreter's result with irinterp's.
func TestEBPFOperations(t *testing.T) {
	type operation = ebpfOperation
	binary := func(name string, f func(b *n.Builder, x, y n.Value) n.Value) operation {
		return operation{name, f}
	}
	operations := []operation{
		binary("add", (*n.Builder).Add), binary("sub", (*n.Builder).Sub), binary("mul", (*n.Builder).Mul),
		binary("and", (*n.Builder).And), binary("or", (*n.Builder).Or), binary("xor", (*n.Builder).Xor),
		binary("div", (*n.Builder).Div), binary("divs", (*n.Builder).DivSigned),
		binary("rem", (*n.Builder).Rem), binary("rems", (*n.Builder).RemSigned),
		{"div0", func(b *n.Builder, x, y n.Value) n.Value { return b.DivWith(ir.DivisionZero, x, y) }},
		{"divs0", func(b *n.Builder, x, y n.Value) n.Value { return b.DivSignedWith(ir.DivisionZero, x, y) }},
		{"rem0", func(b *n.Builder, x, y n.Value) n.Value { return b.RemWith(ir.DivisionZero, x, y) }},
		{"rems0", func(b *n.Builder, x, y n.Value) n.Value { return b.RemSignedWith(ir.DivisionZero, x, y) }},
		{"div1", func(b *n.Builder, x, y n.Value) n.Value { return b.DivWith(ir.DivisionAllOnes, x, y) }},
		{"divs1", func(b *n.Builder, x, y n.Value) n.Value { return b.DivSignedWith(ir.DivisionAllOnes, x, y) }},
		{"rems1", func(b *n.Builder, x, y n.Value) n.Value { return b.RemSignedWith(ir.DivisionAllOnes, x, y) }},
		binary("shl", (*n.Builder).ShiftLeftBy), binary("shr", (*n.Builder).ShiftRightBy),
		binary("sar", (*n.Builder).ShiftRightArithmeticBy),
		binary("rotl", (*n.Builder).RotateLeftBy), binary("rotr", (*n.Builder).RotateRightBy),
		binary("mulh", (*n.Builder).MulHigh), binary("mulhs", (*n.Builder).MulHighSigned),
		{"shl3", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftLeft(x, 3) }},
		{"sar5", func(b *n.Builder, x, _ n.Value) n.Value { return b.ShiftRightArithmetic(x, 5) }},
		{"rotl5", func(b *n.Builder, x, _ n.Value) n.Value { return b.RotateLeft(x, 5) }},
		{"rotr3", func(b *n.Builder, x, _ n.Value) n.Value { return b.RotateRight(x, 3) }},
		{"clz", func(b *n.Builder, x, _ n.Value) n.Value { return b.LeadingZeros(x) }},
		{"ctz", func(b *n.Builder, x, _ n.Value) n.Value { return b.TrailingZeros(x) }},
		{"popcnt", func(b *n.Builder, x, _ n.Value) n.Value { return b.OnesCount(x) }},
		{"bswap", func(b *n.Builder, x, _ n.Value) n.Value { return b.ReverseBytes(x) }},
		{"addi", func(b *n.Builder, x, _ n.Value) n.Value { return b.Add(x, b.ConstBits(uint8(x.Bits()), 0x12345)) }},
		{"muli", func(b *n.Builder, x, _ n.Value) n.Value { return b.Mul(x, b.ConstBits(uint8(x.Bits()), 0xfffffff3)) }},
		{"big", func(b *n.Builder, x, _ n.Value) n.Value {
			return b.Xor(x, b.ConstBits(uint8(x.Bits()), 0x8765432112345678))
		}},
		{"mins", func(b *n.Builder, x, y n.Value) n.Value { return b.MinSigned(x, y) }},
		{"maxu", func(b *n.Builder, x, y n.Value) n.Value { return b.MaxUnsigned(x, y) }},
		{"sext", func(b *n.Builder, x, _ n.Value) n.Value {
			if uint8(x.Bits()) == 8 {
				return b.CastUnsigned(x, 64)
			}
			return b.SignExtend(b.CastUnsigned(x, uint8(uint8(x.Bits())/2)), uint8(x.Bits()))
		}},
		{"cmp-live", func(b *n.Builder, x, y n.Value) n.Value {
			// Both operands stay live after the comparison.
			c := b.CompareValue(x, ir.BranchLess, y)
			d := b.CompareValue(y, ir.BranchGreaterEqual, x)
			return b.Add(b.Add(c, b.Mul(d, b.ConstBits(uint8(x.Bits()), 2))), b.Xor(b.Mul(x, b.ConstBits(uint8(x.Bits()), 5)), y))
		}},
		{"select", func(b *n.Builder, x, y n.Value) n.Value {
			return b.Select(b.CompareValue(x, ir.BranchLess, y), x, y)
		}},
	}
	for c := ir.BranchCondition(0); c < 10; c++ {
		operations = append(operations, operation{fmt.Sprintf("cmp%d", c), func(b *n.Builder, x, y n.Value) n.Value {
			return b.CompareValue(x, c, y)
		}})
		operations = append(operations, operation{fmt.Sprintf("branch%d", c), func(b *n.Builder, x, y n.Value) n.Value {
			return b.PredicateValue(b.CompareImmediate(x, c, 5), uint8(x.Bits()))
		}})
	}
	for _, cpu := range ebpfCPUs {
		for _, path := range ebpfPaths {
			path := path.with(0, cpu...)
			ebpfOperationsAlong(t, path, operations)
		}
	}
}

// ebpfOperation is one TestEBPFOperations operation.
type ebpfOperation struct {
	name  string
	build func(b *n.Builder, x, y n.Value) n.Value
}

// ebpfOperationsAlong runs operations at each width along path, checking
// that the code uses only the forms of path's CPU and, with "v4", sdiv and
// smod for signed division at 32 and 64 bits.
func ebpfOperationsAlong(t *testing.T, path ebpfPath, operations []ebpfOperation) {
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, o := range operations {
			t.Run(fmt.Sprintf("%s/%s/%d/%s", ebpfCPUName(path.extensions), path.name, bits, o.name), func(t *testing.T) {
				path.begin(t)
				build := func(b *n.Builder) {
					x, y := b.ParamBits(bits), b.ParamBits(bits)
					b.Return(b.CastUnsigned(o.build(b, x, y), 64))
				}
				b := n.NewBuilder()
				build(b)
				p, err := b.Finish()
				if err != nil {
					t.Skip(err)
				}
				// The optimized tier hands the minimum and maximum,
				// which the vector legalizer expands, to SSA.
				code := ebpfProgramWith(t, path, ebpfFuncOptions(), o.name == "mins" || o.name == "maxu", ebpfFunc{"entry", p})
				forms := ebpfCheckForms(t, code, path.extensions)
				if signed := strings.HasPrefix(o.name, "divs") || strings.HasPrefix(o.name, "rems"); signed && bits >= 32 && path.has("v4") && forms.sdiv+forms.smod == 0 {
					t.Errorf("no sdiv or smod with v4")
				}
				// A Stream of the same function gives the same code.
				want, err := compile.Lower(path.target(t), p, ebpfFuncOptions())
				if err != nil {
					t.Fatal(err)
				}
				u, err := ebpfStream(t, path, ebpfFuncOptions(), build)
				if err != nil {
					t.Fatalf("Stream: %v", err)
				}
				ebpfSameCode(t, u, want)
				failures := 0
				for _, xv := range ebpfPatterns {
					for _, yv := range ebpfPatterns {
						xv, yv := xv&(^uint64(0)>>(64-bits)), yv&(^uint64(0)>>(64-bits))
						want, err := irinterp.Run(p, []uint64{xv, yv}, nil)
						if err != nil {
							continue
						}
						got, err := runVM(code, 0, [5]uint64{xv, yv}, nil, 1<<20)
						if (err != nil || got != want.Lo) && failures < 4 {
							failures++
							t.Errorf("%#x, %#x: got %#x (%v), want %#x", xv, yv, got, err, want.Lo)
						}
					}
				}
			})
		}
	}
}

// TestEBPFCarries runs the carry operations, which the Builder makes only
// for 128-bit arithmetic, at each width along each path.
func TestEBPFCarries(t *testing.T) {
	for _, path := range ebpfPaths {
		for _, bits := range []uint8{8, 16, 32, 64} {
			for _, o := range []ir.Opcode{ir.OpCarryAdd, ir.OpBorrowSub, ir.OpAddWithCarry, ir.OpSubWithBorrow} {
				t.Run(fmt.Sprintf("%s/%d/%v", path.name, bits, o), func(t *testing.T) {
					path.begin(t)
					p := &ir.Program{Result: 5, Instructions: []ir.Instruction{
						{Op: ir.OpParam, Bits: bits}, {Op: ir.OpParam, Bits: bits}, {Op: ir.OpParam, Bits: bits},
						{Op: o, Bits: bits, A: 0, B: 1, C: 2},
						{Op: ir.OpConst, Bits: bits, Imm: 0},
						{Op: ir.OpCastUnsigned, Bits: 64, A: 3},
					}}
					if o == ir.OpCarryAdd || o == ir.OpBorrowSub {
						p.Instructions[3].C = 0
					}
					code := ebpfProgram(t, path, ebpfFunc{"entry", p})
					failures := 0
					for _, xv := range ebpfPatterns {
						for _, yv := range ebpfPatterns {
							for _, cv := range []uint64{0, 1, 2, 3, ^uint64(0)} {
								mask := ^uint64(0) >> (64 - bits)
								args := []uint64{xv & mask, yv & mask, cv & mask}
								want, err := irinterp.Run(p, args, nil)
								if err != nil {
									t.Fatal(err)
								}
								got, err := runVM(code, 0, [5]uint64{args[0], args[1], args[2]}, nil, 1<<16)
								if (err != nil || got != want.Lo) && failures < 4 {
									failures++
									t.Errorf("%#x, %#x, %#x: got %#x (%v), want %#x", args[0], args[1], args[2], got, err, want.Lo)
								}
							}
						}
					}
				})
			}
		}
	}
}
