package ebpf

import (
	"fmt"
	"strings"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// TextAssembler visits the same instructions as ByteAssembler and renders
// the encoded slots in the LLVM BPF assembly syntax, one line per slot (an
// lddw is one line for its two slots).
type TextAssembler struct{ *ByteAssembler }

// NewTextAssembler returns a text assembler with NewByteAssembler's rules.
func NewTextAssembler(stack abi.StackPractice, goHomes int) *TextAssembler {
	return &TextAssembler{ByteAssembler: NewByteAssembler(stack, goHomes)}
}

// Text returns the listing.
func (e *TextAssembler) Text() string {
	symbols := make(map[int]string, len(e.relocations))
	for _, r := range e.relocations {
		symbols[r.Offset] = r.Symbol
	}
	var out strings.Builder
	for pc := 0; pc+8 <= len(e.code); pc += 8 {
		i := decodeInsn(e.code[pc:])
		line := ""
		if i.op == classLD|sizeDW|modeIMM && pc+16 <= len(e.code) {
			value := uint64(uint32(i.imm)) | uint64(uint32(decodeInsn(e.code[pc+8:]).imm))<<32
			if name, ok := symbols[pc]; ok {
				line = fmt.Sprintf("%s = <%s> ll", reg(i.dst), name)
			} else {
				line = fmt.Sprintf("%s = %#x ll", reg(i.dst), value)
			}
			fmt.Fprintf(&out, "%04x  %s\n", pc, line)
			pc += 8
			continue
		}
		line = disassemble(i, pc, symbols[pc])
		fmt.Fprintf(&out, "%04x  %s\n", pc, line)
	}
	return out.String()
}

func reg(r uint8) string { return fmt.Sprintf("r%d", r) }

var aluSymbols = map[uint8]string{
	aluAdd: "+=", aluSub: "-=", aluMul: "*=", aluDiv: "/=", aluOr: "|=", aluAnd: "&=",
	aluLsh: "<<=", aluRsh: ">>=", aluMod: "%=", aluXor: "^=", aluMov: "=", aluArsh: "s>>=",
}

var jumpSymbols = map[uint8]string{
	jmpJEQ: "==", jmpJGT: ">", jmpJGE: ">=", jmpJSET: "&", jmpJNE: "!=", jmpJSGT: "s>",
	jmpJSGE: "s>=", jmpJLT: "<", jmpJLE: "<=", jmpJSLT: "s<", jmpJSLE: "s<=",
}

var sizeNames = map[uint8]string{sizeB: "u8", sizeH: "u16", sizeW: "u32", sizeDW: "u64"}

// disassemble renders one slot at pc; symbol names a call's relocation.
func disassemble(i insn, pc int, symbol string) string {
	class := i.op & 7
	switch class {
	case classALU, classALU64:
		code := i.op & 0xf0
		dst := reg(i.dst)
		if class == classALU {
			dst = fmt.Sprintf("w%d", i.dst)
		}
		if code == aluEnd {
			order := "le"
			if i.op&endBE != 0 {
				order = "be"
			}
			return fmt.Sprintf("%s = %s%d %s", reg(i.dst), order, i.imm, reg(i.dst))
		}
		if code == aluNeg {
			return fmt.Sprintf("%s = -%s", dst, dst)
		}
		sym, ok := aluSymbols[code]
		if !ok {
			break
		}
		if (code == aluDiv || code == aluMod) && i.off == offSigned {
			sym = "s" + sym
		}
		if i.op&sourceX != 0 {
			src := reg(i.src)
			if class == classALU {
				src = fmt.Sprintf("w%d", i.src)
			}
			return fmt.Sprintf("%s %s %s", dst, sym, src)
		}
		return fmt.Sprintf("%s %s %d", dst, sym, i.imm)
	case classJMP, classJMP32:
		code := i.op & 0xf0
		target := pc + 8 + int(i.off)*8
		switch code {
		case jmpJA:
			if class == classJMP32 {
				return fmt.Sprintf("gotol %+d <%04x>", i.imm, pc+8+int(i.imm)*8)
			}
			return fmt.Sprintf("goto %+d <%04x>", i.off, target)
		case jmpExit:
			return "exit"
		case jmpCall:
			if symbol != "" {
				return fmt.Sprintf("call <%s>", symbol)
			}
			return fmt.Sprintf("call %+d", i.imm)
		}
		sym, ok := jumpSymbols[code]
		if !ok {
			break
		}
		left := reg(i.dst)
		if class == classJMP32 {
			left = fmt.Sprintf("w%d", i.dst)
		}
		right := fmt.Sprintf("%d", i.imm)
		if i.op&sourceX != 0 {
			right = reg(i.src)
		}
		return fmt.Sprintf("if %s %s %s goto %+d <%04x>", left, sym, right, i.off, target)
	case classLDX:
		if i.op&0xe0 == modeMEM {
			return fmt.Sprintf("%s = *(%s *)(%s %+d)", reg(i.dst), sizeNames[i.op&0x18], reg(i.src), i.off)
		}
		if i.op&0xe0 == modeMEMSX {
			return fmt.Sprintf("%s = *(s%s *)(%s %+d)", reg(i.dst), sizeNames[i.op&0x18][1:], reg(i.src), i.off)
		}
	case classSTX:
		if i.op&0xe0 == modeMEM {
			return fmt.Sprintf("*(%s *)(%s %+d) = %s", sizeNames[i.op&0x18], reg(i.dst), i.off, reg(i.src))
		}
		if i.op&0xe0 == modeATOMIC {
			if line, ok := disassembleAtomic(i); ok {
				return line
			}
		}
	case classST:
		if i.op&0xe0 == modeMEM {
			return fmt.Sprintf("*(%s *)(%s %+d) = %d", sizeNames[i.op&0x18], reg(i.dst), i.off, i.imm)
		}
	}
	return fmt.Sprintf(".insn %#02x %d %d %d %d", i.op, i.dst, i.src, i.off, i.imm)
}

var atomicNames = map[int32]string{
	aluAdd: "add", aluOr: "or", aluAnd: "and", aluXor: "xor",
}

// disassembleAtomic renders an atomic STX in LLVM's syntax.
func disassembleAtomic(i insn) (string, bool) {
	width, src := "64", reg(i.src)
	if i.op&0x18 == sizeW {
		width, src = "32", fmt.Sprintf("w%d", i.src)
	} else if i.op&0x18 != sizeDW {
		return "", false
	}
	at := fmt.Sprintf("%s %+d", reg(i.dst), i.off)
	switch i.imm {
	case atomicXchg:
		return fmt.Sprintf("%s = xchg_%s(%s, %s)", src, width, at, src), true
	case atomicCmpxchg:
		r0 := "r0"
		if width == "32" {
			r0 = "w0"
		}
		return fmt.Sprintf("%s = cmpxchg_%s(%s, %s, %s)", r0, width, at, r0, src), true
	}
	name, ok := atomicNames[i.imm&^atomicFetch]
	if !ok {
		return "", false
	}
	if i.imm&atomicFetch != 0 {
		return fmt.Sprintf("%s = atomic_fetch_%s((u%s *)(%s), %s)", src, name, width, at, src), true
	}
	return fmt.Sprintf("lock *(u%s *)(%s) %s= %s", width, at, aluSymbols[uint8(i.imm)][:1], src), true
}
