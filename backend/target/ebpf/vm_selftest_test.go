package ebpf

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

// vmAsm hand-assembles instructions for the interpreter's self-tests.
type vmAsm struct {
	code []byte
}

// ins appends one slot, encoded the RFC 9669 way: opcode, the registers
// byte (dst in the low nibble, src in the high one), a little-endian
// 16-bit offset and a little-endian 32-bit immediate.
func (a *vmAsm) ins(op, dst, src uint8, off int16, imm int32) *vmAsm {
	var b [8]byte
	b[0] = op
	b[1] = dst&0x0f | src<<4
	binary.LittleEndian.PutUint16(b[2:], uint16(off))
	binary.LittleEndian.PutUint32(b[4:], uint32(imm))
	a.code = append(a.code, b[:]...)
	return a
}

// lddw appends the two slots that load v into dst.
func (a *vmAsm) lddw(dst uint8, v uint64) *vmAsm {
	a.ins(vmClassLD|vmModeIMM|vmSizeDW, dst, 0, 0, int32(uint32(v)))
	return a.ins(0, 0, 0, 0, int32(uint32(v>>32)))
}

func (a *vmAsm) exit() *vmAsm { return a.ins(vmClassJMP|vmExit, 0, 0, 0, 0) }

// mov64 is ALU64 mov dst, imm.
func (a *vmAsm) mov64(dst uint8, imm int32) *vmAsm {
	return a.ins(vmClassALU64|vmMov|vmSourceK, dst, 0, 0, imm)
}

// movr is ALU64 mov dst, src.
func (a *vmAsm) movr(dst, src uint8) *vmAsm {
	return a.ins(vmClassALU64|vmMov|vmSourceX, dst, src, 0, 0)
}

// call is a pseudo call to the instruction at pc+imm+1.
func (a *vmAsm) call(imm int32) *vmAsm {
	return a.ins(vmClassJMP|vmCall, 0, vmCallPseudo, 0, imm)
}

func (a *vmAsm) pc() int { return len(a.code) / 8 }

func vmMustRun(t *testing.T, code []byte, args [5]uint64, memory []byte) uint64 {
	t.Helper()
	r0, err := runVM(code, 0, args, memory, 0)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return r0
}

func vmWantErr(t *testing.T, code []byte, memory []byte, limit int, want error) *vmError {
	t.Helper()
	_, err := runVM(code, 0, [5]uint64{}, memory, limit)
	if !errors.Is(err, want) {
		t.Fatalf("error %v, want %v", err, want)
	}
	var ve *vmError
	if !errors.As(err, &ve) {
		t.Fatalf("error %T is not a *vmError", err)
	}
	return ve
}

const vmMinInt64 = 1 << 63

