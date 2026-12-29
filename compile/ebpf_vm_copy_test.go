// Code copied from backend/target/ebpf/vm_test.go; TestEBPFInterpreterCopy
// keeps it identical. DO NOT EDIT.

package compile_test

// This file is an interpreter of RFC 9669 eBPF for the target's tests, so
// that generated code runs without cargo, rbpf or a kernel. It covers every
// instruction class in its little-endian form: ALU and ALU64, JMP and JMP32,
// lddw, LDX, ST, STX, the atomics, and the cpu v4 forms (sdiv and smod,
// movsx, sign-extending loads, unconditional byte swap and gotol). It
// accepts every v4 form whatever cpu version the code under test targets;
// tests that pin a version check the code for the forms themselves.
//
// The interpreter is strict where the RFC leaves room: a field the RFC
// marks as reserved must be zero, a write to r10 is an error, and so is any
// access outside the memory region and the live stack frames.
//
// Addresses. The memory region is at vmRegionBase: address vmRegionBase+i
// is memory[i]. Stack frames are at vmStackBase: frame d (the entry's frame
// being d = 0) spans vmFrameStart(d) to vmFrameStart(d)+frameSize, and its
// r10 is the end of that span. Frames are vmFrameStride apart, more than an
// off16 reaches, so an r10-relative access that leaves its frame never lands
// in a neighbouring one. A frame is live while its call is: a callee may
// access its callers' frames through a pointer, but a pointer into a frame
// that has returned is an error.
//
// Calls. call with src=1 is a bpf-to-bpf call to pc+imm+1. The callee gets
// a fresh frame and r1-r5 as its arguments; exit in the callee returns r0
// to the caller, and the VM itself restores the caller's r6-r9 and r10, as
// the kernel and userspace VMs do. call with src=0 (a helper) or src=2 (a
// kfunc) is errVMHelper: there are none. exit from the entry's frame ends
// the run.
//
// Poison. Values a correct program may not rely on are poisoned rather
// than zero, so that code relying on them fails: r0 and r6-r9 at the entry
// and at a callee's start, r1-r5 in the caller after a call returns, and
// every byte of a frame when its call starts.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
)

// Instruction encoding (RFC 9669 section 3).
const (
	vmClassLD    = 0x00
	vmClassLDX   = 0x01
	vmClassST    = 0x02
	vmClassSTX   = 0x03
	vmClassALU   = 0x04
	vmClassJMP   = 0x05
	vmClassJMP32 = 0x06
	vmClassALU64 = 0x07

	vmSourceK = 0x00
	vmSourceX = 0x08

	// Arithmetic operation codes (the opcode's upper four bits).
	vmAdd  = 0x00
	vmSub  = 0x10
	vmMul  = 0x20
	vmDiv  = 0x30
	vmOr   = 0x40
	vmAnd  = 0x50
	vmLsh  = 0x60
	vmRsh  = 0x70
	vmNeg  = 0x80
	vmMod  = 0x90
	vmXor  = 0xa0
	vmMov  = 0xb0
	vmArsh = 0xc0
	vmEnd  = 0xd0

	// Jump operation codes.
	vmJa   = 0x00
	vmJeq  = 0x10
	vmJgt  = 0x20
	vmJge  = 0x30
	vmJset = 0x40
	vmJne  = 0x50
	vmJsgt = 0x60
	vmJsge = 0x70
	vmCall = 0x80
	vmExit = 0x90
	vmJlt  = 0xa0
	vmJle  = 0xb0
	vmJslt = 0xc0
	vmJsle = 0xd0

	// Load and store sizes and modes.
	vmSizeW  = 0x00
	vmSizeH  = 0x08
	vmSizeB  = 0x10
	vmSizeDW = 0x18

	vmModeIMM    = 0x00
	vmModeMEM    = 0x60
	vmModeMEMSX  = 0x80
	vmModeATOMIC = 0xc0

	// Atomic operations (the imm of an atomic STX).
	vmAtomicFetch   = 0x01
	vmAtomicXchg    = 0xe0 | vmAtomicFetch
	vmAtomicCmpxchg = 0xf0 | vmAtomicFetch

	// The END source bit: to little-endian (K) or big-endian (X).
	vmToLE = vmSourceK
	vmToBE = vmSourceX

	// call src values.
	vmCallHelper = 0
	vmCallPseudo = 1
	vmCallKfunc  = 2
)

