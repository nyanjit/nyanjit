package arm64

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
)

func LiteralSize(ins machine.Instruction) int {
	if ins.Op == machine.OpLiteralData {
		return len(ins.Data)
	}
	if ins.Op != machine.OpLiteralLoad && ins.Op != machine.OpLiteralAddress || !validInstructionRegisters(&ins) {
		return 0
	}
	if ins.Op == machine.OpLiteralAddress {
		if ins.Long {
			return 8
		}
		return 4
	}
	if ins.Long {
		return 20
	}
	return 4
}

// literalAddressFarLimit bounds the long form's distance: ADR adds the low 12
// bits and ADD or SUB (immediate, LSL #12) up to 4095 pages.
const literalAddressFarLimit = 4095 << 12

// literalAddressPlan forms OpLiteralAddress: ADR within ±1 MiB, or ADR and
// ADD/SUB with LSL #12 within about ±16 MiB. Both are relative to the code
// itself, so the address is right wherever the code is placed, and both
// write only X(A): the long form must not touch X16, which holds an outbound
// call's target while arguments are placed.
func literalAddressPlan(ins machine.Instruction, pc int, text bool) (concretePlan, error) {
	if pc < 0 || ins.Disp > math.MaxInt64 {
		return concretePlan{}, backend.ErrBackendLimit
	}
	if !validGeneralRegisters(ins.A) || ins.A == 31 {
		return concretePlan{}, machine.ErrUnsupportedOperation
	}
	delta := int64(ins.Disp) - int64(pc)
	a := uint32(ins.A)
	var p concretePlan
	if !ins.Long {
		if delta < -(1<<20) || delta >= 1<<20 {
			return concretePlan{}, fmt.Errorf("arm64 literal address needs the far form: %w", backend.ErrBackendLimit)
		}
		u := uint32(delta)
		p.parts[0].word = 0x10000000 | (u&3)<<29 | (u>>2&0x7ffff)<<5 | a
		if text {
			p.parts[0].text = fmt.Sprintf("adr %s, %#x # literal", registerNameFor("X", a), ins.Disp)
		}
		p.n = 1
		return p, nil
	}
	if delta < -literalAddressFarLimit || delta > literalAddressFarLimit+4095 {
		return concretePlan{}, fmt.Errorf("arm64 literal address offset exceeds the long form's reach: %w", backend.ErrBackendLimit)
	}
	// delta = low + pages<<12 with low in [0, 4095]; SUB for a negative page
	// count.
	pages, sub := delta>>12, false
	if delta < 0 {
		pages, sub = (-delta+4095)>>12, true
	}
	low := delta - pages<<12
	if sub {
		low = delta + pages<<12
	}
	u := uint32(low)
	p.n = 2
	p.parts[0].word = 0x10000000 | (u&3)<<29 | (u>>2&0x7ffff)<<5 | a
	add, mnemonic := uint32(0x91400000), "add"
	if sub {
		add, mnemonic = 0xd1400000, "sub"
	}
	p.parts[1].word = add | uint32(pages)<<10 | a<<5 | a
	if text {
		p.parts[0].text = fmt.Sprintf("adr %s, %#x", registerNameFor("X", a), int64(pc)+low)
		p.parts[1].text = fmt.Sprintf("%s %s, %s, #%#x, lsl #12 # literal %#x", mnemonic, registerNameFor("X", a), registerNameFor("X", a), pages, ins.Disp)
	}
	return p, nil
}

