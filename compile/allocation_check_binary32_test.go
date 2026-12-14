//go:build nyanjit_alloc_check

package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/regalloc"
)

func TestAllocationCheckerBinary32Edge(t *testing.T) {
	fp := backend.VectorRegister(4)
	for _, arch := range []string{"ppc64le", "riscv64", "loong64"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		for _, tc := range []struct {
			name     string
			src, dst int
			width    uint8
			bad      bool
		}{
			{"extract", int(fp), 5, 32, false},
			{"raw-extract", int(fp), 5, 64, true},
			{"insert", 5, int(fp), 32, false},
			{"raw-insert", 5, int(fp), 64, true},
			{"spill-as-bits", -1, 5, 64, true},
			{"slot-alias", -1, -1, 0, true},
		} {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				e := &physicalEmitter{size: func(physicalInsn) int { return 4 }}
				home := exportLocation{Register: tc.src, Slot: -1, Float: tc.src != 5, Bits: 32}
				if tc.src < 0 {
					home.Slot = 0
				}
				ids, homes := []int{0}, map[int]exportLocation{0: home}
				regs, slots, words := []int{tc.dst}, []int{0}, []uint8{1}
				seed := newAllocationEdgeChecker(target, e, ids, homes, nil, regs, slots, words)
				seed.vm.values = seed.expected
				edge := newAllocationEdgeCheckerFromSnapshot(target, e, ids, homes, nil, regs, slots, words, &allocationSnapshot{state: *seed.vm})
				if tc.src >= 0 {
					emitHomeMove(e, tc.width, physReg(tc.dst), physReg(tc.src))
				} else if tc.dst >= 0 {
					emitHomeReload(e, physReg(tc.dst), 0)
				}
				err := edge.end()
				if tc.bad {
					if !allocationCheckFailure(err) || !strings.Contains(err.Error(), "binary32") {
						t.Fatalf("want binary32 finding, got %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

// Equal low bits are insufficient for an FP literal. The other branch
// materializes the same constant with the opposite width and must be ignored.
func TestAllocationCheckerBinary32Literal(t *testing.T) {
	fp := backend.VectorRegister(4)
	for _, arch := range []string{"ppc64le", "riscv64", "loong64"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		for _, bits := range []uint8{32, 64} {
			const value = 0x80000000
			e := &physicalEmitter{size: func(physicalInsn) int { return 4 }}
			homes := map[int]exportLocation{0: {Register: -1, Slot: -1, Constant: true, Immediate: value, Bits: 32}}
			edge := newAllocationEdgeChecker(target, e, []int{0}, homes, nil, []int{int(fp)}, []int{0}, []uint8{1})
			e.literalValue(fp, bits, value)
			if err := edge.catchUp(); err != nil {
				t.Fatal(err)
			}
			e.literalValue(fp, 96-bits, value)
			edge.skip()
			err := edge.end()
			if bits == 32 && err != nil || bits == 64 && (!allocationCheckFailure(err) || !strings.Contains(err.Error(), "binary32")) {
				t.Errorf("%s %d-bit literal: %v", arch, bits, err)
			}
		}
	}
}

// A raw extraction consumed only by integer instructions has no subsequent
// FP read at which the frame walk could diagnose the width mismatch.
func TestAllocationCheckerBinary32Extract(t *testing.T) {
	fp := backend.VectorRegister(4)
	for _, arch := range []string{"ppc64le", "riscv64", "loong64"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		for _, tc := range []struct {
			name        string
			bits, width uint8
			dst, src    physReg
			bad         bool
		}{
			{"single", 32, 32, 5, fp, false},
			{"double", 64, 64, 5, fp, false},
			{"raw", 32, 64, 5, fp, true},
			{"wrong-source", 32, 32, 5, backend.VectorRegister(3), true},
			{"wrong-result", 32, 32, 6, fp, true},
			{"omitted", 32, 0, 5, fp, true},
		} {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				c := allocationCheckTestVM(t)
				c.target = target
				c.program.Values = []machineValue{{Class: backend.Float, Bits: tc.bits}, {Class: backend.General, Bits: tc.bits}}
				c.pending = machineInstruction{Op: machine.SelectedFloatMove, A: 0, Dst: 1, Bits: tc.bits}
				c.inputRegs[0], c.inputCount = fp, 1
				c.regs[fp] = c.fresh()
				c.beginResult()
				if tc.width != 0 {
					emitHomeMove(c.emitter, tc.width, tc.dst, tc.src)
				}
				c.defined(1, regalloc.SingleRegister(5))
				s := onlineSetup{program: c.program, target: target, emitter: c.emitter}
				s.checkExtract(0, 1, 5, fp)
				for _, err := range []error{c.recordedError(), s.imageError()} {
					if tc.bad {
						if !allocationCheckFailure(err) || !strings.Contains(err.Error(), "binary32 extraction") {
							t.Fatalf("want extraction finding, got %v", err)
						}
					} else if err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}