// The VM's address map and defaults.
const (
	vmRegionBase       = 0x1_0000_0000
	vmStackBase        = 0x7f00_0000_0000
	vmFrameStride      = 0x1_0000
	vmDefaultFrameSize = 512
	vmDefaultMaxDepth  = 64
	vmDefaultLimit     = 1 << 24

	// vmPoison fills registers a program may not rely on; vmPoisonByte
	// fills fresh frames.
	vmPoison     = 0xbadc_0ffe_e0dd_f00d
	vmPoisonByte = 0xa5
)

// Errors a run returns, wrapped in a *vmError that names the pc.
var (
	// errVMInstruction is an undefined opcode, a reserved field that is
	// not zero, a register beyond r10, a write to r10, or a code length
	// that is not a whole number of instructions.
	errVMInstruction = errors.New("ebpf vm: invalid instruction")
	// errVMAccess is a load, store or atomic outside the region and the
	// live frames.
	errVMAccess = errors.New("ebpf vm: access out of bounds")
	// errVMMisaligned is an atomic at an address that is not a multiple
	// of its size.
	errVMMisaligned = errors.New("ebpf vm: misaligned atomic")
	// errVMHelper is a helper or kfunc call.
	errVMHelper = errors.New("ebpf vm: unknown helper")
	// errVMDepth is a pseudo call beyond the frame limit.
	errVMDepth = errors.New("ebpf vm: call depth exceeded")
	// errVMSteps is the instruction budget running out.
	errVMSteps = errors.New("ebpf vm: instruction limit exceeded")
	// errVMPC is an entry, jump, call or fall-through outside the program.
	errVMPC = errors.New("ebpf vm: pc out of program")
)

// vmError is a run's failure at one instruction.
type vmError struct {
	pc     int   // instruction index; -1 when not at an instruction
	depth  int   // frame depth, 0 for the entry
	kind   error // one of the errVM sentinels
	detail string
}

func (e *vmError) Error() string {
	if e.pc < 0 {
		return fmt.Sprintf("%v: %s", e.kind, e.detail)
	}
	return fmt.Sprintf("%v at pc %d (depth %d): %s", e.kind, e.pc, e.depth, e.detail)
}

func (e *vmError) Unwrap() error { return e.kind }

// vmInsn is one decoded instruction slot.
type vmInsn struct {
	op       uint8
	dst, src uint8
	off      int16
	imm      int32
}

// vmProgram is decoded code, reusable across runs.
type vmProgram struct {
	insns []vmInsn
}

// newVMProgram decodes code, a sequence of 8-byte little-endian slots.
func newVMProgram(code []byte) (*vmProgram, error) {
	if len(code)%8 != 0 {
		return nil, &vmError{pc: -1, kind: errVMInstruction,
			detail: fmt.Sprintf("code length %d is not a multiple of 8", len(code))}
	}
	p := &vmProgram{insns: make([]vmInsn, len(code)/8)}
	for i := range p.insns {
		b := code[8*i:]
		p.insns[i] = vmInsn{
			op:  b[0],
			dst: b[1] & 0x0f,
			src: b[1] >> 4,
			off: int16(binary.LittleEndian.Uint16(b[2:])),
			imm: int32(binary.LittleEndian.Uint32(b[4:])),
		}
	}
	return p, nil
}

// vmConfig bounds a run. Zero fields take the defaults.
type vmConfig struct {
	limit     int // instructions executed; vmDefaultLimit
	maxDepth  int // frames, the entry's included; vmDefaultMaxDepth
	frameSize int // bytes per frame, at most vmFrameStride; vmDefaultFrameSize
}

// vmResult is a finished run.
type vmResult struct {
	r0       uint64
	steps    int // instructions executed, lddw counting once
	maxDepth int // deepest frame used, 0 when no call was made
	// maxStack is the most bytes below r10 that any frame touched: the
	// distance from r10 to the lowest byte of any stack access.
	maxStack int
}

