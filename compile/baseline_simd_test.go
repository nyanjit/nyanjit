package compile_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestBaselineNativeVectorsReportNative checks that the baseline tier
// lowers a straight-line vector program's pieces natively on arm64, amd64,
// loong64 and ppc64le, and lane by lane on the other targets and under the
// allocation checker; and that the optimized tier lowers them natively on
// every target but riscv64, ppc64le through the engine.
func TestBaselineNativeVectorsReportNative(t *testing.T) {
	t.Run("ignored result", checkMaskIgnoredResult)
	p := vectorAddProgram()
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "ppc64le", "loong64"} {
			spec := compile.TargetSpec{Architecture: arch, Tier: tier}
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
			want := arch != "386" && arch != "riscv64" && !compile.AllocationCheckEnabled
			if tier == compile.TierOptimized {
				want = arch != "riscv64" && (arch != "ppc64le" || !compile.AllocationCheckEnabled)
			}
			if (native != 0) != want {
				t.Errorf("%v %s: %d native vector operations, want native %v", tier, arch, native, want)
			}
		}
	}
}

// TestBaselinePPC64VectorMultiply checks that the engine multiplies 64-bit
// lanes with vmulld on POWER10 and lane by lane before it.
func TestBaselinePPC64VectorMultiply(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes vectors")
	}
	t2 := ir.Vec(2, 64)
	ins := []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpVLoad, Type: t2, Bits: 64, A: 0},
		{Op: ir.OpMul, Type: t2, Bits: 64, A: 1, B: 1},
		{Op: ir.OpVStore, Type: t2, Bits: 64, A: 0, B: 2},
		{Op: ir.OpConst},
	}
	p, err := ir.Seal(&ir.Program{Instructions: ins, Result: len(ins) - 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, level := range []string{"power8", "power9", "power10"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Tier: compile.TierBaseline, CPU: abi.CPUProfile{Level: level}})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		var mul abi.VectorLowering
		for _, o := range u.Report().VectorOperations() {
			if ir.Opcode(o.Operation) == ir.OpMul {
				mul = o.Lowering
			}
		}
		if want := level == "power10"; strings.Contains(listing, "vmulld") != want || (mul == abi.Native) != want {
			t.Errorf("%s: multiply lowered %v, vmulld in the listing %v, want %v", level, mul, strings.Contains(listing, "vmulld"), want)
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
	p, err := ir.Seal(&ir.Program{Instructions: ins, Result: len(ins) - 1})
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
	scalar, err := ir.Seal(&ir.Program{Instructions: ins, Result: v})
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

// TestBaselinePPC64VectorsAvoidSavedVMX checks that ppc64le vectors, held
// in VMX registers, stay out of v20-v31, which C callees preserve in full,
// however many are live, and that the report names the VMX registers they
// write. The temporaries v0 and v1 are always among them.
func TestBaselinePPC64VectorsAvoidSavedVMX(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes vectors")
	}
	t4 := ir.Vec(4, 32)
	for _, level := range []string{"power8", "power9", "power10"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Tier: compile.TierBaseline, CPU: abi.CPUProfile{Level: level}})
		if err != nil {
			t.Fatal(err)
		}
		for _, live := range []int{4, 17, 24, 40} {
			ins := []ir.Instruction{{Op: ir.OpParam}}
			vectors := make([]int, live)
			for i := range vectors {
				ins = append(ins, ir.Instruction{Op: ir.OpConst, Imm: uint64(16 * i)}, ir.Instruction{Op: ir.OpAdd, A: 0, B: len(ins)})
				ins = append(ins, ir.Instruction{Op: ir.OpVLoad, Type: t4, Bits: 32, A: len(ins) - 1})
				vectors[i] = len(ins) - 1
			}
			v := vectors[0]
			for _, x := range vectors[1:] {
				ins = append(ins, ir.Instruction{Op: ir.OpAdd, Type: t4, Bits: 32, A: v, B: x})
				v = len(ins) - 1
			}
			for _, x := range vectors {
				ins = append(ins, ir.Instruction{Op: ir.OpXor, Type: t4, Bits: 32, A: v, B: x})
				v = len(ins) - 1
			}
			ins = append(ins, ir.Instruction{Op: ir.OpVStore, Type: t4, Bits: 32, A: 0, B: v}, ir.Instruction{Op: ir.OpConst})
			p, err := ir.Seal(&ir.Program{Instructions: ins, Result: len(ins) - 1})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s, %d live: %v", level, live, err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			for n := 20; n < 32; n++ {
				for _, name := range []string{fmt.Sprintf("v%d,", n), fmt.Sprintf("v%d\n", n), fmt.Sprintf("vs%d,", 32+n), fmt.Sprintf("vs%d\n", 32+n)} {
					if strings.Contains(listing, name) {
						t.Errorf("%s, %d live: the listing uses the callee-saved %s", level, live, strings.TrimRight(name, ",\n"))
					}
				}
			}
			clobbered := u.Report().ClobberedFPRegisters()
			for _, name := range []string{"V0", "V1", "V3"} {
				if !slices.Contains(clobbered, name) {
					t.Errorf("%s, %d live: ClobberedFPRegisters %v lacks %s", level, live, clobbered, name)
				}
			}
		}
	}
}

