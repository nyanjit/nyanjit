package compile_test

import (
	"fmt"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

func arm64AtomicInput(t *testing.T, operation ir.Opcode, width uint8) *ir.Program {
	t.Helper()
	b := n.NewBuilder()
	address, operand, replacement := b.ParamBits(64), b.ParamBits(width), b.ParamBits(width)
	var old n.Value
	switch operation {
	case ir.OpAtomicLoad:
		old = b.AtomicLoad(address, width)
	case ir.OpAtomicStore:
		b.AtomicStore(address, operand)
		old = b.Const(0)
	case ir.OpAtomicAdd:
		old = b.AtomicAdd(address, operand)
	case ir.OpAtomicAnd:
		old = b.AtomicAnd(address, operand)
	case ir.OpAtomicOr:
		old = b.AtomicOr(address, operand)
	case ir.OpAtomicXor:
		old = b.AtomicXor(address, operand)
	case ir.OpAtomicSwap:
		old = b.AtomicSwap(address, operand)
	case ir.OpAtomicCompareSwap:
		old = b.AtomicCompareSwap(address, operand, replacement)
	}
	b.Return(b.CastUnsigned(old, 64))
	return finishCrossAssembly(t, b)
}

func TestARM64LSEProfileControlsBothTiers(t *testing.T) {
	operations := []struct {
		op       ir.Opcode
		mnemonic string
		saving   int
	}{
		{ir.OpAtomicLoad, "ldar", 0}, {ir.OpAtomicStore, "stlr", 0},
		{ir.OpAtomicAdd, "ldaddal", 16}, {ir.OpAtomicAnd, "ldclral", 12},
		{ir.OpAtomicOr, "ldsetal", 16}, {ir.OpAtomicXor, "ldeoral", 16},
		{ir.OpAtomicSwap, "swpal", 12}, {ir.OpAtomicCompareSwap, "casal", 16},
	}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
			budget := 0
			if stack == abi.StackPlatform {
				budget = 65536
			}
			for _, operation := range operations {
				for _, width := range []uint8{8, 16, 32, 64} {
					t.Run(fmt.Sprintf("tier%d/stack%d/%v/%d", tier, stack, operation.op, width), func(t *testing.T) {
						input := arm64AtomicInput(t, operation.op, width)
						sizes := map[bool]int{}
						for _, lse := range []bool{false, true} {
							spec := compile.TargetSpec{Architecture: "arm64", Tier: tier, CPU: abi.CPUProfile{Level: "armv8.0-a"}}
							if lse {
								spec.CPU.Extensions = []string{"lse"}
							}
							target, err := compile.NewTarget(spec)
							if err != nil {
								t.Fatal(err)
							}
							unit, err := compile.Lower(target, input, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: stack, BytesAvailable: budget}})
							if err != nil {
								t.Fatal(err)
							}
							text, err := unit.Listing()
							if err != nil {
								t.Fatal(err)
							}
							if lse && !strings.Contains(text, operation.mnemonic) || !lse && operation.saving != 0 && (!strings.Contains(text, "ldaxr") || !strings.Contains(text, "stlxr")) {
								t.Fatalf("lse %v: wrong atomic expansion:\n%s", lse, text)
							}
							if unit.Report().CPU().Has("lse") != lse {
								t.Fatal("CPU report differs from emitted profile")
							}
							sizes[lse] = unit.Report().CodeBytes()
						}
						if got := sizes[false] - sizes[true]; got != operation.saving {
							t.Fatalf("code shrink %d bytes, want %d (%v)", got, operation.saving, sizes)
						}
					})
				}
			}
		}
	}
}