// runVM runs code from instruction index entry with the default frame size
// and depth limit. args go in r1-r5, except that a non-nil memory is the
// region and r1 holds its base, vmRegionBase, instead of args[0]. limit is
// the instruction budget, vmDefaultLimit when not positive. The result is
// r0 at the entry's exit.
func runVM(code []byte, entry int, args [5]uint64, memory []byte, limit int) (uint64, error) {
	p, err := newVMProgram(code)
	if err != nil {
		return 0, err
	}
	res, err := p.run(vmConfig{limit: limit}, entry, args, memory)
	return res.r0, err
}

// vmFrame is the caller state a pseudo call saves.
type vmFrame struct {
	ret  int // pc to resume at
	regs [4]uint64
	r10  uint64
}

type vmMachine struct {
	p         *vmProgram
	cfg       vmConfig
	reg       [11]uint64
	memory    []byte
	hasRegion bool
	stack     [][]byte  // frames, allocated as calls first reach them
	calls     []vmFrame // saved callers; len(calls) is the current depth
	res       vmResult
	pc        int
}

func vmFrameStart(depth int) uint64 { return vmStackBase + uint64(depth)*vmFrameStride }

// run runs the program from entry; see runVM for args and memory.
func (p *vmProgram) run(cfg vmConfig, entry int, args [5]uint64, memory []byte) (vmResult, error) {
	if cfg.limit <= 0 {
		cfg.limit = vmDefaultLimit
	}
	if cfg.maxDepth <= 0 {
		cfg.maxDepth = vmDefaultMaxDepth
	}
	if cfg.frameSize <= 0 {
		cfg.frameSize = vmDefaultFrameSize
	}
	if cfg.frameSize > vmFrameStride {
		return vmResult{}, &vmError{pc: -1, kind: errVMInstruction,
			detail: fmt.Sprintf("frame size %d exceeds %d", cfg.frameSize, vmFrameStride)}
	}
	if uint64(len(memory)) > vmStackBase-vmRegionBase {
		return vmResult{}, &vmError{pc: -1, kind: errVMAccess,
			detail: fmt.Sprintf("region of %d bytes overlaps the stack", len(memory))}
	}
	m := &vmMachine{p: p, cfg: cfg, memory: memory, hasRegion: memory != nil}
	if entry < 0 || entry >= len(p.insns) {
		return m.res, &vmError{pc: -1, kind: errVMPC,
			detail: fmt.Sprintf("entry %d outside %d instructions", entry, len(p.insns))}
	}
	copy(m.reg[1:6], args[:])
	if m.hasRegion {
		m.reg[1] = vmRegionBase
	}
	m.reg[0] = vmPoison
	for r := 6; r <= 9; r++ {
		m.reg[r] = vmPoison
	}
	m.enterFrame()
	m.pc = entry
	err := m.loop()
	m.res.r0 = m.reg[0]
	return m.res, err
}

// enterFrame poisons the frame at the current depth and points r10 at its
// end.
func (m *vmMachine) enterFrame() {
	d := len(m.calls)
	for len(m.stack) <= d {
		m.stack = append(m.stack, make([]byte, m.cfg.frameSize))
	}
	f := m.stack[d]
	for i := range f {
		f[i] = vmPoisonByte
	}
	m.reg[10] = vmFrameStart(d) + uint64(m.cfg.frameSize)
	if d > m.res.maxDepth {
		m.res.maxDepth = d
	}
}

func (m *vmMachine) fail(kind error, format string, a ...any) error {
	return &vmError{pc: m.pc, depth: len(m.calls), kind: kind, detail: fmt.Sprintf(format, a...)}
}

func (m *vmMachine) bad(in vmInsn, why string) error {
	return m.fail(errVMInstruction, "%s (op %#02x dst r%d src r%d off %d imm %d)",
		why, in.op, in.dst, in.src, in.off, in.imm)
}

