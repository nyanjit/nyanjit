package compile_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestBaselineNativeVectorsReportNative checks that the baseline tier
// lowers a straight-line vector program's pieces natively on arm64, amd64
// and loong64, and lane by lane on the other targets and under the
// allocation checker.
func TestBaselineNativeVectorsReportNative(t *testing.T) {
	p := vectorAddProgram()
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "ppc64le", "loong64"} {
		spec := compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}
		if arch == "loong64" {
			// LSX is an optional extension of LA64 v1.0.
			spec.CPU = abi.CPUProfile{Extensions: []string{"lsx"}}
		}
		target, err := compile.NewTarget(spec)
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		native := 0
		for _, o := range u.Report().VectorOperations() {
			if o.Lowering == abi.Native {
				native++
			}
		}
		if want := (arch == "arm64" || arch == "amd64" || arch == "loong64") && !compile.AllocationCheckEnabled; (native != 0) != want {
			t.Errorf("%s: %d native vector operations, want native %v", arch, native, want)
		}
	}
}

// vectorAddProgram loads two 4x32 vectors from its parameter address,
// adds and xors them, stores the result and returns its lane 1: a program
// without control flow, as the native pieces need for now.
func vectorAddProgram() *ir.SealedProgram {
	t := ir.Vec(4, 32)
	ins := []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpConst, Imm: 16},
		{Op: ir.OpAdd, A: 0, B: 1},
		{Op: ir.OpVLoad, Type: t, Bits: 32, A: 0},
		{Op: ir.OpVLoad, Type: t, Bits: 32, A: 2},
	}
	x, y, v := 3, 4, 3
	for range 8 {
		ins = append(ins, ir.Instruction{Op: ir.OpAdd, Type: t, Bits: 32, A: v, B: y})
		v = len(ins) - 1
		ins = append(ins, ir.Instruction{Op: ir.OpXor, Type: t, Bits: 32, A: v, B: x})
		v = len(ins) - 1
	}
	ins = append(ins, ir.Instruction{Op: ir.OpVStore, Type: t, Bits: 32, A: 0, B: v},
		ir.Instruction{Op: ir.OpVExtract, Bits: 32, A: v, Imm: 1})
	ins = append(ins, ir.Instruction{Op: ir.OpCastUnsigned, A: len(ins) - 1})
	p, err := ir.Seal(&ir.Program{Arity: 1, Instructions: ins, Result: len(ins) - 1})
	if err != nil {
		panic(err)
	}
	return p
}

// TestBaselineEngineReuseAfterVectors checks that an engine that recorded
// vectors records the next function's scalars as scalars: a pooled
// engine's record storage keeps the old vector records' fields.
func TestBaselineEngineReuseAfterVectors(t *testing.T) {
	// Float operations take the engine's general lowering path, where a
	// vector record is told apart.
	ins := []ir.Instruction{{Op: ir.OpParam}, {Op: ir.OpParam}}
	v := 0
	for range 20 {
		ins = append(ins, ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: v, B: 1})
		v = len(ins) - 1
		ins = append(ins, ir.Instruction{Op: ir.OpFMul, Bits: 64, A: v, B: 0})
		v = len(ins) - 1
	}
	scalar, err := ir.Seal(&ir.Program{Arity: 2, Instructions: ins, Result: v})
	if err != nil {
		t.Fatal(err)
	}
	vectors := vectorAddProgram()
	for _, arch := range []string{"arm64", "amd64"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		listing := func(p *ir.SealedProgram) string {
			t.Helper()
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s: %v", arch, err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			return l
		}
		before := listing(scalar)
		for range 4 {
			listing(vectors)
			if after := listing(scalar); after != before {
				t.Fatalf("%s: the scalar program lowers differently after a vector one:\n%s\nwant\n%s", arch, after, before)
			}
		}
	}
}
