package compile

import (
	"fmt"
	"strings"
	"testing"

	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/loong64/loong64asm"
	"golang.org/x/arch/ppc64/ppc64asm"
	"golang.org/x/arch/riscv64/riscv64asm"
	"golang.org/x/arch/x86/x86asm"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// The per-target audit of faulting accesses (fault_access.go): inside each
// access's PC range the code writes only the access's destination and the
// target's scratch registers, which hold no value across records. Each form
// of a stage-1 access is lowered for every target and its range decoded with
// golang.org/x/arch's disassemblers: a load's range writes at most one
// register (its destination) besides the scratch registers, a store's none,
// no instruction writes back its base, and every range holds a memory
// access.

// faultForm is one access form: the access instruction for address a and
// value x of program f(a, x), and what the continuation does with it.
type faultForm struct {
	name string
	// access appends the access, after any address arithmetic, and
	// returns its ID.
	access func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int
	// use turns the access's value into the 64-bit result in the
	// continuation; nil for a store.
	use func(pb *ir.ProgramBuilder, b ir.Block, v int) int
	// pressure keeps that many values live across the access.
	pressure int
	// vector forms need native vectors.
	vector bool
	// atomic is the atomic operation of an atomic form, and bits its width:
	// its range may also write the expansion's fixed temporaries.
	atomic ir.Opcode
	bits   uint8
}

func faultLoad(o ir.Opcode, bits uint8, order ir.ByteOrder, aligned bool) func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
	return func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
		return pb.Append(b, ir.Instruction{Op: o, A: a, Bits: bits, ByteOrder: order, Aligned: aligned})
	}
}

func faultStore(o ir.Opcode, bits uint8, order ir.ByteOrder, aligned bool) func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
	return func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
		v := x
		if bits != 64 {
			v = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: bits})
		}
		return pb.Append(b, ir.Instruction{Op: o, A: a, B: v, Bits: bits, ByteOrder: order, Aligned: aligned})
	}
}

// widen zero-extends v of bits to 64 bits.
func widen(bits uint8) func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
	return func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
		if bits == 64 {
			return v
		}
		return pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: v, Bits: 64})
	}
}