// TestVMALU checks every arithmetic operation in both widths and both
// source forms: r0 = a, r1 = b (register forms) or imm, then op r0.
func TestVMALU(t *testing.T) {
	const (
		a32 = vmClassALU
		a64 = vmClassALU64
		k   = vmSourceK
		x   = vmSourceX
	)
	cases := []struct {
		name string
		op   uint8
		off  int16
		a, b uint64 // b is r1 for register forms
		imm  int32  // the immediate for immediate forms
		want uint64
	}{
		// add, sub, mul: wrapping, and ALU32 ignoring and zeroing the
		// upper half.
		{"add64", a64 | vmAdd | x, 0, 1<<63 + 5, 1<<63 + 7, 0, 12},
		{"add32 wraps", a32 | vmAdd | x, 0, 0xffff_ffff, 1, 0, 0},
		{"add32 zero-extends", a32 | vmAdd | x, 0, 0x1234_5678_ffff_fff0, 0x10_0000_0001, 0, 0xffff_fff1},
		{"add64 imm sign-extends", a64 | vmAdd | k, 0, 0, 0, -1, math.MaxUint64},
		{"add32 imm", a32 | vmAdd | k, 0, 0xaaaa_0000_0000_0001, 0, -1, 0},
		{"sub64", a64 | vmSub | x, 0, 3, 5, 0, math.MaxUint64 - 1},
		{"sub32", a32 | vmSub | x, 0, 3, 5, 0, 0xffff_fffe},
		{"sub64 imm", a64 | vmSub | k, 0, 10, 0, -6, 16},
		{"mul64", a64 | vmMul | x, 0, 0x1_0000_0001, 0x1_0000_0001, 0, 0x2_0000_0001},
		{"mul32", a32 | vmMul | x, 0, 0x1_8000_0001, 3, 0, 0x8000_0003},
		{"mul64 imm", a64 | vmMul | k, 0, 7, 0, -3, uint64(math.MaxUint64 - 20)},
		{"mul32 imm", a32 | vmMul | k, 0, 7, 0, -3, 0xffff_ffeb},

		// Unsigned division and remainder, including by zero and by the
		// immediate's unsigned view.
		{"div64", a64 | vmDiv | x, 0, 100, 7, 0, 14},
		{"div64 by zero", a64 | vmDiv | x, 0, 100, 0, 0, 0},
		{"div32 by zero", a32 | vmDiv | x, 0, 100, 0, 0, 0},
		{"div32 high bits of src ignored", a32 | vmDiv | x, 0, 100, 0x1_0000_0000, 0, 0},
		{"div64 unsigned", a64 | vmDiv | x, 0, math.MaxUint64, 2, 0, math.MaxUint64 / 2},
		{"div32 unsigned", a32 | vmDiv | x, 0, 0xffff_fffe, 2, 0, 0x7fff_ffff},
		{"div64 imm -1 is 2^64-1", a64 | vmDiv | k, 0, math.MaxUint64, 0, -1, 1},
		{"div32 imm -1 is 2^32-1", a32 | vmDiv | k, 0, 0xffff_ffff, 0, -1, 1},
		{"div64 imm zero", a64 | vmDiv | k, 0, 5, 0, 0, 0},
		{"mod64", a64 | vmMod | x, 0, 100, 7, 0, 2},
		{"mod64 by zero keeps dst", a64 | vmMod | x, 0, 0xdead_beef_0000_0064, 0, 0, 0xdead_beef_0000_0064},
		{"mod32 by zero zero-extends dst", a32 | vmMod | x, 0, 0xdead_beef_0000_0064, 0, 0, 0x64},
		{"mod32 imm by zero", a32 | vmMod | k, 0, 0xdead_beef_0000_0064, 0, 0, 0x64},
		{"mod64 imm -1", a64 | vmMod | k, 0, 5, 0, -1, 5},
		{"mod32 unsigned", a32 | vmMod | x, 0, 0xffff_ffff, 10, 0, 5},

		// Signed division and remainder (v4, offset 1).
		{"sdiv64", a64 | vmDiv | x, 1, uint64(-7 & math.MaxUint64), 2, 0, uint64(-3 & math.MaxUint64)},
		{"sdiv64 imm", a64 | vmDiv | k, 1, 7, 0, -2, uint64(-3 & math.MaxUint64)},
		{"sdiv32", a32 | vmDiv | x, 1, 0xffff_fff9, 2, 0, 0xffff_fffd},
		{"sdiv32 imm", a32 | vmDiv | k, 1, 7, 0, -2, 0xffff_fffd},
		{"sdiv64 by zero", a64 | vmDiv | x, 1, 7, 0, 0, 0},
		{"sdiv32 by zero", a32 | vmDiv | x, 1, 7, 0, 0, 0},
		{"sdiv64 MIN/-1", a64 | vmDiv | x, 1, vmMinInt64, math.MaxUint64, 0, vmMinInt64},
		{"sdiv64 imm MIN/-1", a64 | vmDiv | k, 1, vmMinInt64, 0, -1, vmMinInt64},
		{"sdiv32 MIN/-1", a32 | vmDiv | x, 1, 0x8000_0000, 0xffff_ffff, 0, 0x8000_0000},
		{"sdiv32 imm MIN/-1", a32 | vmDiv | k, 1, 0xffff_ffff_8000_0000, 0, -1, 0x8000_0000},
		{"smod64", a64 | vmMod | x, 1, uint64(-7 & math.MaxUint64), 2, 0, math.MaxUint64},
		{"smod64 dividend's sign", a64 | vmMod | x, 1, 7, uint64(-2 & math.MaxUint64), 0, 1},
		{"smod32", a32 | vmMod | x, 1, 0xffff_fff9, 2, 0, 0xffff_ffff},
		{"smod32 imm", a32 | vmMod | k, 1, 7, 0, -2, 1},
		{"smod64 MIN%-1", a64 | vmMod | x, 1, vmMinInt64, math.MaxUint64, 0, 0},
		{"smod32 MIN%-1", a32 | vmMod | x, 1, 0x8000_0000, 0xffff_ffff, 0, 0},
		{"smod64 by zero keeps dst", a64 | vmMod | x, 1, 0xdead_beef_0000_0007, 0, 0, 0xdead_beef_0000_0007},
		{"smod32 by zero zero-extends dst", a32 | vmMod | x, 1, 0xdead_beef_ffff_fff9, 0, 0, 0xffff_fff9},

		// Bitwise operations: the immediate is sign-extended at 64 bits.
		{"or64", a64 | vmOr | x, 0, 0xf0, 0x0f_0000_0000, 0, 0x0f_0000_00f0},
		{"or64 imm", a64 | vmOr | k, 0, 1, 0, -2, math.MaxUint64},
		{"or32 imm", a32 | vmOr | k, 0, 0xffff_0000_0000_0001, 0, -2, 0xffff_ffff},
		{"and64", a64 | vmAnd | x, 0, 0xff00_ff00_ff00_ff00, 0x0ff0_0ff0_0ff0_0ff0, 0, 0x0f00_0f00_0f00_0f00},
		{"and64 imm", a64 | vmAnd | k, 0, 0xffff_ffff_ffff_fff3, 0, -4, 0xffff_ffff_ffff_fff0},
		{"and32 imm", a32 | vmAnd | k, 0, 0xffff_ffff_ffff_fff3, 0, -4, 0xffff_fff0},
		{"xor64", a64 | vmXor | x, 0, 0xff, 0x1_0000_000f, 0, 0x1_0000_00f0},
		{"xor64 imm", a64 | vmXor | k, 0, 0, 0, math.MinInt32, 0xffff_ffff_8000_0000},
		{"xor32 imm", a32 | vmXor | k, 0, 0, 0, math.MinInt32, 0x8000_0000},

		// Shifts mask their counts to the width.
		{"lsh64", a64 | vmLsh | x, 0, 1, 63, 0, 1 << 63},
		{"lsh64 by 64 is by 0", a64 | vmLsh | x, 0, 3, 64, 0, 3},
		{"lsh64 by 65 is by 1", a64 | vmLsh | x, 0, 3, 65, 0, 6},
		{"lsh32", a32 | vmLsh | x, 0, 0x1_0000_0003, 31, 0, 0x8000_0000},
		{"lsh32 by 32 is by 0", a32 | vmLsh | x, 0, 0x1_0000_0003, 32, 0, 3},
		{"lsh32 imm", a32 | vmLsh | k, 0, 0xffff_ffff, 0, 4, 0xffff_fff0},
		{"lsh64 imm", a64 | vmLsh | k, 0, 0xffff_ffff, 0, 4, 0xf_ffff_fff0},
		{"rsh64 logical", a64 | vmRsh | x, 0, 1 << 63, 63, 0, 1},
		{"rsh64 by 127 is by 63", a64 | vmRsh | x, 0, 1 << 63, 127, 0, 1},
		{"rsh32 logical", a32 | vmRsh | x, 0, 0xffff_ffff_8000_0000, 31, 0, 1},
		{"rsh32 by 33 is by 1", a32 | vmRsh | x, 0, 0x8000_0000, 33, 0, 0x4000_0000},
		{"rsh64 imm", a64 | vmRsh | k, 0, 0xf0, 0, 4, 0xf},
		{"arsh64", a64 | vmArsh | x, 0, 1 << 63, 63, 0, math.MaxUint64},
		{"arsh64 by 64 is by 0", a64 | vmArsh | x, 0, 1 << 63, 64, 0, 1 << 63},
		{"arsh64 imm", a64 | vmArsh | k, 0, 0xffff_ffff_ffff_ff00, 0, 4, 0xffff_ffff_ffff_fff0},
		{"arsh32", a32 | vmArsh | x, 0, 0x8000_0000, 4, 0, 0xf800_0000},
		{"arsh32 ignores the upper half", a32 | vmArsh | x, 0, 0xffff_ffff_7000_0000, 4, 0, 0x0700_0000},
		{"arsh32 by 36 is by 4", a32 | vmArsh | k, 0, 0x8000_0000, 0, 36, 0xf800_0000},

		// neg.
		{"neg64", a64 | vmNeg | k, 0, 1, 0, 0, math.MaxUint64},
		{"neg64 MIN", a64 | vmNeg | k, 0, vmMinInt64, 0, 0, vmMinInt64},
		{"neg32", a32 | vmNeg | k, 0, 0xffff_ffff_0000_0001, 0, 0, 0xffff_ffff},
		{"neg32 zero", a32 | vmNeg | k, 0, 0xffff_ffff_0000_0000, 0, 0, 0},

		// mov and movsx.
		{"mov64", a64 | vmMov | x, 0, 0, 0x1234_5678_9abc_def0, 0, 0x1234_5678_9abc_def0},
		{"mov32 zero-extends", a32 | vmMov | x, 0, 0, 0x1234_5678_9abc_def0, 0, 0x9abc_def0},
		{"mov64 imm sign-extends", a64 | vmMov | k, 0, 5, 0, -1, math.MaxUint64},
		{"mov32 imm", a32 | vmMov | k, 0, 5, 0, -1, 0xffff_ffff},
		{"movsx64 8", a64 | vmMov | x, 8, 0, 0x1234_5680, 0, 0xffff_ffff_ffff_ff80},
		{"movsx64 8 positive", a64 | vmMov | x, 8, 0, 0xff7f, 0, 0x7f},
		{"movsx64 16", a64 | vmMov | x, 16, 0, 0x1234_8001, 0, 0xffff_ffff_ffff_8001},
		{"movsx64 32", a64 | vmMov | x, 32, 0, 0x1_8000_0001, 0, 0xffff_ffff_8000_0001},
		{"movsx32 8", a32 | vmMov | x, 8, 0, 0x1234_5680, 0, 0xffff_ff80},
		{"movsx32 16", a32 | vmMov | x, 16, 0, 0xffff_ffff_1234_8001, 0, 0xffff_8001},
		{"movsx32 16 positive", a32 | vmMov | x, 16, 0, 0xffff_ffff_ffff_7001, 0, 0x7001},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var a vmAsm
			a.lddw(0, c.a).lddw(1, c.b)
			if c.op&vmSourceX != 0 {
				a.ins(c.op, 0, 1, c.off, 0)
			} else {
				a.ins(c.op, 0, 0, c.off, c.imm)
			}
			a.exit()
			if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != c.want {
				t.Errorf("got %#x, want %#x", got, c.want)
			}
		})
	}
}

