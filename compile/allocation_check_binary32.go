//go:build nyanjit_alloc_check

package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// A raw 64-bit copy preserves the image even when it changes banks.
// Keep this property on locations, since two copies of the same SSA token
// can have different representations at the same time.
type binary32Image uint8

const (
	integerBits binary32Image = iota
	nativeImage
	invalidImage
)

type edgeImages struct {
	loong64 bool
	regs    [256]binary32Image
	slots   map[int]binary32Image
	homes   map[int]exportLocation
}

func (e *allocationEdgeChecker) seedImages(homes map[int]exportLocation) {
	// Keep this independent of the emitter's conversion predicate.
	arch := e.vm.target.Architecture()
	if homes == nil || (arch != "ppc64le" && arch != "loong64" && arch != "riscv64") {
		return
	}
	for _, id := range e.ids {
		h := homes[id]
		if h.Bits != 32 {
			continue
		}
		if e.images == nil {
			e.images = &edgeImages{loong64: arch == "loong64", slots: make(map[int]binary32Image), homes: homes}
		}
		if h.Constant {
			continue
		}
		if h.Register >= 0 {
			if backend.IsVectorRegister(physReg(h.Register)) {
				e.images.regs[h.Register] = nativeImage
			}
		} else if h.Float {
			e.images.slots[h.Slot] = nativeImage
		}
	}
}

func (s *edgeImages) step(p physicalInsn) {
	switch p.Op {
	case machine.OpMove, machine.OpFloatMove:
		image := s.regs[p.B]
		from, to := backend.IsVectorRegister(p.B), backend.IsVectorRegister(p.A)
		if p.Op == machine.OpFloatMove && p.Bits == 32 && from != to {
			switch {
			case from && image == nativeImage:
				image = integerBits
			case to && image == integerBits:
				image = nativeImage
			default:
				image = invalidImage
			}
		}
		s.regs[p.A] = image
	case machine.OpSpill, machine.OpFloatSpill:
		s.slots[p.Slot] = s.regs[p.A]
	case machine.OpReload, machine.OpFloatReload:
		s.regs[p.A] = s.slots[p.Slot]
		// FLD.S reads the low word. POWER and RISC-V use full-width
		// reloads even for a binary32 FP home.
		if s.loong64 && p.Op == machine.OpFloatReload && p.Bits == 32 {
			s.regs[p.A] = nativeImage
		}
	case machine.OpConst:
		s.regs[p.A] = integerBits
	case machine.OpLiteralLoad:
		s.regs[p.A] = integerBits
		if p.Bits == 32 && backend.IsVectorRegister(p.A) {
			s.regs[p.A] = nativeImage
		}
	}
}

func (e *allocationEdgeChecker) checkImages() error {
	s := e.images
	if s == nil {
		return nil
	}
	for i, id := range e.ids {
		if s.homes[id].Bits != 32 {
			continue
		}
		want, got := integerBits, s.slots[e.slots[i]]
		if r := e.registers[i]; r >= 0 {
			got = s.regs[r]
			if backend.IsVectorRegister(physReg(r)) {
				want = nativeImage
			}
		}
		if got != want {
			allocationCheckTotals.findings.Add(1)
			names := [...]string{"integer bits", "native FP image", "invalid conversion"}
			return fmt.Errorf("%w: %s label parameter %d from SSA v%d: binary32 requires %s, found %s", errAllocationCheck, e.vm.target.Architecture(), i, id, names[want], names[got])
		}
	}
	return nil
}

// A selected FP-to-integer copy promises zero-extended bits. A temporary
// carrying the raw FP image has no such obligation. Check the physical
// definition against the destination value, independently of the move's
// requested width.
func checkBinary32Extract(t machineTarget, value machineValue, id int, dst, src physReg, code []physicalInsn) error {
	if value.Class != backend.General || value.Bits != 32 {
		return nil
	}
	switch t.Architecture() {
	case "ppc64le", "loong64", "riscv64":
	default:
		return nil
	}
	if len(code) == 1 {
		p := &code[0]
		if p.Op == machine.OpFloatMove && p.Bits == 32 && p.A == dst && p.B == src && backend.IsVectorRegister(src) && !backend.IsVectorRegister(dst) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s SSA v%d: missing binary32 extraction from %s to %s", errAllocationCheck, t.Architecture(), id, t.RegisterName(src), t.RegisterName(dst))
}

// A control walk may still fall back after emitting a block. Publish
// findings only when the complete allocation succeeds.
type onlineImageCheck struct{ err error }

func (s *onlineSetup) checkExtract(start, id int, dst, src physReg) {
	if s.images.err == nil {
		code := s.emitter.(*physicalEmitter).machineStream().Instructions()
		s.images.err = checkBinary32Extract(s.target, s.program.Values[id], id, dst, src, code[start:])
	}
}
func (s *onlineSetup) imageError() error {
	if s.images.err != nil {
		allocationCheckTotals.findings.Add(1)
	}
	return s.images.err
}