func faultForms() []faultForm {
	var forms []faultForm
	widths := []struct {
		load, store ir.Opcode
		bits        uint8
	}{{ir.OpLoad8, ir.OpStore8, 8}, {ir.OpLoad16, ir.OpStore16, 16}, {ir.OpLoad32, ir.OpStore32, 32}, {ir.OpLoad64, ir.OpStore64, 64}}
	for _, w := range widths {
		orders := []ir.ByteOrder{ir.ByteOrderNative}
		if w.bits > 8 {
			orders = append(orders, ir.ByteOrderBigEndian)
		}
		for _, order := range orders {
			alignment := []bool{false}
			if w.bits == 16 || w.bits == 32 {
				alignment = append(alignment, true)
			}
			for _, aligned := range alignment {
				suffix := fmt.Sprintf("%d/order%d/aligned=%v", w.bits, order, aligned)
				forms = append(forms,
					faultForm{name: "load" + suffix, access: faultLoad(w.load, w.bits, order, aligned), use: widen(w.bits)},
					faultForm{name: "store" + suffix, access: faultStore(w.store, w.bits, order, aligned)})
			}
		}
	}
	add := func(a int, pb *ir.ProgramBuilder, b ir.Block, disp uint64) int {
		c := pb.Append(b, ir.Instruction{Op: ir.OpConst, Imm: disp, Bits: ir.NativeWidth})
		return pb.Append(b, ir.Instruction{Op: ir.OpAdd, A: a, B: c, Bits: ir.NativeWidth})
	}
	for _, disp := range []uint64{16, 0x12340} {
		forms = append(forms,
			faultForm{name: fmt.Sprintf("load64/disp%#x", disp), access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
				return pb.Append(b, ir.Instruction{Op: ir.OpLoad64, A: add(a, pb, b, disp), Bits: 64})
			}, use: widen(64)},
			faultForm{name: fmt.Sprintf("store32/disp%#x", disp), access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
				v := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: 32})
				return pb.Append(b, ir.Instruction{Op: ir.OpStore32, A: add(a, pb, b, disp), B: v, Bits: 32})
			}},
			faultForm{name: fmt.Sprintf("load8/disp%#x", disp), access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
				return pb.Append(b, ir.Instruction{Op: ir.OpLoad8, A: add(a, pb, b, disp), Bits: 8})
			}, use: widen(8)})
	}
	index := func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
		i := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: ir.NativeWidth})
		return pb.Append(b, ir.Instruction{Op: ir.OpAdd, A: a, B: i, Bits: ir.NativeWidth})
	}
	forms = append(forms,
		faultForm{name: "load64/index", access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpLoad64, A: index(pb, b, a, x), Bits: 64})
		}, use: widen(64)},
		faultForm{name: "store16/index", access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
			v := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: 16})
			return pb.Append(b, ir.Instruction{Op: ir.OpStore16, A: index(pb, b, a, x), B: v, Bits: 16})
		}},
		// The loaded value is a float: an FP-bank load.
		faultForm{name: "load64/float", access: faultLoad(ir.OpLoad64, 64, ir.ByteOrderNative, false), use: func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpFAdd, A: v, B: v, Bits: 64})
		}},
		faultForm{name: "load32/float", access: faultLoad(ir.OpLoad32, 32, ir.ByteOrderNative, false), use: func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
			f := pb.Append(b, ir.Instruction{Op: ir.OpFAdd, A: v, B: v, Bits: 32})
			return pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: f, Bits: 64})
		}},
		// The stored value is a float: an FP-bank store.
		faultForm{name: "store64/float", access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
			f := pb.Append(b, ir.Instruction{Op: ir.OpFAdd, A: x, B: x, Bits: 64})
			return pb.Append(b, ir.Instruction{Op: ir.OpStore64, A: a, B: f})
		}},
		faultForm{name: "store32/float", access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
			n := pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: 32})
			f := pb.Append(b, ir.Instruction{Op: ir.OpFAdd, A: n, B: n, Bits: 32})
			return pb.Append(b, ir.Instruction{Op: ir.OpStore32, A: a, B: f, Bits: 32})
		}},
		// A sign extension of the value, which the access's block end keeps
		// apart from the load.
		faultForm{name: "load16/signed", access: faultLoad(ir.OpLoad16, 16, ir.ByteOrderNative, false), use: func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpSignExtend, A: v, Imm: 16, Bits: 64})
		}},
		faultForm{name: "load32/signed", access: faultLoad(ir.OpLoad32, 32, ir.ByteOrderNative, true), use: func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpSignExtend, A: v, Imm: 32, Bits: 64})
		}},
		faultForm{name: "load64/pressure", access: faultLoad(ir.OpLoad64, 64, ir.ByteOrderNative, false), use: widen(64), pressure: 30},
		faultForm{name: "store64/pressure", access: faultStore(ir.OpStore64, 64, ir.ByteOrderBigEndian, false), pressure: 30},
		faultForm{name: "load16/pressure", access: faultLoad(ir.OpLoad16, 16, ir.ByteOrderBigEndian, false), use: widen(16), pressure: 30},
		faultForm{name: "vload", vector: true, access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpVLoad, A: a, Type: ir.Vec(2, 64), Bits: 64})
		}, use: func(pb *ir.ProgramBuilder, b ir.Block, v int) int {
			return pb.Append(b, ir.Instruction{Op: ir.OpVExtract, A: v, Imm: 1, Type: ir.Scalar(64), Bits: 64})
		}},
		faultForm{name: "vstore", vector: true, access: func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
			v := pb.Append(b, ir.Instruction{Op: ir.OpVSplat, A: x, Type: ir.Vec(2, 64), Bits: 64})
			return pb.Append(b, ir.Instruction{Op: ir.OpVStore, A: a, B: v, Type: ir.Vec(2, 64), Bits: 64})
		}},
	)
	return append(forms, faultAtomicForms()...)
}

