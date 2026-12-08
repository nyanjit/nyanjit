package compile

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
	targetppc64 "github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/ir"
)

// Frame values (ir.OpReturnAddress and ir.OpFrameAddress, docs/ir.md
// §4.10) are lowered by the baseline engine only, at both tiers, as checkpoints
// are: a program with one never takes the SSA pipeline (checkpoint.go).
// OpReturnAddress is allowed in every ABI and context; OpFrameAddress where
// checkpoints are (checkCheckpoints), since goroutine stacks move.
//
// Each becomes one physical record whose operand depends on the frame, which
// only finish knows: pkReturnAddress (sub 0: a <- the link register; sub 1:
// a <- the word at SP+imm) and pkFrameAddress (a <- SP+imm). finish fixes
// their operands once the frame is laid out (fixFrameValues) and sizes them
// again. With frame the frame bytes, 0 without a frame:
//   - arm64: the return address is X30 without a frame, else the LR the
//     prologue saved, at [SP+8] in the AAPCS64 frame record and at [SP] in
//     Go's layout; the CFA is SP+frame.
//   - amd64 and 386: the return address is the word at [SP+frame], below the
//     CFA, SP+frame+8 (4 on 386); the 386 frame includes its four pushes.
//   - riscv64 and loong64: the return address is X1 (R1) without a frame, and
//     in a loong64 frame that keeps R1 (no calls, not Go-managed), else the
//     RA the prologue saved at [SP]; the CFA is SP+frame.
//   - ppc64le: the return address is LR (MFLR) without a frame, else the LR
//     the prologue saved, at [SP+frame+16] in the ELFv2 frame of a C
//     function and at [SP] in Go's layout; the CFA is SP+frame.
//
// A function that calls has a frame that saves the link register, so the
// saved copy is read after any call; a function without a frame writes no
// link register, which the engine never allocates.

// isFrameValue reports whether o is a frame value operation.
func isFrameValue(o ir.Opcode) bool { return o == ir.OpReturnAddress || o == ir.OpFrameAddress }

// frameValue records OpReturnAddress or OpFrameAddress id (ins), which is
// a value of the native width.
func (e *baselineEngine) frameValue(id int, ins *ir.Instruction) error {
	// The record's width: native is the pointer width (native.go).
	bits := int(e.recs[id].bits)
	if bits != 32 && bits != 64 {
		return baselineInvalid(id, ins.Op, "%v needs the native width, 32 or 64 bits, not %d", ins.Op, bits)
	}
	if bits != 8*stackSlotBytes(e.target.architecture) {
		return fmt.Errorf("%v at value %d has %d bits on %s: %w", ins.Op, id, bits, e.target.architecture, ErrBackendLimit)
	}
	e.frameValues = true
	if ins.Op == ir.OpFrameAddress {
		e.frameAddress = true
	}
	return nil
}

// lowerFrameValue lowers OpReturnAddress or OpFrameAddress record i (r):
// its record's operand waits for the frame (fixFrameValues).
func (e *baselineEngine) lowerFrameValue(i uint32, r *bRec) {
	dst := e.def(i, bankGP, 0)
	k := pkReturnAddress
	if r.op == ir.OpFrameAddress {
		k = pkFrameAddress
	}
	e.put(bPhys{k: k, a: dst, w: r.bits})
	e.defined(i)
}

// fixFrameValues gives the pkReturnAddress and pkFrameAddress records of ps
// their operands for a frame of frame bytes opened in form (finish), and
// sizes them again.
func (e *baselineEngine) fixFrameValues(ps []bPhys, frame int, form uint8) error {
	word := uint64(stackSlotBytes(e.target.architecture))
	x86 := e.target.architecture == "amd64" || e.target.architecture == "386"
	// The return address: in the link register, or in the frame at imm.
	saved, at := frame > 0, uint64(0)
	switch e.target.architecture {
	case "amd64", "386":
		saved, at = true, uint64(frame)
	case "arm64":
		if form != 0 {
			at = 8 // the frame record's LR
		}
	case "loong64":
		// A leaf frame keeps R1 (loong64BaselineArch.size).
		saved = saved && (e.alloc.hasCall || e.options.ManagedCalls)
	case "ppc64le":
		if e.options.ABI == abi.C && !e.options.ManagedCalls {
			// The ELFv2 LR save word of the caller's frame.
			at = uint64(frame) + 16
		}
	}
	for i := range ps {
		p := &ps[i]
		switch p.k {
		case pkFrameAddress:
			p.imm = uint64(frame)
			if x86 {
				p.imm += word // the return address the call pushed
			}
		case pkReturnAddress:
			p.sub, p.imm = 0, 0
			if saved {
				p.sub, p.imm = 1, at
			}
		default:
			continue
		}
		p.sz = uint8(e.arch.size(e, p))
	}
	if e.emit.sizeErr {
		e.emit.sizeErr = false
		return fmt.Errorf("baseline: a frame value does not encode: %w", ErrBackendLimit)
	}
	return nil
}