// TestVMALUDestination checks that a binary operation reads and writes dst
// and leaves its source alone.
func TestVMALUDestination(t *testing.T) {
	var a vmAsm
	a.mov64(3, 40).mov64(4, 2).
		ins(vmClassALU64|vmAdd|vmSourceX, 3, 4, 0, 0).
		ins(vmClassALU64|vmMul|vmSourceK, 4, 0, 0, 100). // r4 = 200
		movr(0, 3).
		ins(vmClassALU64|vmAdd|vmSourceX, 0, 4, 0, 0).
		exit()
	if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != 242 {
		t.Errorf("got %d, want 242", got)
	}
}

// TestVMByteSwap checks END to either order at each width and the v4
// unconditional swap.
func TestVMByteSwap(t *testing.T) {
	const v = 0x1122_3344_5566_7788
	cases := []struct {
		name string
		op   uint8
		imm  int32
		want uint64
	}{
		{"le16", vmClassALU | vmEnd | vmToLE, 16, 0x7788},
		{"le32", vmClassALU | vmEnd | vmToLE, 32, 0x5566_7788},
		{"le64", vmClassALU | vmEnd | vmToLE, 64, v},
		{"be16", vmClassALU | vmEnd | vmToBE, 16, 0x8877},
		{"be32", vmClassALU | vmEnd | vmToBE, 32, 0x8877_6655},
		{"be64", vmClassALU | vmEnd | vmToBE, 64, 0x8877_6655_4433_2211},
		{"bswap16", vmClassALU64 | vmEnd, 16, 0x8877},
		{"bswap32", vmClassALU64 | vmEnd, 32, 0x8877_6655},
		{"bswap64", vmClassALU64 | vmEnd, 64, 0x8877_6655_4433_2211},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var a vmAsm
			a.lddw(0, v).ins(c.op, 0, 0, 0, c.imm).exit()
			if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != c.want {
				t.Errorf("got %#x, want %#x", got, c.want)
			}
		})
	}
}

// TestVMJumps checks each condition taken and not taken, in both widths
// and source forms: r0 = 1 if the branch on r1 against r2 or imm is taken.
func TestVMJumps(t *testing.T) {
	const (
		j64 = vmClassJMP
		j32 = vmClassJMP32
		k   = vmSourceK
		x   = vmSourceX
		m1  = math.MaxUint64 // -1
	)
	cases := []struct {
		name  string
		op    uint8
		a, b  uint64
		imm   int32
		taken bool
	}{
		{"jeq", j64 | vmJeq | x, 5, 5, 0, true},
		{"jeq not", j64 | vmJeq | x, 5, 6, 0, false},
		{"jeq high half", j64 | vmJeq | x, 1 << 32, 0, 0, false},
		{"jeq32 low half", j32 | vmJeq | x, 1 << 32, 0, 0, true},
		{"jeq imm -1 sign-extends", j64 | vmJeq | k, m1, 0, -1, true},
		{"jeq imm -1 not 2^32-1", j64 | vmJeq | k, 0xffff_ffff, 0, -1, false},
		{"jeq32 imm -1", j32 | vmJeq | k, 0x5_ffff_ffff, 0, -1, true},
		{"jne", j64 | vmJne | x, 5, 6, 0, true},
		{"jne not", j64 | vmJne | k, 5, 0, 5, false},
		{"jne32", j32 | vmJne | x, 0x1_0000_0005, 5, 0, false},
		{"jgt unsigned", j64 | vmJgt | x, m1, 1, 0, true},
		{"jgt equal", j64 | vmJgt | x, 1, 1, 0, false},
		{"jgt imm -1 is huge", j64 | vmJgt | k, 1 << 63, 0, -1, false},
		{"jgt32", j32 | vmJgt | x, 0x1, 0x1_0000_0000, 0, true},
		{"jge equal", j64 | vmJge | x, 7, 7, 0, true},
		{"jge less", j64 | vmJge | k, 6, 0, 7, false},
		{"jge32", j32 | vmJge | k, 0xffff_ffff, 0, -1, true},
		{"jlt", j64 | vmJlt | x, 1, m1, 0, true},
		{"jlt equal", j64 | vmJlt | x, 1, 1, 0, false},
		{"jlt32", j32 | vmJlt | x, 0x1_0000_0001, 2, 0, true},
		{"jle equal", j64 | vmJle | x, 3, 3, 0, true},
		{"jle greater", j64 | vmJle | k, 4, 0, 3, false},
		{"jle32 imm", j32 | vmJle | k, 0xffff_ffff_0000_0003, 0, 3, true},
		{"jset", j64 | vmJset | x, 0b1010, 0b0010, 0, true},
		{"jset not", j64 | vmJset | x, 0b1010, 0b0101, 0, false},
		{"jset high bit imm", j64 | vmJset | k, 1 << 40, 0, -1, true},
		{"jset32 high bit", j32 | vmJset | x, 1 << 40, m1, 0, false},
		{"jsgt", j64 | vmJsgt | x, 1, m1, 0, true},
		{"jsgt not", j64 | vmJsgt | x, m1, 1, 0, false},
		{"jsgt imm", j64 | vmJsgt | k, 0, 0, -1, true},
		{"jsgt32", j32 | vmJsgt | x, 0x1, 0xffff_ffff, 0, true},
		{"jsgt32 low half negative", j32 | vmJsgt | x, 0x8000_0000, 0, 0, false},
		{"jsge equal", j64 | vmJsge | k, m1, 0, -1, true},
		{"jsge less", j64 | vmJsge | x, 1 << 63, 0, 0, false},
		{"jsge32", j32 | vmJsge | k, 0x7fff_ffff, 0, math.MinInt32, true},
		{"jslt", j64 | vmJslt | x, m1, 0, 0, true},
		{"jslt not", j64 | vmJslt | x, 0, m1, 0, false},
		{"jslt imm", j64 | vmJslt | k, 1 << 63, 0, math.MinInt32, true},
		{"jslt32", j32 | vmJslt | x, 0xffff_ffff, 0x1_0000_0000, 0, true},
		{"jsle equal", j64 | vmJsle | x, 1 << 63, 1 << 63, 0, true},
		{"jsle greater", j64 | vmJsle | k, 1, 0, 0, false},
		{"jsle32", j32 | vmJsle | k, 0x1_8000_0000, 0, -1, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var a vmAsm
			a.lddw(1, c.a).lddw(2, c.b).mov64(0, 0)
			if c.op&vmSourceX != 0 {
				a.ins(c.op, 1, 2, 1, 0)
			} else {
				a.ins(c.op, 1, 0, 1, c.imm)
			}
			a.exit().mov64(0, 1).exit()
			got := vmMustRun(t, a.code, [5]uint64{}, nil)
			if (got == 1) != c.taken {
				t.Errorf("taken %v, want %v", got == 1, c.taken)
			}
		})
	}
}

// TestVMLoop counts down from r1 with a backward conditional branch.
func TestVMLoop(t *testing.T) {
	var a vmAsm
	a.mov64(0, 0).
		ins(vmClassALU64|vmAdd|vmSourceX, 0, 1, 0, 0). // 1: r0 += r1
		ins(vmClassALU64|vmSub|vmSourceK, 1, 0, 0, 1).
		ins(vmClassJMP|vmJne|vmSourceK, 1, 0, -3, 0). // to 1
		exit()
	if got := vmMustRun(t, a.code, [5]uint64{10}, nil); got != 55 {
		t.Errorf("got %d, want 55", got)
	}
}