// faultAtomicForms are the atomic accesses: every operation at every width,
// loads and stores in each order they take.
func faultAtomicForms() []faultForm {
	var forms []faultForm
	for _, bits := range []uint8{8, 16, 32, 64} {
		for _, o := range []ir.Opcode{ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap} {
			orders := []ir.MemoryOrder{ir.MemoryOrderSequential}
			switch o {
			case ir.OpAtomicLoad:
				orders = append(orders, ir.MemoryOrderAcquire)
			case ir.OpAtomicStore:
				orders = append(orders, ir.MemoryOrderRelease)
			}
			for _, order := range orders {
				form := faultForm{name: fmt.Sprintf("%v/%d/order%d", o, bits, order), atomic: o, bits: bits}
				form.access = func(pb *ir.ProgramBuilder, b ir.Block, a, x int) int {
					v := x
					if bits != 64 {
						v = pb.Append(b, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: bits})
					}
					ins := ir.Instruction{Op: o, A: a, Bits: bits, Imm: uint64(order)}
					switch o {
					case ir.OpAtomicLoad:
					case ir.OpAtomicCompareSwap:
						one := pb.Append(b, ir.Instruction{Op: ir.OpConst, Imm: 1, Bits: bits})
						ins.B, ins.C = v, pb.Append(b, ir.Instruction{Op: ir.OpXor, A: v, B: one, Bits: bits})
					default:
						ins.B = v
					}
					return pb.Append(b, ins)
				}
				if o != ir.OpAtomicStore {
					form.use = widen(bits)
				}
				forms = append(forms, form, faultForm{name: form.name + "/pressure", atomic: o, bits: bits, access: form.access, use: form.use, pressure: 30})
			}
		}
	}
	return forms
}

// faultFormProgram is f(a, x) for form: the access, the continuation
// returning form.use of its value (x for a store), and a handler returning
// x and the pressure values.
func faultFormProgram(form faultForm) (*ir.SealedProgram, error) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	a := pb.Param(entry, abi.Word{Kind: abi.WordUnsigned, Bits: ir.NativeWidth})
	x := pb.Param(entry, abi.Word{Kind: abi.WordUnsigned, Bits: 64})
	live := make([]int, form.pressure)
	for k := range live {
		c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Imm: uint64(k + 3), Bits: 64})
		live[k] = pb.Append(entry, ir.Instruction{Op: ir.OpMul, A: x, B: c, Bits: 64})
	}
	next, handler := pb.NewBlock(), pb.NewBlock()
	v := form.access(pb, entry, a, x)
	pb.Access(entry, next, nil, handler, nil)
	result := x
	if form.use != nil {
		result = form.use(pb, next, v)
	}
	pb.Return(next, result)
	sum := x
	for _, l := range live {
		sum = pb.Append(handler, ir.Instruction{Op: ir.OpAdd, A: sum, B: l, Bits: 64})
	}
	pb.Return(handler, sum)
	return pb.Seal()
}

// faultArch describes how to decode one target's code: decode returns an
// instruction's length, the registers it writes, whether it accesses memory,
// and whether it is a store; problem reports a form that must not appear in
// a range (a base write-back).
type faultArch struct {
	scratch map[string]bool
	decode  func(code []byte) (n int, text string, writes []string, memory bool, problem string, err error)
}

// faultArchs lists, per target, the scratch registers (transit, cycle, FP
// scratch and documented expansion temporaries), canonically named.
var faultArchs = map[string]faultArch{
	"arm64":   {scratch: set("X16", "X17", "V31"), decode: decodeARM64},
	"amd64":   {scratch: set("R11", "R10", "X0"), decode: decodeX86(64)},
	"386":     {scratch: set("EAX", "ECX", "EDX", "X0", "X1", "X2"), decode: decodeX86(32)},
	"riscv64": {scratch: set("X28", "X29", "X30", "X31", "F31"), decode: decodeRISCV64},
	"loong64": {scratch: set("R12", "R18", "R19", "R20", "F0", "F1", "F2"), decode: decodeLoong64},
	"ppc64le": {scratch: set("R11", "R12", "R0", "F0", "F1", "F2", "V0", "V1", "V2"), decode: decodePPC64},
}