// The far form uses the current PC plus a signed offset, avoiding assumptions
// about the mapping's page alignment. Byte and text visitors share this plan.
func literalPlan(ins machine.Instruction, pc int, text bool) (concretePlan, error) {
	if pc < 0 || ins.Disp > math.MaxInt64 {
		return concretePlan{}, backend.ErrBackendLimit
	}
	delta := int64(ins.Disp) - int64(pc)
	if delta%4 != 0 || !backend.IsVectorRegister(ins.A) || ins.Bits != 32 && ins.Bits != 64 && ins.Bits != 128 {
		return concretePlan{}, machine.ErrUnsupportedOperation
	}
	prefix, base, load := "D", uint32(0x5c000000), uint32(0xfd400000)
	if ins.Bits == 32 {
		prefix, base, load = "S", 0x1c000000, 0xbd400000
	}
	if ins.Bits == 128 {
		prefix, base, load = "Q", 0x9c000000, 0x3dc00000
	}
	n := uint32(backend.VectorNumber(ins.A))
	if !ins.Long {
		if delta < -(1<<20) || delta >= 1<<20 {
			return concretePlan{}, fmt.Errorf("arm64 literal needs a far load: %w", backend.ErrBackendLimit)
		}
		var p concretePlan
		p.parts[0].word = base | uint32(delta/4)&0x7ffff<<5 | n
		if text {
			p.parts[0].text = fmt.Sprintf("ldr %s, %#x # literal", registerNameFor(prefix, uint32(n)), ins.Disp)
		}
		p.n = 1
		return p, nil
	}
	if delta < math.MinInt32 || delta > math.MaxInt32 {
		return concretePlan{}, fmt.Errorf("arm64 literal offset exceeds signed 32 bits: %w", backend.ErrBackendLimit)
	}
	u := uint32(delta)
	var p concretePlan
	p.n = 5
	p.parts[0].word = 0x10000010
	p.parts[1].word = 0x52800011 | (u&0xffff)<<5
	p.parts[2].word = 0x72a00011 | (u>>16)<<5
	p.parts[3].word = 0x8b31c210
	p.parts[4].word = load | 16<<5 | n
	if text {
		p.parts[0].text = "adr X16, ."
		p.parts[1].text = fmt.Sprintf("movz W17, #%#x", u&0xffff)
		p.parts[2].text = fmt.Sprintf("movk W17, #%#x, lsl #16", u>>16)
		p.parts[3].text = "add X16, X16, W17, sxtw"
		p.parts[4].text = fmt.Sprintf("ldr %s, [X16] # literal %#x", registerNameFor(prefix, uint32(n)), ins.Disp)
	}
	return p, nil
}
func (e *ByteAssembler) Literal(ins machine.Instruction) error {
	if !e.require(ins.Op == machine.OpLiteralLoad || ins.Op == machine.OpLiteralData || ins.Op == machine.OpLiteralAddress) {
		return e.err
	}
	if !e.require((validInstructionRegisters(&ins))) {
		return e.err
	}

	if ins.Op == machine.OpLiteralData {
		if len(ins.Data)%4 != 0 {
			return machine.ErrUnsupportedOperation
		}
		for i := 0; i < len(ins.Data); i += 4 {
			e.words = append(e.words, binary.LittleEndian.Uint32(ins.Data[i:]))
		}
		return nil
	}
	if ins.Op == machine.OpLiteralAddress {
		return e.literalAddress(ins)
	}
	plan, err := literalPlan(ins, e.pc, false)
	if err != nil {
		return err
	}
	for _, i := range plan.parts[:plan.n] {
		e.words = append(e.words, i.word)
	}
	return nil
}

// literalAddress encodes OpLiteralAddress. It is apart from Literal's load
// path, which copies its plan once.
func (e *ByteAssembler) literalAddress(ins machine.Instruction) error {
	plan, err := literalAddressPlan(ins, e.pc, false)
	if err != nil {
		return err
	}
	for _, i := range plan.parts[:plan.n] {
		e.words = append(e.words, i.word)
	}
	return nil
}
func (e *TextAssembler) Literal(ins machine.Instruction) error {
	if err := e.validErr(func(enc *ByteAssembler) error { return enc.Literal(ins) }); err != nil {
		return err
	}
	if ins.Op == machine.OpLiteralData {
		e.lines = append(e.lines, fmt.Sprintf("%04x  .byte % x", e.pc, ins.Data))
		e.pc += len(ins.Data)
		return nil
	}
	var plan concretePlan
	var err error
	if ins.Op == machine.OpLiteralAddress {
		plan, err = literalAddressPlan(ins, e.pc, true)
	} else {
		plan, err = literalPlan(ins, e.pc, true)
	}
	if err != nil {
		return err
	}
	for _, i := range plan.parts[:plan.n] {
		e.line("%s", i.text)
	}
	return nil
}
