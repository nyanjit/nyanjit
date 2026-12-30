//go:build (linux && (386 || amd64 || arm64 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package foreign

import (
	"fmt"
	"runtime"
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

const wrapSupported = true

// wrapTarget is what wrapCode needs to know about the host target.
type wrapTarget struct {
	// callTarget holds fn's address for the call or the jump.
	callTarget backend.Register
	// general, float and vector map the registers a wrapper saves, when
	// fn's effect clobbers them and the C convention preserves them, to
	// their numbers: general registers with OpSpill, floating-point ones
	// (their low 64 bits) with OpSaveCFloat, ppc64le vector registers with
	// OpSaveCVector.
	general map[string]backend.Register
	float   map[string]backend.Register
	vector  map[string]backend.Register
	// condition are the condition fields one OpSaveCondition saves.
	condition []string
	// framed are the registers every wrapper frame restores itself: the
	// frame pointer of a frame record.
	framed []string
	// pushed map the registers a 386 frame pushes when fn's effect
	// clobbers them (FrameEnterSaved).
	pushed map[string]backend.Register
	// unrestorable are the registers no wrapper can restore for its
	// callers: the stack pointer and the thread and global pointers.
	unrestorable []string
	// floatCount sets the call's FP argument count (amd64 AL).
	floatCount bool
	// stackWords copies the argument words to the outgoing area (386).
	stackWords bool
	// frameBytes is the frame of slots spill words, the pushed registers
	// and a call.
	frameBytes func(slots int, pushed backend.RegisterSet) int
	// assemble encodes a wrapper's instructions, whose frame pushes pushed.
	assemble func(ins []machine.Instruction, pushed backend.RegisterSet) ([]byte, error)
}

// visitAll encodes ins with a, which takes PCs from SetPC, and the frame
// instructions with frame when it is not nil.
func visitAll(a interface {
	machine.Assembler
	SetPC(int)
	AssembledSize() int
	Bytes() []byte
	Err() error
}, ins []machine.Instruction, frame func(machine.Instruction) bool) ([]byte, error) {
	for _, i := range ins {
		a.SetPC(a.AssembledSize())
		if frame != nil && frame(i) {
			continue
		}
		if err := machine.Visit(i, a); err != nil {
			return nil, err
		}
	}
	if err := a.Err(); err != nil {
		return nil, err
	}
	return slices.Clone(a.Bytes()), nil
}

// wrapCode encodes the wrapper of fn (wrapInstructions) and returns it with
// its frame size.
func wrapCode(fn ForeignFunc) ([]byte, int, error) {
	t := hostWrapTarget()
	ins, pushed, frame, err := wrapInstructions(t, fn)
	if err != nil {
		return nil, 0, err
	}
	body, err := t.assemble(ins, pushed)
	return body, frame, err
}

// wrapInstructions returns the wrapper of fn for t: when fn's effect
// clobbers registers the C convention preserves, a frame that saves exactly
// those, the call of fn and the restores; otherwise a jump to fn.
func wrapInstructions(t wrapTarget, fn ForeignFunc) (ins []machine.Instruction, pushed backend.RegisterSet, frame int, err error) {
	var saves, floats, vectors, pushes []backend.Register
	condition, framed := false, false
	if fn.effect != nil {
		conventional, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: fn.sig})
		if err != nil {
			return nil, backend.RegisterSet{}, 0, fmt.Errorf("%w: %w", backend.ErrInvalidFunction, err)
		}
		for _, c := range []struct {
			declared, conventional []string
		}{
			{fn.effect.ClobberedRegisters, conventional.ClobberedRegisters},
			{fn.effect.ClobberedFPRegisters, conventional.ClobberedFPRegisters},
			{fn.effect.ClobberedSpecialRegisters, conventional.ClobberedSpecialRegisters},
		} {
			for _, name := range c.declared {
				r, general := t.general[name]
				pr, push := t.pushed[name]
				f, float := t.float[name]
				v, vector := t.vector[name]
				switch {
				case slices.Contains(t.unrestorable, name):
					return nil, backend.RegisterSet{}, 0, fmt.Errorf("foreign: a wrapper cannot restore %s, which fn's effect clobbers: %w", name, backend.ErrInvalidFunction)
				case slices.Contains(c.conventional, name):
					// The caller expects a C call to clobber it.
				case general:
					saves = appendOnce(saves, r)
				case push:
					pushes = appendOnce(pushes, pr)
				case float:
					floats = appendOnce(floats, f)
				case vector:
					vectors = appendOnce(vectors, v)
				case slices.Contains(t.condition, name):
					condition = true
				case slices.Contains(t.framed, name):
					framed = true
				default:
					return nil, backend.RegisterSet{}, 0, fmt.Errorf("foreign: a wrapper cannot restore %s, which fn's effect clobbers: %w", name, backend.ErrInvalidFunction)
				}
			}
		}
	}
	if len(saves)+len(floats)+len(vectors)+len(pushes) == 0 && !condition && !framed {
		return []machine.Instruction{
			{Op: machine.OpConst, A: t.callTarget, Imm: uint64(fn.address)},
			{Op: machine.OpJumpRegister, A: t.callTarget},
		}, backend.RegisterSet{}, 0, nil
	}
	type save struct {
		save, restore machine.Opcode
		register      backend.Register
		slot          int
	}
	var plan []save
	slot := 0
	for _, r := range saves {
		plan = append(plan, save{machine.OpSpill, machine.OpReload, r, slot})
		slot++
	}
	for _, r := range floats {
		plan = append(plan, save{machine.OpSaveCFloat, machine.OpRestoreCFloat, r, slot})
		slot++
	}
	if condition {
		plan = append(plan, save{machine.OpSaveCondition, machine.OpRestoreCondition, 0, slot})
		slot++
	}
	for _, r := range vectors {
		slot += slot & 1 // two aligned words
		plan = append(plan, save{machine.OpSaveCVector, machine.OpRestoreCVector, r, slot})
		slot += 2
	}
	pushed = backend.NewRegisterSet(pushes...)
	frame = t.frameBytes(slot, pushed)
	ins = []machine.Instruction{{Op: machine.OpFrameEnter, Imm: uint64(frame)}}
	for _, s := range plan {
		ins = append(ins, machine.Instruction{Op: s.save, A: s.register, Slot: s.slot})
	}
	if t.stackWords {
		// The argument words, from above the return address to the
		// outgoing area, through ECX.
		words := 0
		for _, w := range fn.sig.Params {
			words += (int(w.Bits) + 31) / 32
		}
		for i := range words {
			ins = append(ins,
				machine.Instruction{Op: machine.OpLoadIncoming, A: 1, Imm: uint64(4 + 4*i)},
				machine.Instruction{Op: machine.OpStoreOffset, A: 4, B: 1, Disp: uint64(4 * i), ByteOrder: op.ByteOrderNative})
		}
	}
	call := machine.Instruction{Op: machine.OpCallC}
	if t.floatCount {
		for _, w := range fn.sig.Params {
			if w.Kind == abi.WordFloat {
				call.Imm++
			}
		}
	}
	ins = append(ins, machine.Instruction{Op: machine.OpConst, A: t.callTarget, Imm: uint64(fn.address)}, call)
	for i := len(plan) - 1; i >= 0; i-- {
		ins = append(ins, machine.Instruction{Op: plan[i].restore, A: plan[i].register, Slot: plan[i].slot})
	}
	ins = append(ins, machine.Instruction{Op: machine.OpFrameLeave, Imm: uint64(frame)}, machine.Instruction{Op: machine.OpReturn})
	return ins, pushed, frame, nil
}

func appendOnce(list []backend.Register, r backend.Register) []backend.Register {
	if slices.Contains(list, r) {
		return list
	}
	return append(list, r)
}

// numbered maps prefix+n to number(n) for each n in ns.
func numbered(prefix string, number func(int) backend.Register, ns ...int) map[string]backend.Register {
	m := make(map[string]backend.Register, len(ns))
	for _, n := range ns {
		m[fmt.Sprintf("%s%d", prefix, n)] = number(n)
	}
	return m
}

// span returns the integers from first to last.
func span(first, last int) []int {
	var s []int
	for n := first; n <= last; n++ {
		s = append(s, n)
	}
	return s
}

func plain(n int) backend.Register { return backend.Register(n) }
