//go:build linux && arm64

package compile_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
	"golang.org/x/sys/cpu"
)

func TestARM64LSEProfileExecutesBothTiers(t *testing.T) {
	if !cpu.ARM64.HasATOMICS {
		t.Skip("host lacks LSE")
	}
	for _, tier := range atomicTiers {
		for _, lse := range []bool{false, true} {
			spec := compile.TargetSpec{Architecture: "arm64", Tier: tier, CPU: abi.CPUProfile{Level: "armv8.0-a"}}
			if lse {
				spec.CPU.Extensions = []string{"lse"}
			}
			target, err := compile.NewTarget(spec)
			if err != nil {
				t.Fatal(err)
			}
			for _, operation := range atomicOperations {
				for _, width := range []uint8{8, 16, 32, 64} {
					t.Run(fmt.Sprintf("tier%d/lse%v/%v/%d", tier, lse, operation, width), func(t *testing.T) {
						unit, err := compile.Lower(target, arm64AtomicInput(t, operation, width), compile.Func{ABI: abi.C})
						if err != nil {
							t.Fatal(err)
						}
						template, err := unit.Template()
						if err != nil {
							t.Fatal(err)
						}
						bytes, err := template.Bytes(nil)
						if err != nil {
							t.Fatal(err)
						}
						if len(bytes) != unit.Report().CodeBytes() {
							t.Fatal("encoded size differs from layout")
						}
						code, err := template.Bind(nil)
						if err != nil {
							t.Fatal(err)
						}
						defer code.Close()
						mask := ^uint64(0) >> (64 - width)
						for offset := uintptr(0); offset < 8; offset += uintptr(width / 8) {
							for _, success := range []bool{false, true} {
								memory := [3]uint64{0x0123456789abcdef, 0x89abcdef01234567, 0xfedcba9876543210}
								shift := offset * 8
								old := (memory[1] >> shift) & mask
								operand, replacement := uint64(0x123456789abcdef0)&mask, uint64(0xdeadbeef01234567)&mask
								if operation == ir.OpAtomicCompareSwap {
									operand = old
									if !success {
										operand ^= 1
									}
								}
								stored, write := atomicReference(operation, width, old, operand, replacement)
								want := memory
								if write {
									want[1] = want[1]&^(mask<<shift) | (stored&mask)<<shift
								}
								result, err := code.Call(execution.Words((*uint8)(unsafe.Add(unsafe.Pointer(&memory[1]), offset)), atomicArgument(width, operand), atomicArgument(width, replacement))...)
								runtime.KeepAlive(&memory)
								if err != nil {
									t.Fatal(err)
								}
								expected := old
								if operation == ir.OpAtomicStore {
									expected = 0
								}
								if uint64(result) != expected || memory != want {
									t.Fatalf("old %#x, want %#x; memory %#x, want %#x", result, expected, memory, want)
								}
							}
						}
					})
				}
			}
		}
	}
}

func TestARM64LSECASPreservesEarlierArithmetic(t *testing.T) {
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has flags kept across an LSE CAS (TODO.md)
	if !cpu.ARM64.HasATOMICS {
		t.Skip("host lacks LSE")
	}
	for _, tier := range atomicTiers {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier, CPU: abi.CPUProfile{Extensions: []string{"lse"}}})
		if err != nil {
			t.Fatal(err)
		}
		b := n.NewBuilderFor(target, compile.Func{ABI: abi.C})
		address, x, y := b.Param(), b.Param(), b.Param()
		sum := b.Add(x, y)
		b.AtomicCompareSwap(address, b.Const(5), b.Const(13))
		yes := b.NewLabel()
		b.Branch(b.Compare(sum, ir.BranchEqual, b.Const(0)), yes)
		b.Return(b.Const(99))
		b.Bind(yes)
		b.Return(b.Const(77))
		unit, err := b.Lower()
		if err != nil {
			t.Fatal(err)
		}
		if tier == compile.TierOptimized {
			listing, err := unit.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(listing, "adds ") || strings.Contains(listing, "cmp ") {
				t.Fatalf("CAS did not preserve the arithmetic branch flags:\n%s", listing)
			}
		}
		template, err := unit.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := template.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		defer code.Close()
		for _, c := range []struct{ x, y, want uint64 }{{1, ^uint64(0), 77}, {1, 1, 99}, {0, 0, 77}, {^uint64(0), ^uint64(0), 99}} {
			memory := uint64(5)
			got, err := code.Call(execution.Words(&memory, c.x, c.y)...)
			if err != nil || uint64(got) != c.want || memory != 13 {
				t.Fatalf("tier %d: %d + %d: got %d, memory %d, err %v", tier, c.x, c.y, got, memory, err)
			}
		}
	}
}

func TestARM64LSELiteralAndBranchLayout(t *testing.T) {
	if !cpu.ARM64.HasATOMICS {
		t.Skip("host lacks LSE")
	}
	for _, tier := range atomicTiers {
		for _, lse := range []bool{false, true} {
			spec := compile.TargetSpec{Architecture: "arm64", Tier: tier}
			if lse {
				spec.CPU.Extensions = []string{"lse"}
			}
			target, err := compile.NewTarget(spec)
			if err != nil {
				t.Fatal(err)
			}
			b := n.NewBuilderFor(target, compile.Func{ABI: abi.C})
			old := b.AtomicAdd(b.Param(), b.Const(1))
			value := b.FAdd(b.FFromUnsigned(old, 64), b.Float64(0.25))
			zero := b.NewLabel()
			b.Branch(b.Compare(old, ir.BranchEqual, b.Const(0)), zero)
			b.Return(b.FToUnsigned(value, 64))
			b.Bind(zero)
			b.Return(b.Const(77))
			unit, err := b.Lower()
			if err != nil {
				t.Fatal(err)
			}
			template, err := unit.Template()
			if err != nil {
				t.Fatal(err)
			}
			bytes, err := template.Bytes(nil)
			if err != nil || len(bytes) != unit.Report().CodeBytes() {
				t.Fatalf("literal layout: bytes %d, report %d, error %v", len(bytes), unit.Report().CodeBytes(), err)
			}
			code, err := template.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, input := range []uint64{0, 1, 2, 17} {
				memory := input
				want := input
				if input == 0 {
					want = 77
				}
				got, err := code.Call(execution.Words(&memory)...)
				if err != nil || uint64(got) != want || memory != input+1 {
					t.Fatalf("tier %d lse %v: got %d, memory %d, error %v", tier, lse, got, memory, err)
				}
			}
			code.Close()
		}
	}
}