// faultGPName is the audit's name of general register n of arch.
func faultGPName(arch string, n int) string {
	switch arch {
	case "amd64":
		return []string{"RAX", "RCX", "RDX", "RBX", "RSP", "RBP", "RSI", "RDI", "R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15"}[n]
	case "386":
		return []string{"EAX", "ECX", "EDX", "EBX", "ESP", "EBP", "ESI", "EDI"}[n]
	case "loong64", "ppc64le":
		return fmt.Sprintf("R%d", n)
	}
	return fmt.Sprintf("X%d", n)
}

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

func decodeARM64(code []byte) (int, string, []string, bool, string, error) {
	in, err := arm64asm.Decode(code)
	if err != nil {
		// arm64asm does not know the FEAT_LSE atomics or FEAT_LRCPC's
		// LDAPR, which write Rt (the memory operations and LDAPR) or Rs
		// (compare-and-swap).
		if len(code) < 4 {
			return 0, "", nil, false, "", err
		}
		w := uint32(code[0]) | uint32(code[1])<<8 | uint32(code[2])<<16 | uint32(code[3])<<24
		switch {
		case w&0x3f200c00 == 0x38200000:
			rt := fmt.Sprintf("X%d", w&31)
			return 4, fmt.Sprintf("LSE-MEM %#08x", w), []string{rt}, true, "", nil
		case w&0x3fa07c00 == 0x08a07c00:
			rs := fmt.Sprintf("X%d", w>>16&31)
			return 4, fmt.Sprintf("CAS %#08x", w), []string{rs}, true, "", nil
		}
		return 0, "", nil, false, "", err
	}
	op := in.Op.String()
	var writes []string
	memory, problem := false, ""
	for _, arg := range in.Args {
		if m, ok := arg.(arm64asm.MemImmediate); ok {
			memory = true
			if m.Mode != arm64asm.AddrOffset {
				problem = "base write-back"
			}
		}
		if _, ok := arg.(arm64asm.MemExtend); ok {
			memory = true
		}
	}
	store := strings.HasPrefix(op, "ST")
	switch {
	case strings.HasPrefix(op, "STLXR") || strings.HasPrefix(op, "STXR"):
		// The store-exclusive status.
		writes = append(writes, arm64Reg(in.Args[0]))
	case strings.HasPrefix(op, "LDADD") || strings.HasPrefix(op, "LDCLR") || strings.HasPrefix(op, "LDSET") || strings.HasPrefix(op, "LDEOR") || strings.HasPrefix(op, "SWP"):
		// LSE read-modify-writes return the old value in Rt.
		memory = true
		writes = append(writes, arm64Reg(in.Args[1]))
	case strings.HasPrefix(op, "CAS"):
		memory = true
		writes = append(writes, arm64Reg(in.Args[0]))
	case !store && in.Args[0] != nil && !strings.HasPrefix(op, "CMP") && !strings.HasPrefix(op, "TST") && op != "B" && !strings.HasPrefix(op, "B."):
		writes = append(writes, arm64Reg(in.Args[0]))
		if op == "LDP" || op == "LDNP" {
			writes = append(writes, arm64Reg(in.Args[1]))
		}
	}
	return 4, in.String(), writes, memory, problem, nil
}

func arm64Reg(arg arm64asm.Arg) string {
	s := strings.ToUpper(arg.String())
	if i := strings.IndexAny(s, ".["); i > 0 {
		s = s[:i]
	}
	switch s[0] {
	case 'W':
		return "X" + s[1:]
	case 'Q', 'D', 'S', 'H', 'B':
		return "V" + s[1:]
	}
	return s
}