// access resolves size bytes at addr in the region or a live frame.
func (m *vmMachine) access(addr uint64, size int) ([]byte, error) {
	n := uint64(size)
	if m.hasRegion && addr >= vmRegionBase {
		if i := addr - vmRegionBase; i <= uint64(len(m.memory)) && n <= uint64(len(m.memory))-i {
			return m.memory[i : i+n], nil
		}
	}
	if addr >= vmStackBase {
		rel := addr - vmStackBase
		d, o := rel/vmFrameStride, rel%vmFrameStride
		if d <= uint64(len(m.calls)) && o+n <= uint64(m.cfg.frameSize) {
			if below := m.cfg.frameSize - int(o); below > m.res.maxStack {
				m.res.maxStack = below
			}
			return m.stack[d][o : o+n], nil
		}
	}
	return nil, m.fail(errVMAccess, "%d bytes at %#x", size, addr)
}

func vmLoad(b []byte) uint64 {
	switch len(b) {
	case 1:
		return uint64(b[0])
	case 2:
		return uint64(binary.LittleEndian.Uint16(b))
	case 4:
		return uint64(binary.LittleEndian.Uint32(b))
	}
	return binary.LittleEndian.Uint64(b)
}

func vmStore(b []byte, v uint64) {
	switch len(b) {
	case 1:
		b[0] = uint8(v)
	case 2:
		binary.LittleEndian.PutUint16(b, uint16(v))
	case 4:
		binary.LittleEndian.PutUint32(b, uint32(v))
	default:
		binary.LittleEndian.PutUint64(b, v)
	}
}

func vmSizeBytes(op uint8) int {
	switch op & 0x18 {
	case vmSizeW:
		return 4
	case vmSizeH:
		return 2
	case vmSizeB:
		return 1
	}
	return 8
}

// vmSignExtend sign-extends the low size bytes of v.
func vmSignExtend(v uint64, size int) uint64 {
	s := 64 - 8*uint(size)
	return uint64(int64(v<<s) >> s)
}

// jump moves pc by delta from the next instruction.
func (m *vmMachine) jump(delta int64) error {
	t := int64(m.pc) + 1 + delta
	if t < 0 || t >= int64(len(m.p.insns)) {
		return m.fail(errVMPC, "jump to %d outside %d instructions", t, len(m.p.insns))
	}
	m.pc = int(t)
	return nil
}

func (m *vmMachine) loop() error {
	for {
		if m.pc >= len(m.p.insns) {
			return m.fail(errVMPC, "fell off the end of %d instructions", len(m.p.insns))
		}
		if m.res.steps >= m.cfg.limit {
			return m.fail(errVMSteps, "%d instructions", m.cfg.limit)
		}
		m.res.steps++
		in := m.p.insns[m.pc]
		if in.dst > 10 || in.src > 10 {
			return m.bad(in, "register beyond r10")
		}
		var err error
		done := false
		switch in.op & 0x07 {
		case vmClassALU, vmClassALU64:
			err = m.alu(in)
		case vmClassJMP, vmClassJMP32:
			done, err = m.branch(in)
			if err != nil || done {
				return err
			}
			continue // branch set pc
		case vmClassLD:
			err = m.lddw(in)
			if err == nil {
				continue // lddw set pc
			}
		case vmClassLDX:
			err = m.ldx(in)
		case vmClassST, vmClassSTX:
			err = m.store(in)
		}
		if err != nil {
			return err
		}
		m.pc++
	}
}

// setReg writes dst, refusing r10.
func (m *vmMachine) setReg(in vmInsn, r uint8, v uint64) error {
	if r == 10 {
		return m.bad(in, "write to r10")
	}
	m.reg[r] = v
	return nil
}