// TestVMJa checks ja forward and backward and gotol, including a gotol
// beyond 16 bits of offset.
func TestVMJa(t *testing.T) {
	var a vmAsm
	a.mov64(0, 1).
		ins(vmClassJMP|vmJa, 0, 0, 2, 0).                // to 4
		ins(vmClassALU64|vmAdd|vmSourceK, 0, 0, 0, 100). // 2: skipped the first time
		exit().                                          // 3
		ins(vmClassALU64|vmAdd|vmSourceK, 0, 0, 0, 10).
		ins(vmClassJMP32|vmJa, 0, 0, 0, 1). // gotol to 7
		exit().
		ins(vmClassJMP|vmJa, 0, 0, -6, 0) // to 2
	if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != 111 {
		t.Errorf("got %d, want 111", got)
	}

	// gotol over 40000 slots, then back.
	const far = 40000
	var b vmAsm
	b.mov64(0, 1).ins(vmClassJMP32|vmJa, 0, 0, 0, far+1) // to far+3
	b.exit()                                             // 2: the return
	for i := 0; i < far; i++ {
		b.mov64(0, 99)
	}
	b.ins(vmClassALU64|vmAdd|vmSourceK, 0, 0, 0, 1). // far+3
								ins(vmClassJMP32|vmJa, 0, 0, 0, -(far + 3)) // to 2
	if got := vmMustRun(t, b.code, [5]uint64{}, nil); got != 2 {
		t.Errorf("far gotol: got %d, want 2", got)
	}
}

// TestVMLddw checks the 64-bit immediate and that jumps count its two
// slots.
func TestVMLddw(t *testing.T) {
	for _, v := range []uint64{0, 1, math.MaxUint64, 0x8000_0000, 0xffff_ffff, 0x1_0000_0000, 0x0123_4567_89ab_cdef, 0xfedc_ba98_7654_3210} {
		var a vmAsm
		a.lddw(0, v).exit()
		if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != v {
			t.Errorf("lddw %#x: got %#x", v, got)
		}
	}
	var a vmAsm
	a.mov64(0, 1).
		ins(vmClassJMP|vmJa, 0, 0, 2, 0). // over the two slots
		lddw(0, 7).
		exit()
	if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != 1 {
		t.Errorf("jump over lddw: got %d, want 1", got)
	}
	// A jump into lddw's second slot finds no instruction there.
	var b vmAsm
	b.mov64(0, 1).
		ins(vmClassJMP|vmJa, 0, 0, 1, 0).
		lddw(0, 7).
		exit()
	vmWantErr(t, b.code, nil, 0, errVMInstruction)
	// lddw as the last slot.
	var c vmAsm
	c.ins(vmClassLD|vmModeIMM|vmSizeDW, 0, 0, 0, 1)
	vmWantErr(t, c.code, nil, 0, errVMInstruction)
	// A second slot with fields other than imm.
	var e vmAsm
	e.ins(vmClassLD|vmModeIMM|vmSizeDW, 0, 0, 0, 1).ins(0, 1, 0, 0, 0).exit()
	vmWantErr(t, e.code, nil, 0, errVMInstruction)
	// The kernel's pseudo forms (src 1-6) are not accepted.
	var d vmAsm
	d.ins(vmClassLD|vmModeIMM|vmSizeDW, 0, 1, 0, 1).ins(0, 0, 0, 0, 0).exit()
	vmWantErr(t, d.code, nil, 0, errVMInstruction)
}

// TestVMArgs checks the entry's arguments and the region base in r1.
func TestVMArgs(t *testing.T) {
	for r := uint8(1); r <= 5; r++ {
		var a vmAsm
		a.movr(0, r).exit()
		args := [5]uint64{11, 22, 33, 44, 55}
		want := args[r-1]
		if got := vmMustRun(t, a.code, args, nil); got != want {
			t.Errorf("r%d without a region: got %d, want %d", r, got, want)
		}
		if r == 1 {
			want = vmRegionBase
		}
		if got := vmMustRun(t, a.code, args, []byte{}); got != want {
			t.Errorf("r%d with a region: got %#x, want %#x", r, got, want)
		}
	}
	// r10 is the top of the entry's frame.
	var a vmAsm
	a.movr(0, 10).exit()
	if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != vmFrameStart(0)+vmDefaultFrameSize {
		t.Errorf("r10 = %#x", got)
	}
	// r0 and r6-r9 start poisoned.
	for _, r := range []uint8{0, 6, 7, 8, 9} {
		var b vmAsm
		b.movr(0, r).exit()
		if got := vmMustRun(t, b.code, [5]uint64{1, 2, 3, 4, 5}, nil); got != vmPoison {
			t.Errorf("r%d starts at %#x", r, got)
		}
	}
	// A later entry.
	var c vmAsm
	c.mov64(0, 1).exit().mov64(0, 2).exit()
	if got, err := runVM(c.code, 2, [5]uint64{}, nil, 0); err != nil || got != 2 {
		t.Errorf("entry 2: got %d, %v", got, err)
	}
}

// TestVMMemory checks LDX, LDXSX, ST and STX at every size, in the region
// and on the stack, with negative and positive offsets.
func TestVMMemory(t *testing.T) {
	sizes := []struct {
		size  uint8
		bytes int
	}{{vmSizeB, 1}, {vmSizeH, 2}, {vmSizeW, 4}, {vmSizeDW, 8}}
	const v = 0x8182_8384_8586_8788
	for _, s := range sizes {
		mask := uint64(math.MaxUint64)
		if s.bytes < 8 {
			mask = 1<<(8*s.bytes) - 1
		}
		sext := vmSignExtend(v&mask, s.bytes)

		// STX to the region at r1+8, read back zero- and sign-extended.
		mem := make([]byte, 32)
		var a vmAsm
		a.lddw(2, v).
			ins(vmClassSTX|vmModeMEM|s.size, 1, 2, 8, 0).
			ins(vmClassLDX|vmModeMEM|s.size, 0, 1, 8, 0).
			exit()
		if got := vmMustRun(t, a.code, [5]uint64{}, mem); got != v&mask {
			t.Errorf("size %d: ldx got %#x, want %#x", s.bytes, got, v&mask)
		}
		want := make([]byte, 32)
		binary.LittleEndian.PutUint64(want[8:], v)
		for i := 8 + s.bytes; i < 16; i++ {
			want[i] = 0
		}
		if string(mem) != string(want) {
			t.Errorf("size %d: memory % x, want % x", s.bytes, mem, want)
		}
		if s.bytes < 8 {
			var b vmAsm
			b.ins(vmClassLDX|vmModeMEMSX|s.size, 0, 1, 8, 0).exit()
			if got := vmMustRun(t, b.code, [5]uint64{}, mem); got != sext {
				t.Errorf("size %d: ldsx got %#x, want %#x", s.bytes, got, sext)
			}
		}

		// ST of an immediate: truncated, sign-extended at 64 bits.
		mem = make([]byte, 16)
		var c vmAsm
		c.mov64(3, 16).
			ins(vmClassALU64|vmAdd|vmSourceX, 3, 1, 0, 0). // r3 = end of region
			ins(vmClassST|vmModeMEM|s.size, 3, 0, -8, -2).
			ins(vmClassLDX|vmModeMEM|s.size, 0, 3, -8, 0).
			exit()
		if got := vmMustRun(t, c.code, [5]uint64{}, mem); got != uint64(math.MaxUint64-1)&mask {
			t.Errorf("size %d: st got %#x", s.bytes, got)
		}

		// The stack, below r10.
		var d vmAsm
		d.lddw(2, v).
			ins(vmClassSTX|vmModeMEM|vmSizeDW, 10, 2, -16, 0).
			ins(vmClassLDX|vmModeMEM|s.size, 0, 10, -16, 0).
			exit()
		if got := vmMustRun(t, d.code, [5]uint64{}, nil); got != v&mask {
			t.Errorf("size %d: stack got %#x", s.bytes, got)
		}
	}
}