func decodeX86(mode int) func(code []byte) (int, string, []string, bool, string, error) {
	return func(code []byte) (int, string, []string, bool, string, error) {
		in, err := x86asm.Decode(code, mode)
		if err != nil {
			return 0, "", nil, false, "", err
		}
		memory := false
		for _, arg := range in.Args {
			if _, ok := arg.(x86asm.Mem); ok {
				memory = true
			}
		}
		var writes []string
		if r, ok := in.Args[0].(x86asm.Reg); ok && in.Op != x86asm.CMP && in.Op != x86asm.TEST {
			writes = append(writes, x86Reg(r, mode))
		}
		problem := ""
		accumulator := "RAX"
		if mode == 32 {
			accumulator = "EAX"
		}
		switch in.Op {
		case x86asm.XCHG, x86asm.XADD:
			// With memory: the register operand receives the old value.
			r, ok := in.Args[1].(x86asm.Reg)
			if _, mem := in.Args[0].(x86asm.Mem); !mem || !ok {
				problem = "implicit register write"
				break
			}
			writes = append(writes, x86Reg(r, mode))
		case x86asm.CMPXCHG:
			if _, mem := in.Args[0].(x86asm.Mem); !mem {
				problem = "implicit register write"
				break
			}
			writes = append(writes, accumulator)
		case x86asm.CMPXCHG8B:
			writes = append(writes, "EAX", "EDX")
		case x86asm.PUSH, x86asm.POP, x86asm.CALL, x86asm.MUL, x86asm.IMUL, x86asm.DIV, x86asm.IDIV,
			x86asm.MOVSB, x86asm.MOVSW, x86asm.MOVSQ, x86asm.STOSB, x86asm.STOSQ, x86asm.LODSB, x86asm.LODSQ:
			// Implicit or second register writes.
			problem = "implicit register write"
		}
		return in.Len, x86asm.IntelSyntax(in, 0, nil), writes, memory, problem, nil
	}
}

// x86Reg names a general register by its full name on the mode (RAX on
// amd64, EAX on 386, for every width of it) and XMMn as Xn.
func x86Reg(r x86asm.Reg, mode int) string {
	s := r.String()
	if strings.HasPrefix(s, "X") || strings.HasPrefix(s, "Y") {
		return "X" + strings.TrimLeft(s, "XYM")
	}
	widths := [][]string{
		{"AL", "CL", "DL", "BL", "SPB", "BPB", "SIB", "DIB", "R8B", "R9B", "R10B", "R11B", "R12B", "R13B", "R14B", "R15B"},
		{"AX", "CX", "DX", "BX", "SP", "BP", "SI", "DI", "R8W", "R9W", "R10W", "R11W", "R12W", "R13W", "R14W", "R15W"},
		{"EAX", "ECX", "EDX", "EBX", "ESP", "EBP", "ESI", "EDI", "R8L", "R9L", "R10L", "R11L", "R12L", "R13L", "R14L", "R15L"},
		{"RAX", "RCX", "RDX", "RBX", "RSP", "RBP", "RSI", "RDI", "R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15"},
		{"AH", "CH", "DH", "BH"},
	}
	for _, names := range widths {
		for i, n := range names {
			if s == n {
				if mode == 32 {
					return widths[2][i]
				}
				return widths[3][i]
			}
		}
	}
	return s
}

func decodeRISCV64(code []byte) (int, string, []string, bool, string, error) {
	in, err := riscv64asm.Decode(code)
	if err != nil {
		return 0, "", nil, false, "", err
	}
	op := in.Op.String()
	memory := false
	for _, arg := range in.Args {
		if _, ok := arg.(riscv64asm.RegOffset); ok {
			memory = true
		}
	}
	if strings.HasPrefix(op, "AMO") || strings.HasPrefix(op, "LR.") || strings.HasPrefix(op, "SC.") {
		memory = true // (rs1) prints as a register
	}
	var writes []string
	switch op {
	case "SB", "SH", "SW", "SD", "FSW", "FSD", "C.SD", "C.SW", "C.FSD", "FENCE", "FENCE.I", "FENCE.TSO":
	default:
		if in.Args[0] != nil {
			writes = append(writes, strings.ToUpper(in.Args[0].String()))
		}
	}
	for i, w := range writes {
		writes[i] = riscvReg(w)
	}
	return in.Len, in.String(), writes, memory, "", nil
}