func (m *vmMachine) alu(in vmInsn) error {
	is64 := in.op&0x07 == vmClassALU64
	code := in.op & 0xf0
	x := in.op&vmSourceX != 0
	if code == vmEnd {
		return m.byteSwap(in, is64, x)
	}
	if x && in.imm != 0 {
		return m.bad(in, "imm of a register form")
	}
	if !x && in.src != 0 {
		return m.bad(in, "src of an immediate form")
	}
	// The offset selects the signed division and remainder and the
	// sign-extending moves; elsewhere it is reserved.
	switch {
	case in.off == 0:
	case (code == vmDiv || code == vmMod) && in.off == 1:
	case code == vmMov && x && (in.off == 8 || in.off == 16 || (is64 && in.off == 32)):
	default:
		return m.bad(in, "offset")
	}
	if code > vmEnd {
		return m.bad(in, "ALU opcode")
	}
	a := m.reg[in.dst]
	// b is the source operand: a register, or imm sign-extended to 64 bits
	// (ALU64) or taken as its 32 bits (ALU, where only the low half counts).
	var b uint64
	if x {
		b = m.reg[in.src]
	} else {
		b = uint64(int64(in.imm))
	}
	var v uint64
	switch code {
	case vmNeg:
		if x || in.imm != 0 {
			return m.bad(in, "neg takes no operand")
		}
		v = -a
		if !is64 {
			v = uint64(uint32(v))
		}
	default:
		if is64 {
			v = vmALU64(code, in.off, a, b)
		} else {
			v = uint64(vmALU32(code, in.off, uint32(a), uint32(b)))
		}
	}
	return m.setReg(in, in.dst, v)
}

// byteSwap runs END, where the source bit is the byte order (ALU) and
// the imm is the width.
func (m *vmMachine) byteSwap(in vmInsn, is64, x bool) error {
	if in.src != 0 || in.off != 0 {
		return m.bad(in, "byte swap src or offset")
	}
	a := m.reg[in.dst]
	var v uint64
	if in.imm != 16 && in.imm != 32 && in.imm != 64 {
		return m.bad(in, "byte swap width")
	}
	if is64 && x {
		return m.bad(in, "ALU64 byte swap with source X")
	}
	// ALU64 is the unconditional swap; ALU swaps to the source bit's
	// order, and to little-endian only truncates on this
	// little-endian machine.
	swap := is64 || in.op&vmSourceX == vmToBE
	switch in.imm {
	case 16:
		v = uint64(uint16(a))
		if swap {
			v = uint64(bits.ReverseBytes16(uint16(a)))
		}
	case 32:
		v = uint64(uint32(a))
		if swap {
			v = uint64(bits.ReverseBytes32(uint32(a)))
		}
	default:
		v = a
		if swap {
			v = bits.ReverseBytes64(a)
		}
	}
	// The result is already of the swap's width: no 32-bit
	// truncation applies to it.
	return m.setReg(in, in.dst, v)
}

// vmALU64 is a 64-bit binary operation; off selects the signed and
// sign-extending forms, already validated.
func vmALU64(code uint8, off int16, a, b uint64) uint64 {
	switch code {
	case vmAdd:
		return a + b
	case vmSub:
		return a - b
	case vmMul:
		return a * b
	case vmDiv:
		if b == 0 {
			return 0
		}
		if off == 1 {
			// Go defines MinInt64 / -1 as MinInt64.
			return uint64(int64(a) / int64(b))
		}
		return a / b
	case vmMod:
		if b == 0 {
			return a
		}
		if off == 1 {
			return uint64(int64(a) % int64(b))
		}
		return a % b
	case vmOr:
		return a | b
	case vmAnd:
		return a & b
	case vmXor:
		return a ^ b
	case vmLsh:
		return a << (b & 63)
	case vmRsh:
		return a >> (b & 63)
	case vmArsh:
		return uint64(int64(a) >> (b & 63))
	case vmMov:
		if off != 0 {
			return vmSignExtend(b, int(off)/8)
		}
		return b
	}
	panic("unreachable")
}

// vmALU32 is the 32-bit form of vmALU64.
func vmALU32(code uint8, off int16, a, b uint32) uint32 {
	switch code {
	case vmAdd:
		return a + b
	case vmSub:
		return a - b
	case vmMul:
		return a * b
	case vmDiv:
		if b == 0 {
			return 0
		}
		if off == 1 {
			return uint32(int32(a) / int32(b))
		}
		return a / b
	case vmMod:
		if b == 0 {
			return a
		}
		if off == 1 {
			return uint32(int32(a) % int32(b))
		}
		return a % b
	case vmOr:
		return a | b
	case vmAnd:
		return a & b
	case vmXor:
		return a ^ b
	case vmLsh:
		return a << (b & 31)
	case vmRsh:
		return a >> (b & 31)
	case vmArsh:
		return uint32(int32(a) >> (b & 31))
	case vmMov:
		if off != 0 {
			return uint32(vmSignExtend(uint64(b), int(off)/8))
		}
		return b
	}
	panic("unreachable")
}

