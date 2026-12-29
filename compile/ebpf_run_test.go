package compile_test

import (
	"fmt"
	"os"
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

// ebpfProgram lowers functions for tier, the first being the entry, and
// links them into one image; calls between them resolve to their starts.
func ebpfProgram(t *testing.T, tier compile.Tier, functions ...ebpfFunc) []byte {
	t.Helper()
	return ebpfProgramWith(t, tier, ebpfFuncOptions(), functions...)
}

// ebpfFuncOptions are the Func options eBPF code is lowered with.
func ebpfFuncOptions() compile.Func {
	return compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
}

// ebpfProgramWith is ebpfProgram with the Func options f.
func ebpfProgramWith(t *testing.T, tier compile.Tier, f compile.Func, functions ...ebpfFunc) []byte {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	var image []byte
	var relocations []machine.Relocation
	starts := map[string]uint64{}
	for _, fn := range functions {
		u, err := compile.Lower(target, fn.program, f)
		if err != nil {
			t.Fatalf("%s: %v", fn.name, err)
		}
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
			t.Fatalf("%s: %v", fn.name, err)
		}
		starts[fn.name] = ebpfImageBase + uint64(len(image))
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
	type operation struct {
		name  string
		build func(b *n.Builder, x, y n.Value) n.Value
	}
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
	for _, tier := range []compile.Tier{compile.TierOptimized} {
		for _, bits := range []uint8{8, 16, 32, 64} {
			for _, o := range operations {
				t.Run(fmt.Sprintf("%v/%d/%s", tier, bits, o.name), func(t *testing.T) {
					b := n.NewBuilder()
					x, y := b.ParamBits(bits), b.ParamBits(bits)
					b.Return(b.CastUnsigned(o.build(b, x, y), 64))
					p, err := b.Finish()
					if err != nil {
						t.Skip(err)
					}
					code := ebpfProgram(t, tier, ebpfFunc{"entry", p})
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
}