// riscvReg turns an ABI register name into Xn or Fn.
func riscvReg(s string) string {
	abiNames := []string{"ZERO", "RA", "SP", "GP", "TP", "T0", "T1", "T2", "S0", "S1", "A0", "A1", "A2", "A3", "A4", "A5", "A6", "A7",
		"S2", "S3", "S4", "S5", "S6", "S7", "S8", "S9", "S10", "S11", "T3", "T4", "T5", "T6"}
	for i, n := range abiNames {
		if s == n {
			return fmt.Sprintf("X%d", i)
		}
	}
	fpNames := []string{"FT0", "FT1", "FT2", "FT3", "FT4", "FT5", "FT6", "FT7", "FS0", "FS1", "FA0", "FA1", "FA2", "FA3", "FA4", "FA5", "FA6", "FA7",
		"FS2", "FS3", "FS4", "FS5", "FS6", "FS7", "FS8", "FS9", "FS10", "FS11", "FT8", "FT9", "FT10", "FT11"}
	for i, n := range fpNames {
		if s == n {
			return fmt.Sprintf("F%d", i)
		}
	}
	return s
}

func decodeLoong64(code []byte) (int, string, []string, bool, string, error) {
	in, err := loong64asm.Decode(code)
	if err != nil {
		// loong64asm does not know LSX: VLD and VST (si12 offset), VLDX and
		// VSTX (register index).
		if len(code) < 4 {
			return 0, "", nil, false, "", err
		}
		w := uint32(code[0]) | uint32(code[1])<<8 | uint32(code[2])<<16 | uint32(code[3])<<24
		vd := fmt.Sprintf("V%d", w&31)
		switch {
		case w>>22 == 0xb0:
			return 4, "VLD " + vd, []string{vd}, true, "", nil
		case w>>22 == 0xb1:
			return 4, "VST " + vd, nil, true, "", nil
		case w>>15 == 0x7080:
			return 4, "VLDX " + vd, []string{vd}, true, "", nil
		case w>>15 == 0x7088:
			return 4, "VSTX " + vd, nil, true, "", nil
		}
		return 0, "", nil, false, "", err
	}
	op := strings.ToUpper(in.Op.String())
	memory := strings.HasPrefix(op, "LD") || strings.HasPrefix(op, "ST") || strings.HasPrefix(op, "FLD") || strings.HasPrefix(op, "FST") ||
		strings.HasPrefix(op, "AM") || strings.HasPrefix(op, "LL.") || strings.HasPrefix(op, "SC.")
	var writes []string
	store := strings.HasPrefix(op, "ST") || strings.HasPrefix(op, "FST")
	if !store && op != "DBAR" && in.Args[0] != nil && !strings.HasPrefix(op, "B") {
		writes = append(writes, loongReg(in.Args[0].String()))
	}
	problem := ""
	if strings.Contains(op, "UPD") {
		problem = "base write-back"
	}
	return 4, in.String(), writes, memory, problem, nil
}