// branch runs a JMP or JMP32 instruction and sets pc; done reports the
// entry's exit.
func (m *vmMachine) branch(in vmInsn) (done bool, err error) {
	is32 := in.op&0x07 == vmClassJMP32
	code := in.op & 0xf0
	x := in.op&vmSourceX != 0
	switch code {
	case vmJa:
		if x || in.dst != 0 || in.src != 0 {
			return false, m.bad(in, "ja fields")
		}
		if is32 {
			// gotol: the 32-bit imm is the offset.
			if in.off != 0 {
				return false, m.bad(in, "gotol offset")
			}
			return false, m.jump(int64(in.imm))
		}
		if in.imm != 0 {
			return false, m.bad(in, "ja imm")
		}
		return false, m.jump(int64(in.off))
	case vmCall:
		if is32 || x || in.dst != 0 || in.off != 0 {
			return false, m.bad(in, "call fields")
		}
		switch in.src {
		case vmCallHelper, vmCallKfunc:
			return false, m.fail(errVMHelper, "call src %d imm %d", in.src, in.imm)
		case vmCallPseudo:
		default:
			return false, m.bad(in, "call src")
		}
		if len(m.calls)+1 >= m.cfg.maxDepth {
			return false, m.fail(errVMDepth, "%d frames", m.cfg.maxDepth)
		}
		t := int64(m.pc) + 1 + int64(in.imm)
		if t < 0 || t >= int64(len(m.p.insns)) {
			return false, m.fail(errVMPC, "call to %d outside %d instructions", t, len(m.p.insns))
		}
		f := vmFrame{ret: m.pc + 1, r10: m.reg[10]}
		copy(f.regs[:], m.reg[6:10])
		m.calls = append(m.calls, f)
		m.enterFrame()
		m.reg[0] = vmPoison
		for r := 6; r <= 9; r++ {
			m.reg[r] = vmPoison
		}
		m.pc = int(t)
		return false, nil
	case vmExit:
		if is32 || x || in.dst != 0 || in.src != 0 || in.off != 0 || in.imm != 0 {
			return false, m.bad(in, "exit fields")
		}
		n := len(m.calls)
		if n == 0 {
			return true, nil
		}
		f := m.calls[n-1]
		m.calls = m.calls[:n-1]
		copy(m.reg[6:10], f.regs[:])
		m.reg[10] = f.r10
		for r := 1; r <= 5; r++ {
			m.reg[r] = vmPoison
		}
		m.pc = f.ret
		return false, nil
	}
	if x && in.imm != 0 {
		return false, m.bad(in, "imm of a register form")
	}
	if !x && in.src != 0 {
		return false, m.bad(in, "src of an immediate form")
	}
	a := m.reg[in.dst]
	var b uint64
	if x {
		b = m.reg[in.src]
	} else {
		b = uint64(int64(in.imm))
	}
	// Signed views; JMP32 compares the low halves only.
	sa, sb := int64(a), int64(b)
	if is32 {
		a, b = uint64(uint32(a)), uint64(uint32(b))
		sa, sb = int64(int32(a)), int64(int32(b))
	}
	var taken bool
	switch code {
	case vmJeq:
		taken = a == b
	case vmJne:
		taken = a != b
	case vmJgt:
		taken = a > b
	case vmJge:
		taken = a >= b
	case vmJlt:
		taken = a < b
	case vmJle:
		taken = a <= b
	case vmJset:
		taken = a&b != 0
	case vmJsgt:
		taken = sa > sb
	case vmJsge:
		taken = sa >= sb
	case vmJslt:
		taken = sa < sb
	case vmJsle:
		taken = sa <= sb
	default:
		return false, m.bad(in, "jump opcode")
	}
	if !taken {
		m.pc++
		return false, nil
	}
	return false, m.jump(int64(in.off))
}

