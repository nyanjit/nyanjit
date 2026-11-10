package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestAMD64EmitterCachesDetachedCPUProfile(t *testing.T) {
	// A fresh, unshared target: the test mutates the options afterwards.
	options := uncheckedTarget(TargetSpec{Architecture: "amd64", CPU: abi.CPUProfile{Extensions: []string{"bmi2"}}}).options(Func{})
	emitter := new(physicalEmitter)
	initAMD64MachineEmitter(emitter, options)
	i := physicalInsn{Op: machine.OpShift, Arithmetic: ir.OpRotateRight, Bits: 64, A: 3, B: 5, Imm: 7}
	size := emitter.size(i)
	if emitter.modifiedFlags(i) != 0 || emitter.flagFacts(i).Modified != 0 {
		t.Fatal("BMI2 RORX must preserve flags")
	}
	options.CPU.Extensions[0] = "invalid"
	if emitter.size(i) != size || emitter.modifiedFlags(i) != 0 || emitter.flagFacts(i).Modified != 0 {
		t.Fatal("emitter re-resolved a mutable caller profile during size/flag queries")
	}
	if n := testing.AllocsPerRun(100, func() {
		emitter.flagFacts(i)
		emitter.modifiedFlags(i)
	}); n != 0 {
		t.Fatalf("cached flag queries allocate %g times", n)
	}
}

func TestARM64BaselineCPURebindAcrossLeases(t *testing.T) {
	e := &baselineEngine{arch: arm64BaselineArch{}}
	p := bPhys{k: pkOp, sub: uint8(ir.OpAtomicAdd), w: 64, a: 0, b: 1, c: 2}
	for _, lse := range []bool{false, true, false, true} {
		e.reset()
		profile := abi.CPUProfile{Level: "armv8.0-a"}
		if lse {
			profile.Extensions = []string{"lse"}
		}
		e.options = uncheckedTarget(TargetSpec{Architecture: "arm64", CPU: profile}).options(Func{ABI: abi.C})
		e.m = e.arch.model(e.options)
		e.emit.bindARM64CPU(e)
		size := e.arch.size(e, &p)
		encoder := e.arch.encoder(e, false)
		if _, err := e.arch.encode(e, encoder, []bPhys{p}, 0, nil); err != nil {
			t.Fatal(err)
		}
		if size != encoder.AssembledSize() || (size == 4) != lse {
			t.Fatalf("LSE %v: measured %d, encoded %d", lse, size, encoder.AssembledSize())
		}
		// Sizing resets its encoder repeatedly within the same lease.
		if next := e.arch.size(e, &p); next != size {
			t.Fatalf("sizer Reset lost CPU contract: %d -> %d", size, next)
		}
	}
}

func TestLoweringKeepsValidatedCPUAfterDetachingFeatures(t *testing.T) {
	for _, lse := range []bool{false, true} {
		request := abi.CPUProfile{Level: "armv8.0-a"}
		if lse {
			request.Extensions = []string{"lse"}
		}
		resolved, err := NewTarget(TargetSpec{Architecture: "arm64", CPU: request})
		if err != nil {
			t.Fatal(err)
		}
		o := resolved.resolved().options(Func{ABI: abi.C})
		cpu, err := emissionCPU(o, emitText)
		if err != nil {
			t.Fatal(err)
		}
		o.cpuBound = o.target.resolvedFor(o)
		// Lowering detaches its feature list; that must not trigger resolution
		// again or change the validated contract on subsequent fragment setups.
		o.Features = []string{"invalid-detached-feature"}
		o.CPU = abi.CPUProfile{Level: "invalid-detached-profile"}
		target := newMachineTarget(o).(*arm64Target)
		if target.profile != cpu {
			t.Fatal("machine target changed the validated CPU")
		}
		e := newMachineEmitter(o).(*physicalEmitter)
		if e.atomicKeepsFlags != lse {
			t.Fatal("emitter lost validated LSE selection")
		}
		i := machine.Instruction{Op: machine.OpAtomic, Arithmetic: ir.OpAtomicAdd, Bits: 64, A: 0, B: 1, C: 2}
		for _, kind := range []emissionKind{emitText, emitNative} {
			a := newMachineAssembler(o, kind)
			if err := machine.Visit(i, a.(machine.Assembler)); err != nil {
				t.Fatal(err)
			}
			if a.AssembledSize() != e.size(i) {
				t.Fatal("assembler CPU disagrees with emitter")
			}
		}
	}
}

func TestBaselineRegister31Views(t *testing.T) {
	if got := (riscv64BaselineArch{}).registerName(31); got != "X31" {
		t.Fatalf("RISC-V register 31: %q", got)
	}
	for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
		for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
			o := uncheckedTarget(TargetSpec{Architecture: "arm64"}).options(Func{ABI: flavor, Stack: StackPolicy{Practice: stack}})
			m := (arm64BaselineArch{}).model(o)
			if m.allocatable&regBit(31) != 0 || m.saved&regBit(31) != 0 {
				t.Fatal("ARM must never report an allocated register 31")
			}
			target := newMachineTarget(o)
			if target.RegisterName(31) != "SP/XZR" || target.Registers().Contains(31) {
				t.Fatal("ARM register 31 policy view")
			}
		}
	}
}
