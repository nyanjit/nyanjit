package ppc64

import (
	"fmt"
	"strings"
)

// TextAssembler renders concrete POWER instructions without producing bytes.
type TextAssembler struct {
	text strings.Builder
	size int
	err  error // from OnesCount, which returns none
}

func NewTextAssembler() *TextAssembler      { return &TextAssembler{} }
func (e *TextAssembler) AssembledSize() int { return e.size }
func (e *TextAssembler) Text() string       { return e.text.String() }
func (e *TextAssembler) Visit(ins Instruction) error {
	if e.err != nil {
		return e.err
	}
	if _, err := Encode(ins); err != nil {
		return err
	}
	line := instructionText(ins)
	if ins.Record {
		if space := strings.IndexByte(line, ' '); space >= 0 {
			line = line[:space] + "." + line[space:]
		}
	}
	if ins.Symbol != "" {
		line += " # symbol " + ins.Symbol
	}
	fmt.Fprintf(&e.text, "  %04x: %s\n", ins.PC, line)
	e.size += 4
	return nil
}

func instructionText(ins Instruction) string {
	if text := atomicReservationText(ins); text != "" {
		return text
	}
	if text, ok := vectorText(ins); ok {
		return text
	}
	r := func(register uint8) string { return registerName(gpr, uint32(register)) }
	a, b, c := r(uint8(ins.A)), r(uint8(ins.B)), r(uint8(ins.C))
	three := func(name string) string { return fmt.Sprintf("%s %s, %s, %s", name, a, b, c) }
	logicalImmediate := func(name string) string { return fmt.Sprintf("%s %s, %s, %#x", name, a, b, ins.Imm) }
	memory := func(name string) string { return fmt.Sprintf("%s %s, %d(%s)", name, a, ins.Imm, b) }
	switch ins.Op {
	case Addi:
		if ins.B == 0 {
			return fmt.Sprintf("li %s, %d", a, ins.Imm)
		}
		return fmt.Sprintf("addi %s, %s, %d", a, b, ins.Imm)
	case Addis:
		if ins.B == 0 {
			return fmt.Sprintf("lis %s, %d", a, ins.Imm)
		}
		return fmt.Sprintf("addis %s, %s, %d", a, b, ins.Imm)
	case Ori:
		return logicalImmediate("ori")
	case Oris:
		return logicalImmediate("oris")
	case Xori:
		return logicalImmediate("xori")
	case Andi:
		return logicalImmediate("andi.")
	case Add:
		return three("add")
	case Adde:
		return three("adde")
	case Subfe:
		return fmt.Sprintf("subfe %s, %s, %s", a, c, b)
	case Addze:
		return fmt.Sprintf("addze %s, %s", a, b)
	case Subfze:
		return fmt.Sprintf("subfze %s, %s", a, b)
	case Subfic:
		return fmt.Sprintf("subfic %s, %s, %d", a, b, ins.Imm)
	case Addc:
		return three("addc")
	case Subfc:
		return fmt.Sprintf("subfc %s, %s, %s", a, c, b)
	case Addic:
		return fmt.Sprintf("addic %s, %s, %d", a, b, ins.Imm)
	case Mfxer:
		return fmt.Sprintf("mfxer %s", a)
	case Mcrxrx:
		return fmt.Sprintf("mcrxrx cr%d", ins.Imm)
	case Subf:
		return fmt.Sprintf("subf %s, %s, %s", a, c, b)
	case Mulhdu:
		return three("mulhdu")
	case Mulhwu:
		return three("mulhwu")
	case Mulhd:
		return three("mulhd")
	case Mulhw:
		return three("mulhw")
	case Mulld:
		return three("mulld")
	case Maddld:
		return fmt.Sprintf("maddld %s, %s, %s, %s", a, b, c, registerName(gpr, uint32(ins.D)))
	case And:
		return three("and")
	case Or:
		if ins.B == ins.C {
			return fmt.Sprintf("mr %s, %s", a, b)
		}
		return three("or")
	case Xor:
		return three("xor")
	case Rldicl:
		return fmt.Sprintf("rldicl %s, %s, %d, %d", a, b, ins.Shift, ins.Mask)
	case Rldicr:
		return fmt.Sprintf("rldicr %s, %s, %d, %d", a, b, ins.Shift, ins.Mask)
	case rldimi:
		return fmt.Sprintf("rldimi %s, %s, %d, %d", a, b, ins.Shift, ins.Mask)
	case Sld, Srd, Srad, Slw, Srw, Sraw:
		return three(map[Opcode]string{Sld: "sld", Srd: "srd", Srad: "srad", Slw: "slw", Srw: "srw", Sraw: "sraw"}[ins.Op])
	case Rldcl:
		return fmt.Sprintf("rldcl %s, %s, %s, %d", a, b, c, ins.Mask)
	case Rlwnm:
		return fmt.Sprintf("rlwnm %s, %s, %s, %d, %d", a, b, c, ins.Mask, ins.MaskEnd)
	case Rlwimi:
		return fmt.Sprintf("rlwimi %s, %s, %d, %d, %d", a, b, ins.Shift, ins.Mask, ins.MaskEnd)
	case Rlwinm:
		return fmt.Sprintf("rlwinm %s, %s, %d, %d, %d", a, b, ins.Shift, ins.Mask, ins.MaskEnd)
	case Sradi:
		return fmt.Sprintf("sradi %s, %s, %d", a, b, ins.Shift)
	case Brd:
		return fmt.Sprintf("brd %s, %s", a, b)
	case Brw:
		return fmt.Sprintf("brw %s, %s", a, b)
	case Brh:
		return fmt.Sprintf("brh %s, %s", a, b)
	case Extsb:
		return fmt.Sprintf("extsb %s, %s", a, b)
	case Extsh:
		return fmt.Sprintf("extsh %s, %s", a, b)
	case Extsw:
		return fmt.Sprintf("extsw %s, %s", a, b)
	case Ld:
		return memory("ld")
	case Std:
		return memory("std")
	case Lhz:
		return memory("lhz")
	case Lwz:
		return memory("lwz")
	case Sth:
		return memory("sth")
	case Stw:
		return memory("stw")
	case Lbz:
		return memory("lbz")
	case Stb:
		return memory("stb")
	case Stdu:
		return memory("stdu")
	case lbzx:
		return three("lbzx")
	case lhzx:
		return three("lhzx")
	case lwzx:
		return three("lwzx")
	case lhax:
		return three("lhax")
	case lwax:
		return three("lwax")
	case lha:
		return memory("lha")
	case lwa:
		return memory("lwa")
	case stbx:
		return three("stbx")
	case sthx:
		return three("sthx")
	case stwx:
		return three("stwx")
	case Ldx:
		return three("ldx")
	case Stdx:
		return three("stdx")
	case Ldbrx:
		return three("ldbrx")
	case Stdbrx:
		return three("stdbrx")
	case Stdux:
		return three("stdux")
	case Cmp, Cmpl, Cmpi, Cmpli:
		name := "cmp"
		if ins.Op == Cmpl || ins.Op == Cmpli {
			name += "l"
		}
		if ins.Bits == 64 {
			name += "d"
		} else {
			name += "w"
		}
		if ins.Op == Cmpi || ins.Op == Cmpli {
			return fmt.Sprintf("%si %s, %d", name, b, ins.Imm)
		}
		return fmt.Sprintf("%s %s, %s", name, b, c)
	case Isel:
		return fmt.Sprintf("isel %s, %s, %s, %d", a, b, c, ins.BI)
	case B:
		return fmt.Sprintf("b %#x", int64(ins.PC)+ins.Imm)
	case Bc:
		if ins.Link {
			return fmt.Sprintf("bcl %d, %d, %#x", ins.BO, ins.BI, int64(ins.PC)+ins.Imm)
		}
		if ins.BO == 16 || ins.BO == 18 {
			name := "bdnz"
			if ins.BO == 18 {
				name = "bdz"
			}
			return fmt.Sprintf("%s %#x", name, int64(ins.PC)+ins.Imm)
		}
		if ins.BO == 4 || ins.BO == 12 {
			name := ""
			switch ins.BI {
			case 0:
				if ins.BO == 12 {
					name = "blt"
				} else {
					name = "bge"
				}
			case 1:
				if ins.BO == 12 {
					name = "bgt"
				} else {
					name = "ble"
				}
			case 2:
				if ins.BO == 12 {
					name = "beq"
				} else {
					name = "bne"
				}
			}
			if name != "" {
				return fmt.Sprintf("%s %#x", name, int64(ins.PC)+ins.Imm)
			}
		}
		return fmt.Sprintf("bc %d, %d, %#x", ins.BO, ins.BI, int64(ins.PC)+ins.Imm)
	case stfs:
		return fmt.Sprintf("stfs %s, %d(%s)", registerName(fpr, uint32(ins.A)), ins.Imm, b)
	case lfsx, lfdx, stfsx, stfdx:
		name := map[Opcode]string{lfsx: "lfsx", lfdx: "lfdx", stfsx: "stfsx", stfdx: "stfdx"}[ins.Op]
		return fmt.Sprintf("%s %s, %s, %s", name, registerName(fpr, uint32(ins.A)), b, c)
	case Lfs:
		return fmt.Sprintf("lfs %s, %d(%s)", registerName(fpr, uint32(ins.A)), ins.Imm, registerName(gpr, uint32(ins.B)))
	case Fneg, Fabs:
		op := "fneg"
		if ins.Op == Fabs {
			op = "fabs"
		}
		return fmt.Sprintf("%s %s, %s", op, registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)))
	case Fmr:
		return fmt.Sprintf("fmr %s, %s", registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)))
	case Lfd:
		return fmt.Sprintf("lfd %s, %d(%s)", registerName(fpr, uint32(ins.A)), ins.Imm, b)
	case Stfd:
		return fmt.Sprintf("stfd %s, %d(%s)", registerName(fpr, uint32(ins.A)), ins.Imm, b)
	case Lvx:
		return fmt.Sprintf("lvx %s, %s, %s", registerName(vr, uint32(ins.A)), b, c)
	case Stvx:
		return fmt.Sprintf("stvx %s, %s, %s", registerName(vr, uint32(ins.A)), b, c)
	case Mfcr:
		return "mfcr " + a
	case Mtcrf:
		return fmt.Sprintf("mtcrf %#x, %s", ins.Imm, a)
	case Mtvsrd:
		return fmt.Sprintf("mtvsrd %s, %s", registerName(vsr, uint32(ins.A)), b)
	case Mfvsrd:
		return fmt.Sprintf("mfvsrd %s, %s", a, registerName(vsr, uint32(ins.B)))
	case Mfvsrwz:
		return fmt.Sprintf("mfvsrwz %s, %s", a, registerName(vsr, uint32(ins.B)))
	case Xxsldwi:
		return fmt.Sprintf("xxsldwi %s, %s, %s, %d", registerName(vsr, uint32(ins.A)), registerName(vsr, uint32(ins.B)), registerName(vsr, uint32(ins.C)), ins.Shift)
	case Xscvspdpn:
		return fmt.Sprintf("xscvspdpn %s, %s", registerName(vsr, uint32(ins.A)), registerName(vsr, uint32(ins.B)))
	case Xscvdpspn:
		return fmt.Sprintf("xscvdpspn %s, %s", registerName(vsr, uint32(ins.A)), registerName(vsr, uint32(ins.B)))
	case Frsp:
		return fmt.Sprintf("frsp %s, %s", registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)))
	case Fsqrt:
		name := "fsqrt"
		if ins.Bits == 32 {
			name += "s"
		}
		return fmt.Sprintf("%s %s, %s", name, registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)))
	case Fadd, Fsub, Fmul, Fdiv, Fmadd:
		name := map[Opcode]string{Fadd: "fadd", Fsub: "fsub", Fmul: "fmul", Fdiv: "fdiv", Fmadd: "fmadd"}[ins.Op]
		if ins.Bits == 32 {
			name += "s"
		}
		if ins.Op == Fmadd {
			return fmt.Sprintf("%s %s, %s, %s, %s", name, registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)), registerName(fpr, uint32(ins.C)), registerName(fpr, uint32(ins.D)))
		}
		return fmt.Sprintf("%s %s, %s, %s", name, registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)), registerName(fpr, uint32(ins.C)))
	case Mflr:
		return "mflr " + a
	case Mtlr:
		return "mtlr " + a
	case Mtctr:
		return "mtctr " + a
	case Bctr:
		return "bctr"
	case tableWord:
		return fmt.Sprintf(".long %#x", ins.Imm)
	case Bctrl:
		return "bctrl"
	case Sc:
		return "sc"
	case Neg:
		return fmt.Sprintf("neg %s, %s", a, b)
	case Divd, Divdu, Divw, Divwu, Modsd, Modud, Modsw, Moduw:
		return three(map[Opcode]string{Divd: "divd", Divdu: "divdu", Divw: "divw", Divwu: "divwu", Modsd: "modsd", Modud: "modud", Modsw: "modsw", Moduw: "moduw"}[ins.Op])
	case Mtvsrwa:
		return fmt.Sprintf("mtvsrwa %s, %s", registerName(vsr, uint32(ins.A)), b)
	case Mtvsrwz:
		return fmt.Sprintf("mtvsrwz %s, %s", registerName(vsr, uint32(ins.A)), b)
	case Fcfid, Fcfidu:
		name := map[Opcode]string{Fcfid: "fcfid", Fcfidu: "fcfidu"}[ins.Op]
		if ins.Bits == 32 {
			name += "s"
		}
		return fmt.Sprintf("%s %s, %s", name, registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)))
	case Fctidz, Fctiduz, Fctiwz, Fctiwuz:
		name := map[Opcode]string{Fctidz: "fctidz", Fctiduz: "fctiduz", Fctiwz: "fctiwz", Fctiwuz: "fctiwuz"}[ins.Op]
		return fmt.Sprintf("%s %s, %s", name, registerName(fpr, uint32(ins.A)), registerName(fpr, uint32(ins.B)))
	case Fcmpu:
		return fmt.Sprintf("fcmpu cr0, %s, %s", registerName(fpr, uint32(ins.B)), registerName(fpr, uint32(ins.C)))
	case Cror, Crnor:
		name := "cror"
		if ins.Op == Crnor {
			name = "crnor"
		}
		return fmt.Sprintf("%s %d, %d, %d", name, ins.A, ins.B, ins.C)
	case Blr:
		return "blr"
	case trap:
		return "trap"
	case dcbt:
		return fmt.Sprintf("dcbt 0, %s", registerName(gpr, uint32(ins.B)))
	case popcntd:
		return fmt.Sprintf("popcntd %s, %s", a, b)
	case popcntw:
		return fmt.Sprintf("popcntw %s, %s", a, b)
	case dcbtst:
		return fmt.Sprintf("dcbtst 0, %s", registerName(gpr, uint32(ins.B)))
	case Sync:
		return "sync"
	case lwsync:
		return "lwsync"
	case Isync:
		return "isync"
	case SpeculationBarrier:
		return "ori r31, r31, 0"
	case yieldHint:
		return "or r27, r27, r27"
	case nopHint:
		return "nop"
	default:
		return "invalid"
	}
}

func (e *TextAssembler) Data(data []byte) error {
	if e.err != nil {
		return e.err
	}
	fmt.Fprintf(&e.text, "%04x  .byte % x\n", e.size, data)
	e.size += len(data)
	return nil
}