// frameSlot returns the spill slot whose address, as SlotAddress forms it
// on a platform stack from base, the address of slot 0, is SP+offset.
func frameSlot(e *baselineEngine, offset, base uint64) (int, error) {
	if offset < base || (offset-base)%8 != 0 || e.options.Stack != abi.StackPlatform {
		return 0, fmt.Errorf("baseline: frame address SP+%d: %w", offset, ErrInvalidFunction)
	}
	return int((offset - base) / 8), nil
}

// stackPointerAssembler is an assembler that encodes OpStackPointer.
type stackPointerAssembler interface {
	Control(machine.Instruction) error
}

// encodeStackPointer writes SP to dst through a.
func encodeStackPointer(a any, dst backend.Register) error {
	c, ok := a.(stackPointerAssembler)
	if !ok {
		return fmt.Errorf("baseline: encoder %T has no stack pointer: %w", a, ErrInvalidFunction)
	}
	return c.Control(machine.Instruction{Op: machine.OpStackPointer, A: dst})
}

// frameValueAssembler is what encodeFrameValue needs of an arm64, riscv64
// or loong64 assembler.
type frameValueAssembler interface {
	stackPointerAssembler
	Move(backend.Register, backend.Register)
	LoadOffset(backend.Register, backend.Register, uint64)
	SlotAddress(backend.Register, int)
}

// encodeFrameValue encodes pkReturnAddress or pkFrameAddress record p on a
// target with a link register lr and stack pointer sp (arm64, riscv64,
// loong64): a move from lr or a load of the saved one, and SP itself or the
// address SlotAddress forms.
func encodeFrameValue(e *baselineEngine, a frameValueAssembler, p *bPhys, lr, sp backend.Register) error {
	dst := breg(p.a)
	if p.k == pkReturnAddress {
		if p.sub == 0 {
			a.Move(dst, lr)
		} else {
			a.LoadOffset(dst, sp, p.imm)
		}
		return nil
	}
	if p.imm == 0 {
		return encodeStackPointer(a, dst)
	}
	// Slot 0 is above the saved link register and the Go homes.
	slot, err := frameSlot(e, p.imm, uint64(8*(1+e.m.goHomes)))
	if err != nil {
		return err
	}
	a.SlotAddress(dst, slot)
	return nil
}

// x86FrameValueAssembler is what encodeX86FrameValue needs of an amd64 or
// 386 assembler.
type x86FrameValueAssembler interface {
	stackPointerAssembler
	LoadOffset(backend.Register, backend.Register, uint64)
	BinaryImmediateNoFlags(op.Opcode, uint8, backend.Register, backend.Register, uint64)
}

// encodeX86FrameValue encodes pkReturnAddress or pkFrameAddress record p on
// amd64 or 386, whose words are w bits: MOV dst, [SP+imm], or MOV dst, SP and
// LEA dst, [dst+imm]. Neither writes the flags.
func encodeX86FrameValue(a x86FrameValueAssembler, p *bPhys, dst backend.Register, w uint8) error {
	const sp = backend.Register(4) // RSP, ESP
	if p.k == pkReturnAddress {
		a.LoadOffset(dst, sp, p.imm)
		return nil
	}
	if err := encodeStackPointer(a, dst); err != nil {
		return err
	}
	if p.imm != 0 {
		a.BinaryImmediateNoFlags(op.OpAdd, w, dst, dst, p.imm)
	}
	return nil
}

// encodePPC64FrameValue encodes pkReturnAddress or pkFrameAddress record p
// on ppc64le: MFLR or LD from R1, and MR from R1 or the ADDI (ADDIS) that
// SlotAddress forms.
func encodePPC64FrameValue(e *baselineEngine, o *ppcOut, p *bPhys) error {
	dst := gr(p.a)
	if p.k == pkReturnAddress {
		if p.sub == 0 {
			o.emit(ppcI{Op: targetppc64.Mflr, A: dst})
		} else {
			o.expand(e, machine.Instruction{Op: machine.OpLoadOffset, A: dst, B: 1, Disp: p.imm})
		}
		return nil
	}
	if p.imm == 0 {
		o.expand(e, machine.Instruction{Op: machine.OpStackPointer, A: dst})
		return nil
	}
	slot, err := frameSlot(e, p.imm, ppc64SpillOffset)
	if err != nil {
		return err
	}
	o.expand(e, machine.Instruction{Op: machine.OpSlotAddress, A: dst, Slot: slot})
	return nil
}