// TestPPC64VectorInfo checks that VectorInfo describes ppc64le's VSX, which
// the engine lowers, that the report agrees with it, and that
// VectorsRequire("vsx") enables it while VectorsOff and other extensions do
// not.
func TestPPC64VectorInfo(t *testing.T) {
	for _, level := range []string{"power8", "power10"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", CPU: abi.CPUProfile{Level: level}})
		if err != nil {
			t.Fatal(err)
		}
		info := target.Vectors()
		if info.PreferredBits != 128 || !slices.Equal(info.Features, []string{"vsx"}) {
			t.Errorf("%s: PreferredBits %d, Features %v", level, info.PreferredBits, info.Features)
		}
		mul64 := abi.Scalarized
		if level == "power10" {
			mul64 = abi.Native
		}
		for _, c := range []struct {
			op   ir.Opcode
			t    ir.Type
			want abi.VectorLowering
		}{
			{ir.OpAdd, ir.Vec(4, 32), abi.Native},
			{ir.OpAdd, ir.Vec(8, 32), abi.Split},
			{ir.OpShiftRightArithmetic, ir.Vec(8, 16), abi.Expanded},
			{ir.OpMul, ir.Vec(2, 64), mul64},
			{ir.OpMul, ir.Vec(16, 8), abi.Scalarized},
			{ir.OpVCompare, ir.Vec(16, 8), abi.Scalarized},
			{ir.OpVShuffle, ir.Vec(16, 8), abi.Scalarized},
		} {
			if got := info.Lowering(c.op, c.t, ir.BranchEqual); got != c.want {
				t.Errorf("%s: Lowering(%v, %v) = %v, want %v", level, c.op, c.t, got, c.want)
			}
		}
	}
	p := vectorAddProgram()
	for _, c := range []struct {
		policy compile.VectorPolicy
		native bool
	}{
		{compile.VectorsAuto(), true},
		{compile.VectorsRequire("vsx"), true},
		{compile.VectorsOff(), false},
	} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Tier: tier, Vectors: c.policy})
			if err != nil {
				t.Fatalf("%v: %v", c.policy, err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			info := target.Vectors()
			for _, o := range u.Report().VectorOperations() {
				if want := info.Lowering(ir.Opcode(o.Operation), o.Type); c.native && !compile.AllocationCheckEnabled && o.Lowering != want {
					t.Errorf("%v %v: %v of %v lowered %v, VectorInfo says %v", c.policy, tier, ir.Opcode(o.Operation), o.Type, o.Lowering, want)
				}
				if !c.native && o.Lowering != abi.Scalarized {
					t.Errorf("%v %v: %v lowered %v", c.policy, tier, ir.Opcode(o.Operation), o.Lowering)
				}
			}
		}
	}
	if _, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Vectors: compile.VectorsRequire("lsx")}); err == nil {
		t.Error(`VectorsRequire("lsx") accepted on ppc64le`)
	}
	if _, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Vectors: compile.VectorsRequire("vsx")}); err == nil {
		t.Error(`VectorsRequire("vsx") accepted on arm64`)
	}
}