// lddw loads a 64-bit immediate from two slots and steps over both.
func (m *vmMachine) lddw(in vmInsn) error {
	if in.op != vmClassLD|vmModeIMM|vmSizeDW {
		return m.bad(in, "LD opcode")
	}
	if in.src != 0 || in.off != 0 {
		// src 1-6 are the kernel's map and pseudo-address forms.
		return m.bad(in, "lddw src or offset")
	}
	if m.pc+1 >= len(m.p.insns) {
		return m.fail(errVMInstruction, "lddw without its second slot")
	}
	hi := m.p.insns[m.pc+1]
	if hi.op != 0 || hi.dst != 0 || hi.src != 0 || hi.off != 0 {
		return m.bad(hi, "lddw second slot")
	}
	v := uint64(uint32(in.imm)) | uint64(uint32(hi.imm))<<32
	if err := m.setReg(in, in.dst, v); err != nil {
		return err
	}
	m.pc += 2
	return nil
}

func (m *vmMachine) ldx(in vmInsn) error {
	mode := in.op & 0xe0
	size := vmSizeBytes(in.op)
	if (mode != vmModeMEM && mode != vmModeMEMSX) || (mode == vmModeMEMSX && size == 8) {
		return m.bad(in, "LDX mode")
	}
	if in.imm != 0 {
		return m.bad(in, "LDX imm")
	}
	b, err := m.access(m.reg[in.src]+uint64(int64(in.off)), size)
	if err != nil {
		return err
	}
	v := vmLoad(b)
	if mode == vmModeMEMSX {
		v = vmSignExtend(v, size)
	}
	return m.setReg(in, in.dst, v)
}

func (m *vmMachine) store(in vmInsn) error {
	mode := in.op & 0xe0
	size := vmSizeBytes(in.op)
	addr := m.reg[in.dst] + uint64(int64(in.off))
	if in.op&0x07 == vmClassST {
		if mode != vmModeMEM {
			return m.bad(in, "ST mode")
		}
		if in.src != 0 {
			return m.bad(in, "ST src")
		}
		b, err := m.access(addr, size)
		if err != nil {
			return err
		}
		vmStore(b, uint64(int64(in.imm)))
		return nil
	}
	switch mode {
	case vmModeMEM:
		if in.imm != 0 {
			return m.bad(in, "STX imm")
		}
		b, err := m.access(addr, size)
		if err != nil {
			return err
		}
		vmStore(b, m.reg[in.src])
		return nil
	case vmModeATOMIC:
		return m.atomic(in, addr, size)
	}
	return m.bad(in, "STX mode")
}

func (m *vmMachine) atomic(in vmInsn, addr uint64, size int) error {
	if size != 4 && size != 8 {
		return m.bad(in, "atomic size")
	}
	op := uint32(in.imm)
	switch op {
	case vmAdd, vmOr, vmAnd, vmXor,
		vmAdd | vmAtomicFetch, vmOr | vmAtomicFetch, vmAnd | vmAtomicFetch, vmXor | vmAtomicFetch,
		vmAtomicXchg, vmAtomicCmpxchg:
	default:
		return m.bad(in, "atomic operation")
	}
	b, err := m.access(addr, size)
	if err != nil {
		return err
	}
	if addr%uint64(size) != 0 {
		return m.fail(errVMMisaligned, "%d bytes at %#x", size, addr)
	}
	old := vmLoad(b)
	src := m.reg[in.src]
	if size == 4 {
		src = uint64(uint32(src))
	}
	var v uint64
	switch op &^ vmAtomicFetch {
	case vmAdd:
		v = old + src
	case vmOr:
		v = old | src
	case vmAnd:
		v = old & src
	case vmXor:
		v = old ^ src
	case vmAtomicXchg &^ vmAtomicFetch:
		v = src
	case vmAtomicCmpxchg &^ vmAtomicFetch:
		// r0 is the expected value, its low half at 32 bits, and receives
		// the old one.
		want := m.reg[0]
		if size == 4 {
			want = uint64(uint32(want))
		}
		v = old
		if old == want {
			v = src
		}
		vmStore(b, v)
		m.reg[0] = old
		return nil
	}
	if op&vmAtomicFetch != 0 {
		// The old value, zero-extended at 32 bits, goes to src.
		if err := m.setReg(in, in.src, old); err != nil {
			return err
		}
	}
	vmStore(b, v)
	return nil
}