// loongReg turns an ABI register name ($a0, $ft3) into Rn or Fn.
func loongReg(s string) string {
	s = strings.TrimPrefix(strings.ToLower(s), "$")
	gp := []string{"zero", "ra", "tp", "sp", "a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7", "t0", "t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "r21", "fp", "s0", "s1", "s2", "s3", "s4", "s5", "s6", "s7", "s8"}
	for i, n := range gp {
		if s == n {
			return fmt.Sprintf("R%d", i)
		}
	}
	for i := range 32 {
		var n string
		switch {
		case i < 8:
			n = fmt.Sprintf("fa%d", i)
		case i < 24:
			n = fmt.Sprintf("ft%d", i-8)
		default:
			n = fmt.Sprintf("fs%d", i-24)
		}
		if s == n {
			return fmt.Sprintf("F%d", i)
		}
	}
	return strings.ToUpper(s)
}

func decodePPC64(code []byte) (int, string, []string, bool, string, error) {
	in, err := ppc64asm.Decode(code, ppc64ByteOrder{})
	if err != nil {
		return 0, "", nil, false, "", err
	}
	op := strings.ToUpper(in.Op.String())
	memory := false
	for _, arg := range in.Args {
		if _, ok := arg.(ppc64asm.Offset); ok {
			memory = true
		}
	}
	if strings.HasPrefix(op, "L") && (strings.HasSuffix(op, "X") || strings.HasSuffix(op, "BRX")) || strings.HasPrefix(op, "ST") && (strings.HasSuffix(op, "X") || strings.HasSuffix(op, "CX.")) {
		memory = true // indexed forms name RA and RB
	}
	var writes []string
	store := strings.HasPrefix(op, "ST")
	barrier := strings.HasSuffix(op, "SYNC") || op == "EIEIO"
	if !store && !barrier && in.Args[0] != nil && !strings.HasPrefix(op, "CMP") && !strings.HasPrefix(op, "B") {
		writes = append(writes, ppcReg(in.Args[0].String()))
	}
	problem := ""
	if strings.HasSuffix(op, "U") || strings.HasSuffix(op, "UX") {
		problem = "base write-back"
	}
	return in.Len, in.String(), writes, memory, problem, nil
}

func ppcReg(s string) string {
	s = strings.ToUpper(s)
	if strings.HasPrefix(s, "VS") {
		// VS0-VS31 overlay F0-F31, VS32-VS63 V0-V31.
		var n int
		fmt.Sscanf(s[2:], "%d", &n)
		if n < 32 {
			return fmt.Sprintf("F%d", n)
		}
		return fmt.Sprintf("V%d", n-32)
	}
	return s
}

// ppc64ByteOrder is little-endian, as ppc64asm.Decode wants it.
type ppc64ByteOrder struct{}

func (ppc64ByteOrder) Uint16(b []byte) uint16 { return uint16(b[0]) | uint16(b[1])<<8 }
func (ppc64ByteOrder) Uint32(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}
func (ppc64ByteOrder) Uint64(b []byte) uint64 {
	return uint64(ppc64ByteOrder{}.Uint32(b)) | uint64(ppc64ByteOrder{}.Uint32(b[4:]))<<32
}
func (ppc64ByteOrder) PutUint16([]byte, uint16) {}
func (ppc64ByteOrder) PutUint32([]byte, uint32) {}
func (ppc64ByteOrder) PutUint64([]byte, uint64) {}
func (ppc64ByteOrder) String() string           { return "LittleEndian" }

func TestFaultAccessForms(t *testing.T) {
	vectors := map[string]bool{"arm64": true, "amd64": true, "loong64": true, "ppc64le": true}
	f := Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, variant := range []string{"arm64", "arm64+lse", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		arch, lse := strings.CutSuffix(variant, "+lse")
		spec := TargetSpec{Architecture: arch, Tier: TierBaseline}
		switch {
		case arch == "loong64":
			// LSX is an optional extension of LA64 v1.0.
			spec.CPU = abi.CPUProfile{Extensions: []string{"lsx"}}
		case lse:
			spec.CPU = abi.CPUProfile{Extensions: []string{"lse", "lrcpc"}}
		}
		target, err := NewTarget(spec)
		if err != nil {
			t.Fatal(err)
		}
		fa := faultArchs[arch]
		for _, form := range faultForms() {
			if lse && form.atomic == 0 {
				continue
			}
			name := variant + "/" + form.name
			p, err := faultFormProgram(form)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			u, err := Lower(target, p, f)
			// The allocation-check build scalarizes vectors lane by lane.
			if form.vector && (!vectors[arch] || allocationCheckEnabled) {
				if !isUnsupported(err) {
					t.Errorf("%s: %v, want ErrUnsupported without native vectors", name, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			table, err := u.FaultTable()
			if err != nil || len(table.Entries) != 1 {
				t.Fatalf("%s: fault table %+v, %v", name, table, err)
			}
			code := u.baseline.code
			e := table.Entries[0]
			if e.Start >= e.End || e.End > len(code) || e.Target >= e.Start && e.Target < e.End {
				t.Errorf("%s: entry %+v in %d bytes", name, e, len(code))
				continue
			}
			texts, written, memory, problems, err := auditFaultRange(fa, code[e.Start:e.End])
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			for _, p := range problems {
				t.Errorf("%s: %s", name, p)
			}
			allowed := 1
			if form.use == nil {
				allowed = 0
			}
			if form.atomic != 0 {
				// The expansion's fixed temporaries outside the scratch set,
				// which lowering keeps free of live values (lowerAtomic).
				for _, r := range atomicFixedRegisters(arch, form.atomic, form.bits) {
					if !fa.scratch[faultGPName(arch, int(r))] {
						allowed++
					}
				}
			}
			if memory == 0 {
				t.Errorf("%s: no memory access in the range: %q", name, texts)
			}
			if len(written) > allowed {
				t.Errorf("%s: the range writes %v, more than its destination: %q", name, written, texts)
			}
			if testing.Verbose() {
				t.Logf("%s: %q", name, texts)
			}
		}
	}
}

// auditFaultRange decodes the range's code and returns the instructions,
// the registers outside the scratch set they write, how many access memory,
// and the forms that must not appear.
func auditFaultRange(fa faultArch, code []byte) (texts []string, written map[string]bool, memory int, problems []string, err error) {
	written = map[string]bool{}
	for pc := 0; pc < len(code); {
		n, text, writes, mem, problem, err := fa.decode(code[pc:])
		if err != nil || n == 0 {
			return texts, written, memory, problems, fmt.Errorf("undecodable at %#x: %v", pc, err)
		}
		texts = append(texts, text)
		if problem != "" {
			problems = append(problems, problem+" in "+text)
		}
		if mem {
			memory++
		}
		for _, w := range writes {
			if !fa.scratch[w] {
				written[w] = true
			}
		}
		pc += n
	}
	return texts, written, memory, problems, nil
}

// TestFaultAccessFormsAudit checks that the audit sees what it must reject:
// a second written register, and a base write-back.
func TestFaultAccessFormsAudit(t *testing.T) {
	word := func(ws ...uint32) []byte {
		var b []byte
		for _, w := range ws {
			b = append(b, byte(w), byte(w>>8), byte(w>>16), byte(w>>24))
		}
		return b
	}
	// LDR X0, [X1]; MOV X2, X3.
	if _, written, memory, _, err := auditFaultRange(faultArchs["arm64"], word(0xf9400020, 0xaa0303e2)); err != nil || len(written) != 2 || memory != 1 {
		t.Errorf("arm64 load and move: written %v, %d memory, %v", written, memory, err)
	}
	// LDR X0, [X1, #8]!
	if _, _, _, problems, err := auditFaultRange(faultArchs["arm64"], word(0xf8408c20)); err != nil || len(problems) != 1 {
		t.Errorf("arm64 write-back: %v, %v", problems, err)
	}
	// mov rax, [rdi]; xchg rbx, rcx.
	if _, _, _, problems, err := auditFaultRange(faultArchs["amd64"], []byte{0x48, 0x8b, 0x07, 0x48, 0x87, 0xcb}); err != nil || len(problems) != 1 {
		t.Errorf("amd64 implicit write: %v, %v", problems, err)
	}
	// lock xadd [rdi], rbx writes RBX; lock cmpxchg [rdi], rbx writes RAX.
	if _, written, memory, problems, err := auditFaultRange(faultArchs["amd64"], []byte{0xf0, 0x48, 0x0f, 0xc1, 0x1f, 0xf0, 0x48, 0x0f, 0xb1, 0x1f}); err != nil || len(problems) != 0 || memory != 2 || !written["RBX"] || !written["RAX"] || len(written) != 2 {
		t.Errorf("amd64 locked forms: written %v, %d memory, %v, %v", written, memory, problems, err)
	}
	// LDADDAL X1, X2, [X0] writes X2 (Rt), CASAL X3, X4, [X0] writes X3 (Rs),
	// STLXR W5, X6, [X0] writes X5 (the status), and STLR X7, [X0] nothing.
	if _, written, memory, _, err := auditFaultRange(faultArchs["arm64"], word(0xf8e10002, 0xc8e3fc04, 0xc805fc06, 0xc89ffc07)); err != nil || memory != 4 ||
		len(written) != 3 || !written["X2"] || !written["X3"] || !written["X5"] {
		t.Errorf("arm64 atomics: written %v, %d memory, %v", written, memory, err)
	}
}

func isUnsupported(err error) bool { return err != nil && strings.Contains(err.Error(), "unsupported") }