// TestBaselineVectorTemporariesReported checks that the report lists the
// temporaries of a native shuffle and of mask packing beyond the engine's
// FP scratch register: V30 on arm64, F0 (vr0) on loong64.
func TestBaselineVectorTemporariesReported(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes vectors")
	}
	t16 := ir.Vec(16, 8)
	load := []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpVLoad, Type: t16, Bits: 8, A: 0},
		{Op: ir.OpConst, Imm: 16},
		{Op: ir.OpAdd, A: 0, B: 2},
		{Op: ir.OpVLoad, Type: t16, Bits: 8, A: 3},
	}
	shuffle := append(slices.Clone(load),
		ir.Instruction{Op: ir.OpVShuffle, Type: t16, Bits: 8, A: 1, B: 4, Data: []byte{0x0f, 0x18, 0x01, 0x1a, 0x03, 0x0a, 0x11, 0x03, 0x1c, 0x13, 0x05, 0x00, 0x17, 0x0e, 0x07, 0x12}},
		ir.Instruction{Op: ir.OpVStore, Type: t16, Bits: 8, A: 0, B: 5},
		ir.Instruction{Op: ir.OpConst})
	mask := append(slices.Clone(load),
		ir.Instruction{Op: ir.OpVCompare, Type: ir.Mask(16), Bits: 8, A: 1, B: 4, Imm: uint64(ir.BranchBelow)},
		ir.Instruction{Op: ir.OpVMaskBits, Bits: 64, A: 5})
	for name, ins := range map[string][]ir.Instruction{"shuffle": shuffle, "mask bits": mask} {
		p, err := ir.Seal(&ir.Program{Instructions: ins, Result: len(ins) - 1})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for arch, temp := range map[string]string{"arm64": "V30", "loong64": "F0"} {
			spec := compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}
			if arch == "loong64" {
				spec.CPU = abi.CPUProfile{Extensions: []string{"lsx"}}
			}
			target, err := compile.NewTarget(spec)
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, p, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatalf("%s %s: %v", arch, name, err)
			}
			if got := u.Report().ClobberedFPRegisters(); !slices.Contains(got, temp) {
				t.Errorf("%s %s: clobbered FP registers %v, want %s among them", arch, name, got, temp)
			}
		}
	}
}

// TestBaselineUnpackPerBlock checks that a native vector unpacked to lanes
// in one branch is unpacked again where it is used after the join: lanes
// extracted in a block that does not dominate the use are invalid IR. On
// amd64 an unsigned minimum of 64-bit lanes is lowered lane by lane.
func TestBaselineUnpackPerBlock(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker scalarizes vectors")
	}
	t2 := ir.Vec(2, 64)
	b := n.NewBuilder()
	base, flag := b.ParamNative(), b.ParamNative()
	x, y := b.VLoad(t2, base), b.VLoad(t2, b.Add(base, b.ConstNative(16)))
	other, join := b.NewLabel(), b.NewLabel()
	b.Branch(b.IsZero(flag), other)
	b.VStore(base, b.MinUnsigned(x, y))
	b.Jump(join)
	b.Bind(other)
	b.VStore(base, b.Add(x, y))
	b.Bind(join)
	b.VStore(b.Add(base, b.ConstNative(32)), b.MinUnsigned(x, y))
	b.Return(b.ConstNative(0))
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(target, p, compile.Func{ABI: abi.C}); err != nil {
			t.Errorf("%v: %v", tier, err)
		}
	}
}

// A jump or tail call can leave an arbitrary ID in Result. Naming a mask
// there must not force a local vector compare to be scalarized.
func checkMaskIgnoredResult(t *testing.T) {
	for _, tail := range []bool{false, true} {
		pb := ir.NewProgramBuilder()
		b := pb.Entry()
		addr := pb.Param(b, abi.Word{Bits: 64})
		v := pb.Append(b, ir.Instruction{Op: ir.OpVLoad, Type: ir.Vec(4, 32), Bits: 32, A: addr})
		mask := pb.Append(b, ir.Instruction{Op: ir.OpVCompare, Type: ir.Mask(4), Bits: 32, A: v, B: v, Imm: uint64(ir.BranchEqual)})
		bits := pb.Append(b, ir.Instruction{Op: ir.OpVMaskBits, Bits: 8, A: mask})
		if tail {
			pb.TailCall(b, addr, bits)
		} else {
			end := pb.NewBlock(ir.Scalar(8))
			pb.Jump(b, end, bits)
			pb.Return(end, pb.BlockParam(end, 0))
		}
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		q := p.Clone()
		q.Control.Steps[1].Result = mask
		modified, err := ir.SealOwned(q)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			spec := compile.TargetSpec{Architecture: "arm64", Tier: tier}
			f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}
			code := func(program ir.Input) []byte {
				t.Helper()
				u, err := lowerUnit(program, spec, f)
				if err != nil {
					t.Fatal(err)
				}
				if tier == compile.TierBaseline && !compile.AllocationCheckEnabled {
					if !slices.ContainsFunc(u.Report().VectorOperations(), func(op abi.VectorOperation) bool {
						return op.Position == mask && op.Operation == uint8(ir.OpVCompare) && op.Lowering == abi.Native
					}) {
						t.Fatalf("tail %t: expected a native vector comparison", tail)
					}
				}
				tmpl, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				data, err := tmpl.Bytes(nil)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			want, got := code(p), code(modified)
			if !slices.Equal(want, got) {
				t.Errorf("tail %t tier %v: ignored Result changed code (%d vs %d bytes)", tail, tier, len(want), len(got))
			}
		}
	}
}
