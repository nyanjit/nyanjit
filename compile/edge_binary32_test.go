package compile

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// Exercise layouts that ordinary allocation rarely chooses. Distinguish
// a register image from the zero-extended bits of the same binary32 value.
func TestBinary32DirectEdge(t *testing.T) {
	const gp, scratch, free = 5, 6, 7
	fp := backend.VectorRegister(4)
	for _, arch := range []string{"ppc64le", "loong64", "riscv64"} {
		target := newMachineTarget(mustTarget(t, TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		for _, tc := range []struct {
			name                     string
			ids, regs, slots         []int
			available                []physReg
			wantFP, wantGP, wantSlot int
		}{
			{"register-cycle", []int{0, 1}, []int{gp, int(fp)}, []int{-1, -1}, []physReg{gp, free}, 2, 1, 0},
			{"spill-cycle", []int{0, 1}, []int{gp, int(fp)}, []int{-1, -1}, []physReg{gp}, 2, 1, 0},
			{"in-place", []int{2, 3}, []int{-1, gp}, []int{0, -1}, []physReg{gp}, 0, 4, 3},
			{"in-place-fanout", []int{2, 3, 2}, []int{-1, gp, int(fp)}, []int{0, -1, -1}, []physReg{gp}, 3, 4, 3},
			{"in-place-cycle", []int{2, 0, 1}, []int{-1, gp, int(fp)}, []int{0, -1, -1}, []physReg{gp}, 2, 1, 3},
			{"in-place-scratch-save", []int{2, 4, 3}, []int{-1, -1, gp}, []int{0, 2, -1}, []physReg{scratch}, 0, 4, 3},
			{"integer-slot-to-fp", []int{4, 3}, []int{int(fp), gp}, []int{-1, -1}, []physReg{gp}, 5, 4, 0},
			{"fp-over-scratch", []int{0, 3}, []int{-1, gp}, []int{0, -1}, []physReg{gp}, 0, 4, 1},
		} {
			t.Run(arch+"/"+tc.name, func(t *testing.T) {
				homes := map[int]exportLocation{
					0: {Register: int(fp), Slot: -1, Float: true, Bits: 32},
					1: {Register: gp, Slot: -1, Bits: 32},
					2: {Register: -1, Slot: 0, Float: true, Bits: 32},
					3: {Register: scratch, Slot: -1, Bits: 32},
					4: {Register: -1, Slot: 1, Bits: 32},
				}
				entry := blockEntry{registers: tc.regs, slots: tc.slots}
				e := Emitter{blockOf: []int{0}, entries: []blockEntry{entry}, labelBits: [][]uint8{{32, 32, 32}}}
				plan, err := planDirectEdge(tc.ids, &entry, homes, edgeRegisterNumbers(nil, tc.available), scratch, binary32FloatHomesNotBits(target))
				if err != nil {
					t.Fatal(err)
				}
				if tc.name == "fp-over-scratch" && !plan.saveConversionScratch {
					t.Fatal("frame sizing omitted the live scratch register")
				}
				stream := &physicalEmitter{size: func(physicalInsn) int { return 4 }}
				check := newAllocationEdgeChecker(target, stream, tc.ids, homes, nil, tc.regs, tc.slots, []uint8{1, 1, 1})
				const base = 3
				slotsEnd := base + plan.slots
				if e.needsEdgeScratchSave(64, abi.StackPlatform, plan.saveConversionScratch, nil) {
					slotsEnd++
				}
				err = e.emitDirectEdge(stream, target, 0, tc.ids, homes, plan, tc.available, base, base+plan.slots, &registerWrites{})
				if err != nil {
					t.Fatal(err)
				}
				if err := check.end(); err != nil {
					t.Fatal(err)
				}
				// Negative tokens are native FP images. Only a 32-bit cross-bank
				// move converts them to or from integer bits.
				regs := map[physReg]int{fp: -1, gp: 2, scratch: 4}
				slots := map[int]int{0: -3, 1: 5}
				code := stream.machineStream().Instructions()
				for _, p := range code {
					if p.Slot >= slotsEnd || p.Slot < 0 {
						t.Fatalf("unreserved slot %d in %+v", p.Slot, plan)
					}
					switch p.Op {
					case machine.OpMove, machine.OpFloatMove:
						v := regs[p.B]
						if p.Bits == 32 && backend.IsVectorRegister(p.A) != backend.IsVectorRegister(p.B) {
							v = -v
						}
						regs[p.A] = v
					case machine.OpSpill, machine.OpFloatSpill:
						slots[p.Slot] = regs[p.A]
					case machine.OpReload, machine.OpFloatReload:
						regs[p.A] = slots[p.Slot]
					default:
						t.Fatalf("unexpected op %v", p.Op)
					}
				}
				if tc.name == "in-place-scratch-save" && slots[2] != 5 {
					t.Fatalf("second overflow slot = %d, want 5", slots[2])
				}
				if regs[gp] != tc.wantGP || tc.wantFP != 0 && regs[fp] != -tc.wantFP || tc.wantSlot != 0 && slots[0] != tc.wantSlot {
					t.Fatalf("GP=%d FP=%d slot=%d, want %d %d %d", regs[gp], regs[fp], slots[0], tc.wantGP, -tc.wantFP, tc.wantSlot)
				}
			})
		}
	}
}