// TestVMStackPoison checks that a fresh frame is poisoned, not zero, and
// that maxStack reports the deepest byte touched.
func TestVMStackPoison(t *testing.T) {
	var a vmAsm
	a.ins(vmClassLDX|vmModeMEM|vmSizeB, 0, 10, -100, 0).exit()
	p, err := newVMProgram(a.code)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.run(vmConfig{}, 0, [5]uint64{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.r0 != vmPoisonByte || res.maxStack != 100 || res.steps != 2 || res.maxDepth != 0 {
		t.Errorf("result %+v", res)
	}
}

// TestVMAtomics checks every atomic operation at both widths.
func TestVMAtomics(t *testing.T) {
	const (
		w  = vmSizeW
		dw = vmSizeDW
	)
	cases := []struct {
		name     string
		size     uint8
		op       int32
		old, src uint64 // memory before, src register
		r0       uint64 // r0 before (cmpxchg)
		mem      uint64 // memory after
		fetched  uint64 // src after
		r0After  uint64
	}{
		{"add64", dw, vmAdd, 40, 2, 0, 42, 2, 0},
		{"add64 fetch", dw, vmAdd | vmAtomicFetch, 40, 2, 0, 42, 40, 0},
		{"or64", dw, vmOr, 0xf0, 0x0f_0000_0000, 0, 0x0f_0000_00f0, 0x0f_0000_0000, 0},
		{"or64 fetch", dw, vmOr | vmAtomicFetch, 0xf0, 0x0f, 0, 0xff, 0xf0, 0},
		{"and64", dw, vmAnd, 0xff, 0x1_0000_000f, 0, 0x0f, 0x1_0000_000f, 0},
		{"and64 fetch", dw, vmAnd | vmAtomicFetch, 0xff, 0x0f, 0, 0x0f, 0xff, 0},
		{"xor64", dw, vmXor, 0xff, 0x0f, 0, 0xf0, 0x0f, 0},
		{"xor64 fetch", dw, vmXor | vmAtomicFetch, 0xff, 0x0f, 0, 0xf0, 0xff, 0},
		{"xchg64", dw, vmAtomicXchg, 0x1111_2222_3333_4444, 0x5555, 0, 0x5555, 0x1111_2222_3333_4444, 0},
		{"cmpxchg64 match", dw, vmAtomicCmpxchg, 7, 9, 7, 9, 9, 7},
		{"cmpxchg64 mismatch", dw, vmAtomicCmpxchg, 7, 9, 8, 7, 9, 7},
		{"cmpxchg64 high half differs", dw, vmAtomicCmpxchg, 7, 9, 1<<32 | 7, 7, 9, 7},
		// At 32 bits the upper half of memory (the next word) is left
		// alone, src's upper half is ignored, and fetches zero-extend.
		{"add32", w, vmAdd, 0xffff_ffff, 0xa_0000_0001, 0, 0, 0xa_0000_0001, 0},
		{"add32 fetch", w, vmAdd | vmAtomicFetch, 0xffff_fffe, 1, 0, 0xffff_ffff, 0xffff_fffe, 0},
		{"or32 fetch", w, vmOr | vmAtomicFetch, 0x8000_0000, 1, 0, 0x8000_0001, 0x8000_0000, 0},
		{"and32", w, vmAnd, 0xffff_ffff, 0xff, 0, 0xff, 0xff, 0},
		{"and32 fetch", w, vmAnd | vmAtomicFetch, 0xf0f0_f0f0, 0xffff_0000, 0, 0xf0f0_0000, 0xf0f0_f0f0, 0},
		{"xor32", w, vmXor, 0xffff_ffff, 0xffff_ffff_0000_ffff, 0, 0xffff_0000, 0xffff_ffff_0000_ffff, 0},
		{"xor32 fetch", w, vmXor | vmAtomicFetch, 1, 3, 0, 2, 1, 0},
		{"xchg32", w, vmAtomicXchg, 0x8765_4321, 0xffff_ffff_0000_0001, 0, 1, 0x8765_4321, 0},
		{"cmpxchg32 match low half", w, vmAtomicCmpxchg, 0x8000_0007, 9, 0xdead_0000_8000_0007, 9, 9, 0x8000_0007},
		{"cmpxchg32 mismatch", w, vmAtomicCmpxchg, 7, 9, 8, 7, 9, 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mem := make([]byte, 24)
			binary.LittleEndian.PutUint64(mem[8:], c.old)
			if c.size == w {
				binary.LittleEndian.PutUint32(mem[12:], 0xcafe_babe)
			}
			// r1 is the base; the word is at r1+8. Return r0, and store
			// src at r1+16.
			var a vmAsm
			a.lddw(2, c.src).lddw(0, c.r0).
				ins(vmClassSTX|vmModeATOMIC|c.size, 1, 2, 8, c.op).
				ins(vmClassSTX|vmModeMEM|vmSizeDW, 1, 2, 16, 0).
				exit()
			r0 := vmMustRun(t, a.code, [5]uint64{}, mem)
			var got uint64
			if c.size == w {
				got = uint64(binary.LittleEndian.Uint32(mem[8:]))
				if hi := binary.LittleEndian.Uint32(mem[12:]); hi != 0xcafe_babe {
					t.Errorf("next word %#x", hi)
				}
			} else {
				got = binary.LittleEndian.Uint64(mem[8:])
			}
			if got != c.mem {
				t.Errorf("memory %#x, want %#x", got, c.mem)
			}
			if f := binary.LittleEndian.Uint64(mem[16:]); f != c.fetched {
				t.Errorf("src %#x, want %#x", f, c.fetched)
			}
			if r0 != c.r0After {
				t.Errorf("r0 %#x, want %#x", r0, c.r0After)
			}
		})
	}

	// Atomics work on the stack too.
	var a vmAsm
	a.mov64(2, 5).
		ins(vmClassST|vmModeMEM|vmSizeDW, 10, 0, -8, 37).
		ins(vmClassSTX|vmModeATOMIC|vmSizeDW, 10, 2, -8, vmAdd).
		ins(vmClassLDX|vmModeMEM|vmSizeDW, 0, 10, -8, 0).
		exit()
	if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != 42 {
		t.Errorf("stack atomic: got %d", got)
	}
}

// TestVMAtomicErrors checks misaligned, out-of-range and undefined atomics.
func TestVMAtomicErrors(t *testing.T) {
	for _, c := range []struct {
		name string
		size uint8
		off  int16
		op   int32
		want error
	}{
		{"misaligned64", vmSizeDW, 4, vmAdd, errVMMisaligned},
		{"misaligned32", vmSizeW, 2, vmXor | vmAtomicFetch, errVMMisaligned},
		{"misaligned cmpxchg", vmSizeDW, 1, vmAtomicCmpxchg, errVMMisaligned},
		{"out of range", vmSizeDW, 16, vmAdd, errVMAccess},
		{"straddling the end", vmSizeW, 14, vmAdd, errVMAccess},
		{"byte size", vmSizeB, 0, vmAdd, errVMInstruction},
		{"half size", vmSizeH, 0, vmAdd, errVMInstruction},
		{"sub", vmSizeDW, 0, vmSub, errVMInstruction},
		{"xchg without fetch", vmSizeDW, 0, vmAtomicXchg &^ vmAtomicFetch, errVMInstruction},
		{"cmpxchg without fetch", vmSizeDW, 0, vmAtomicCmpxchg &^ vmAtomicFetch, errVMInstruction},
		{"load-acquire", vmSizeDW, 0, 0x100, errVMInstruction},
	} {
		t.Run(c.name, func(t *testing.T) {
			var a vmAsm
			a.ins(vmClassSTX|vmModeATOMIC|c.size, 1, 2, c.off, c.op).exit()
			vmWantErr(t, a.code, make([]byte, 16), 0, c.want)
		})
	}
	// A fetch into r10.
	var a vmAsm
	a.ins(vmClassSTX|vmModeATOMIC|vmSizeDW, 1, 10, 0, vmAdd|vmAtomicFetch).exit()
	vmWantErr(t, a.code, make([]byte, 16), 0, errVMInstruction)
}

// TestVMCalls checks pseudo calls: arguments, the result, r6-r9 kept for
// the caller, separate frames and poisoned argument registers afterwards.
func TestVMCalls(t *testing.T) {
	// main: r6-r9 = 6..9, [r10-8] = 100, r1 = 3, r2 = 4, call f, then
	// r0 = r0 + r6 + r7 + r8 + r9 + [r10-8].
	// f: clobbers r6-r9, writes [r10-8] = 1000, returns r1*r2.
	var a vmAsm
	a.mov64(6, 6).mov64(7, 7).mov64(8, 8).mov64(9, 9).
		ins(vmClassST|vmModeMEM|vmSizeDW, 10, 0, -8, 100).
		mov64(1, 3).mov64(2, 4)
	callAt := a.pc()
	a.call(0) // patched below
	for r := uint8(6); r <= 9; r++ {
		a.ins(vmClassALU64|vmAdd|vmSourceX, 0, r, 0, 0)
	}
	a.ins(vmClassLDX|vmModeMEM|vmSizeDW, 1, 10, -8, 0).
		ins(vmClassALU64|vmAdd|vmSourceX, 0, 1, 0, 0).
		exit()
	f := a.pc()
	a.mov64(6, 0).mov64(7, 0).mov64(8, 0).mov64(9, 0).
		ins(vmClassST|vmModeMEM|vmSizeDW, 10, 0, -8, 1000).
		movr(0, 1).
		ins(vmClassALU64|vmMul|vmSourceX, 0, 2, 0, 0).
		exit()
	binary.LittleEndian.PutUint32(a.code[8*callAt+4:], uint32(f-callAt-1))
	p, err := newVMProgram(a.code)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.run(vmConfig{}, 0, [5]uint64{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := uint64(12 + 6 + 7 + 8 + 9 + 100); res.r0 != want {
		t.Errorf("got %d, want %d", res.r0, want)
	}
	if res.maxDepth != 1 || res.maxStack != 8 {
		t.Errorf("result %+v", res)
	}

	// The callee sees its own r10, a fresh poisoned frame and poisoned
	// r0 and r6-r9; the caller sees poisoned r1-r5 after the call.
	for _, c := range []struct {
		name   string
		callee func(a *vmAsm)
		after  func(a *vmAsm)
		want   uint64
	}{
		{"callee r10", func(a *vmAsm) { a.movr(0, 10) }, nil, vmFrameStart(1) + vmDefaultFrameSize},
		{"callee frame", func(a *vmAsm) { a.ins(vmClassLDX|vmModeMEM|vmSizeDW, 0, 10, -8, 0) }, nil, 0xa5a5_a5a5_a5a5_a5a5},
		{"callee r0", func(a *vmAsm) {}, nil, vmPoison},
		{"callee r6", func(a *vmAsm) { a.movr(0, 6) }, nil, vmPoison},
		{"callee r9", func(a *vmAsm) { a.movr(0, 9) }, nil, vmPoison},
		{"caller r10 restored", func(a *vmAsm) { a.mov64(0, 0) }, func(a *vmAsm) { a.movr(0, 10) }, vmFrameStart(0) + vmDefaultFrameSize},
		{"caller r1 poisoned", func(a *vmAsm) { a.mov64(0, 0) }, func(a *vmAsm) { a.movr(0, 1) }, vmPoison},
		{"caller r5 poisoned", func(a *vmAsm) { a.mov64(0, 0) }, func(a *vmAsm) { a.movr(0, 5) }, vmPoison},
	} {
		t.Run(c.name, func(t *testing.T) {
			var a vmAsm
			a.mov64(1, 1).mov64(5, 5).mov64(6, 6).mov64(9, 9).
				ins(vmClassST|vmModeMEM|vmSizeDW, 10, 0, -8, 1)
			at := a.pc()
			a.call(0)
			if c.after != nil {
				c.after(&a)
			}
			a.exit()
			f := a.pc()
			c.callee(&a)
			a.exit()
			binary.LittleEndian.PutUint32(a.code[8*at+4:], uint32(f-at-1))
			if got := vmMustRun(t, a.code, [5]uint64{}, nil); got != c.want {
				t.Errorf("got %#x, want %#x", got, c.want)
			}
		})
	}
}

// TestVMCallerFrame checks that a callee may use a pointer into its
// caller's frame, and that a pointer into a returned frame is dead.
func TestVMCallerFrame(t *testing.T) {
	// main passes r10-8 in r1; f adds 5 to it and returns its own r10-8.
	// main then reads its slot (fine) and the callee's (an error).
	build := func(readDead bool) []byte {
		var a vmAsm
		a.ins(vmClassST|vmModeMEM|vmSizeDW, 10, 0, -8, 37).
			movr(1, 10).
			ins(vmClassALU64|vmAdd|vmSourceK, 1, 0, 0, -8).
			call(5).
			ins(vmClassLDX|vmModeMEM|vmSizeDW, 6, 10, -8, 0).
			movr(7, 0)
		if readDead {
			a.ins(vmClassLDX|vmModeMEM|vmSizeDW, 6, 7, 0, 0)
		}
		a.movr(0, 6).exit()
		if !readDead {
			a.ins(vmClassJMP|vmJa, 0, 0, 0, 0) // keep f at the same pc
		}
		// f:
		a.ins(vmClassLDX|vmModeMEM|vmSizeDW, 2, 1, 0, 0).
			ins(vmClassALU64|vmAdd|vmSourceK, 2, 0, 0, 5).
			ins(vmClassSTX|vmModeMEM|vmSizeDW, 1, 2, 0, 0).
			movr(0, 10).
			ins(vmClassALU64|vmAdd|vmSourceK, 0, 0, 0, -8).
			exit()
		return a.code
	}
	// The call at pc 3 targets f at pc 9 in both builds.
	if got := vmMustRun(t, build(false), [5]uint64{}, nil); got != 42 {
		t.Errorf("got %d, want 42", got)
	}
	ve := vmWantErr(t, build(true), nil, 0, errVMAccess)
	if ve.pc != 6 || ve.depth != 0 {
		t.Errorf("error at pc %d depth %d", ve.pc, ve.depth)
	}
}

// TestVMRecursion runs a recursive factorial, which keeps n in r6 across
// its own call.
func TestVMRecursion(t *testing.T) {
	// fact(r1): if r1 <= 1 return 1; r6 = r1; r1--; r0 = fact(r1); r0 *= r6.
	var a vmAsm
	a.ins(vmClassJMP|vmJgt|vmSourceK, 1, 0, 2, 1). // 0
							mov64(0, 1). // 1
							exit().      // 2
							movr(6, 1).  // 3
							ins(vmClassALU64|vmSub|vmSourceK, 1, 0, 0, 1).
							call(-6). // 5: to 0
							ins(vmClassALU64|vmMul|vmSourceX, 0, 6, 0, 0).
							exit()
	p, err := newVMProgram(a.code)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.run(vmConfig{}, 0, [5]uint64{20}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := uint64(1)
	for i := uint64(2); i <= 20; i++ {
		want *= i
	}
	if res.r0 != want || res.maxDepth != 19 {
		t.Errorf("got %d at depth %d, want %d at 19", res.r0, res.maxDepth, want)
	}
	// 64 frames: the entry and 63 calls.
	if _, err := p.run(vmConfig{}, 0, [5]uint64{64}, nil); err != nil {
		t.Errorf("fact(64): %v", err)
	}
	if _, err := p.run(vmConfig{}, 0, [5]uint64{65}, nil); !errors.Is(err, errVMDepth) {
		t.Errorf("fact(65): %v, want %v", err, errVMDepth)
	}
	if _, err := p.run(vmConfig{maxDepth: 4}, 0, [5]uint64{5}, nil); !errors.Is(err, errVMDepth) {
		t.Errorf("fact(5) in 4 frames: %v, want %v", err, errVMDepth)
	}
}

// TestVMAccessErrors checks bounds on the region and the frames.
func TestVMAccessErrors(t *testing.T) {
	ldx := func(src uint8, off int16, size uint8) []byte {
		var a vmAsm
		return a.ins(vmClassLDX|vmModeMEM|size, 0, src, off, 0).exit().code
	}
	stx := func(dst uint8, off int16, size uint8) []byte {
		var a vmAsm
		return a.ins(vmClassSTX|vmModeMEM|size, dst, 0, off, 0).exit().code
	}
	mem := make([]byte, 16)
	ok := []struct {
		name string
		code []byte
	}{
		{"last byte", ldx(1, 15, vmSizeB)},
		{"last word", ldx(1, 8, vmSizeDW)},
		{"frame bottom", ldx(10, -vmDefaultFrameSize, vmSizeDW)},
		{"frame top", stx(10, -8, vmSizeDW)},
	}
	for _, c := range ok {
		if _, err := runVM(c.code, 0, [5]uint64{}, mem, 0); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	bad := []struct {
		name string
		code []byte
		mem  []byte
	}{
		{"past the end", ldx(1, 16, vmSizeB), mem},
		{"straddling the end", ldx(1, 12, vmSizeDW), mem},
		{"store straddling the end", stx(1, 9, vmSizeDW), mem},
		{"st past the end", func() []byte {
			var a vmAsm
			return a.ins(vmClassST|vmModeMEM|vmSizeW, 1, 0, 13, 0).exit().code
		}(), mem},
		{"before the base", ldx(1, -1, vmSizeB), mem},
		{"empty region", ldx(1, 0, vmSizeB), []byte{}},
		{"no region", ldx(1, 0, vmSizeB), nil},
		{"null", ldx(2, 0, vmSizeB), mem},
		{"below the frame", ldx(10, -vmDefaultFrameSize-1, vmSizeB), nil},
		{"straddling the frame bottom", ldx(10, -vmDefaultFrameSize-4, vmSizeDW), nil},
		{"at r10", ldx(10, 0, vmSizeB), nil},
		{"straddling r10", stx(10, -4, vmSizeDW), nil},
		{"above the frame", stx(10, 100, vmSizeB), nil},
		{"far below the frame", ldx(10, math.MinInt16, vmSizeDW), nil},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) { vmWantErr(t, c.code, c.mem, 0, errVMAccess) })
	}
	// The next frame, not live without a call.
	var next vmAsm
	next.movr(2, 10).
		ins(vmClassALU64|vmAdd|vmSourceK, 2, 0, 0, vmFrameStride).
		ins(vmClassLDX|vmModeMEM|vmSizeDW, 0, 2, -8, 0).
		exit()
	vmWantErr(t, next.code, nil, 0, errVMAccess)
	// A wrapping address: r1 = 2^64-1, size 8.
	var a vmAsm
	a.lddw(1, math.MaxUint64).ins(vmClassLDX|vmModeMEM|vmSizeDW, 0, 1, 0, 0).exit()
	vmWantErr(t, a.code, mem, 0, errVMAccess)

	// A frame size other than the default.
	p, err := newVMProgram(ldx(10, -64, vmSizeDW))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.run(vmConfig{frameSize: 64}, 0, [5]uint64{}, nil); err != nil {
		t.Errorf("64-byte frame: %v", err)
	}
	if _, err := p.run(vmConfig{frameSize: 56}, 0, [5]uint64{}, nil); !errors.Is(err, errVMAccess) {
		t.Errorf("56-byte frame: %v", err)
	}
	if _, err := p.run(vmConfig{frameSize: vmFrameStride + 1}, 0, [5]uint64{}, nil); !errors.Is(err, errVMInstruction) {
		t.Errorf("oversized frame: %v", err)
	}
}

// TestVMInstructionErrors checks undefined opcodes, reserved fields and
// writes to r10.
func TestVMInstructionErrors(t *testing.T) {
	type in struct {
		op, dst, src uint8
		off          int16
		imm          int32
	}
	cases := []struct {
		name string
		in   in
	}{
		// Undefined opcodes.
		{"zero opcode", in{0x00, 0, 0, 0, 0}},
		{"LD ABS", in{vmClassLD | 0x20 | vmSizeW, 0, 0, 0, 0}},
		{"LD IND", in{vmClassLD | 0x40 | vmSizeW, 0, 0, 0, 0}},
		{"LD IMM H", in{vmClassLD | vmModeIMM | vmSizeH, 0, 0, 0, 0}},
		{"ALU 0xe0", in{vmClassALU64 | 0xe0, 0, 0, 0, 0}},
		{"ALU 0xf0", in{vmClassALU | 0xf0 | vmSourceX, 0, 1, 0, 0}},
		{"JMP 0xe0", in{vmClassJMP | 0xe0, 0, 0, 0, 0}},
		{"JMP 0xf0", in{vmClassJMP | 0xf0 | vmSourceX, 0, 1, 0, 0}},
		{"JMP32 call", in{vmClassJMP32 | vmCall, 0, vmCallPseudo, 0, 0}},
		{"JMP32 exit", in{vmClassJMP32 | vmExit, 0, 0, 0, 0}},
		{"callx", in{vmClassJMP | vmCall | vmSourceX, 1, 0, 0, 0}},
		{"call src 3", in{vmClassJMP | vmCall, 0, 3, 0, 0}},
		{"LDX IMM mode", in{vmClassLDX | vmModeIMM | vmSizeDW, 0, 1, 0, 0}},
		{"LDXSX DW", in{vmClassLDX | vmModeMEMSX | vmSizeDW, 0, 10, -8, 0}},
		{"ST MEMSX mode", in{vmClassST | vmModeMEMSX | vmSizeW, 10, 0, -8, 0}},
		{"STX MEMSX mode", in{vmClassSTX | vmModeMEMSX | vmSizeW, 10, 0, -8, 0}},
		{"ST ATOMIC", in{vmClassST | vmModeATOMIC | vmSizeDW, 10, 0, -8, 0}},
		{"END width 8", in{vmClassALU | vmEnd | vmToBE, 0, 0, 0, 8}},
		{"END width 0", in{vmClassALU | vmEnd, 0, 0, 0, 0}},
		{"ALU64 END source X", in{vmClassALU64 | vmEnd | vmSourceX, 0, 0, 0, 16}},
		{"NEG source X", in{vmClassALU64 | vmNeg | vmSourceX, 0, 1, 0, 0}},
		{"NEG imm", in{vmClassALU64 | vmNeg, 0, 0, 0, 1}},

		// Offsets outside the v4 forms.
		{"add offset", in{vmClassALU64 | vmAdd | vmSourceX, 0, 1, 1, 0}},
		{"div offset 2", in{vmClassALU64 | vmDiv | vmSourceX, 0, 1, 2, 0}},
		{"mov imm offset 8", in{vmClassALU64 | vmMov, 0, 0, 8, 0}},
		{"movsx offset 1", in{vmClassALU64 | vmMov | vmSourceX, 0, 1, 1, 0}},
		{"movsx32 offset 32", in{vmClassALU | vmMov | vmSourceX, 0, 1, 32, 0}},
		{"END offset", in{vmClassALU | vmEnd, 0, 0, 1, 16}},
		{"gotol offset", in{vmClassJMP32 | vmJa, 0, 0, 1, 0}},
		{"call offset", in{vmClassJMP | vmCall, 0, vmCallPseudo, 1, 0}},

		// Reserved registers and immediates.
		{"ALU K with src", in{vmClassALU64 | vmAdd, 0, 1, 0, 0}},
		{"ALU X with imm", in{vmClassALU64 | vmAdd | vmSourceX, 0, 1, 0, 1}},
		{"JMP K with src", in{vmClassJMP | vmJeq, 0, 1, 0, 0}},
		{"JMP X with imm", in{vmClassJMP32 | vmJeq | vmSourceX, 0, 1, 0, 1}},
		{"ja with imm", in{vmClassJMP | vmJa, 0, 0, 0, 1}},
		{"ja with dst", in{vmClassJMP | vmJa, 1, 0, 0, 0}},
		{"ja source X", in{vmClassJMP | vmJa | vmSourceX, 0, 0, 0, 0}},
		{"exit with imm", in{vmClassJMP | vmExit, 0, 0, 0, 1}},
		{"exit with dst", in{vmClassJMP | vmExit, 1, 0, 0, 0}},
		{"call with dst", in{vmClassJMP | vmCall, 1, vmCallPseudo, 0, 0}},
		{"LDX with imm", in{vmClassLDX | vmModeMEM | vmSizeDW, 0, 10, -8, 1}},
		{"ST with src", in{vmClassST | vmModeMEM | vmSizeDW, 10, 1, -8, 0}},
		{"STX with imm", in{vmClassSTX | vmModeMEM | vmSizeDW, 10, 1, -8, 1}},

		// Registers.
		{"dst r11", in{vmClassALU64 | vmMov, 11, 0, 0, 0}},
		{"src r15", in{vmClassALU64 | vmMov | vmSourceX, 0, 15, 0, 0}},
		{"mov to r10", in{vmClassALU64 | vmMov, 10, 0, 0, 0}},
		{"add32 to r10", in{vmClassALU | vmAdd, 10, 0, 0, 0}},
		{"bswap r10", in{vmClassALU64 | vmEnd, 10, 0, 0, 16}},
		{"ldx to r10", in{vmClassLDX | vmModeMEM | vmSizeDW, 10, 10, -8, 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var a vmAsm
			a.ins(c.in.op, c.in.dst, c.in.src, c.in.off, c.in.imm).exit().exit()
			ve := vmWantErr(t, a.code, nil, 0, errVMInstruction)
			if ve.pc != 0 {
				t.Errorf("error at pc %d", ve.pc)
			}
		})
	}
	// lddw to r10.
	var a vmAsm
	a.lddw(10, 1).exit()
	vmWantErr(t, a.code, nil, 0, errVMInstruction)
	// A code length that is not whole instructions.
	if _, err := runVM(make([]byte, 12), 0, [5]uint64{}, nil, 0); !errors.Is(err, errVMInstruction) {
		t.Errorf("12 bytes: %v", err)
	}
}

// TestVMControlErrors checks helpers, the step limit and pcs outside the
// program.
func TestVMControlErrors(t *testing.T) {
	var a vmAsm
	a.ins(vmClassJMP|vmCall, 0, vmCallHelper, 0, 1).exit()
	vmWantErr(t, a.code, nil, 0, errVMHelper)
	var b vmAsm
	b.ins(vmClassJMP|vmCall, 0, vmCallKfunc, 0, 1).exit()
	vmWantErr(t, b.code, nil, 0, errVMHelper)

	// The step limit: an infinite loop, and a program that needs exactly
	// the limit.
	var c vmAsm
	c.ins(vmClassJMP|vmJa, 0, 0, -1, 0)
	if ve := vmWantErr(t, c.code, nil, 1000, errVMSteps); ve.pc != 0 {
		t.Errorf("step limit at pc %d", ve.pc)
	} else if msg, want := ve.Error(), "ebpf vm: instruction limit exceeded at pc 0 (depth 0): 1000 instructions"; msg != want {
		t.Errorf("message %q, want %q", msg, want)
	}
	vmWantErr(t, c.code, nil, 0, errVMSteps) // the default limit
	var d vmAsm
	d.mov64(0, 1).mov64(0, 2).exit()
	if _, err := runVM(d.code, 0, [5]uint64{}, nil, 3); err != nil {
		t.Errorf("3 steps in 3: %v", err)
	}
	vmWantErr(t, d.code, nil, 2, errVMSteps)

	// pcs outside the program.
	var e vmAsm
	e.mov64(0, 1)
	vmWantErr(t, e.code, nil, 0, errVMPC) // falls off the end
	var f vmAsm
	f.ins(vmClassJMP|vmJa, 0, 0, 5, 0).exit()
	vmWantErr(t, f.code, nil, 0, errVMPC)
	var h vmAsm
	h.mov64(0, 0).ins(vmClassJMP|vmJeq|vmSourceK, 0, 0, -3, 0).exit()
	vmWantErr(t, h.code, nil, 0, errVMPC)
	var i vmAsm
	i.ins(vmClassJMP32|vmJa, 0, 0, 0, 1<<20).exit()
	vmWantErr(t, i.code, nil, 0, errVMPC)
	var j vmAsm
	j.call(-2).exit()
	vmWantErr(t, j.code, nil, 0, errVMPC)
	var k vmAsm
	k.exit()
	for _, entry := range []int{-1, 1} {
		if _, err := runVM(k.code, entry, [5]uint64{}, nil, 0); !errors.Is(err, errVMPC) {
			t.Errorf("entry %d: %v", entry, err)
		}
	}
	if _, err := runVM(nil, 0, [5]uint64{}, nil, 0); !errors.Is(err, errVMPC) {
		t.Errorf("empty program: %v", err)
	}
}
