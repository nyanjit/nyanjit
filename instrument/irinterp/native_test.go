package irinterp_test

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

const native = ir.NativeWidth

// nativeArithmetic is integer arithmetic on two parameters of width w.
func nativeArithmetic(w uint8) *ir.Program {
	minus8 := ^uint64(7)
	if w == 32 {
		minus8 = 0xfffffff8
	}
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpMul, Bits: w, A: 0, B: 1},
		{Op: ir.OpConst, Bits: w, Imm: minus8},
		{Op: ir.OpAnd, Bits: w, A: 2, B: 3},
		{Op: ir.OpShiftRightArithmetic, Bits: w, A: 4, Imm: 3},
		{Op: ir.OpRotateLeft, Bits: w, A: 5, Imm: 7},
		{Op: ir.OpCompare, Bits: w, A: 6, B: 1, Imm: uint64(ir.BranchLess)},
		{Op: ir.OpOnesCount, Bits: w, A: 6},
		{Op: ir.OpAdd, Bits: w, A: 7, B: 8},
		{Op: ir.OpXor, Bits: w, A: 9, B: 6},
	}, Result: 10}
}

// nativeNegative returns 1 when its native parameter is negative, by a
// branch: a signed comparison with 0 at the pointer width.
func nativeNegative(t *testing.T, w uint8) *ir.SealedProgram {
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	x := pb.Param(e, abi.Word{Bits: w})
	yes, no := pb.NewBlock(), pb.NewBlock()
	pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchLess, Value: x}, yes, nil, no, nil)
	pb.Return(yes, pb.Append(yes, ir.Instruction{Op: ir.OpConst, Bits: w, Imm: 1}))
	pb.Return(no, pb.Append(no, ir.Instruction{Op: ir.OpConst, Bits: w}))
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestNativePointerBits checks the interpreter at both pointer widths: a
// native program runs as the program of that width, a branch compares at
// 32 bits when the width is 32, and memory at a width other than the
// host's is unsupported.
func TestNativePointerBits(t *testing.T) {
	inputs := [][]uint64{{0, 0}, {3, 5}, {0x7fffffff, 0x80000001}, {^uint64(0), 0x123456789}, {0x123456789abcdef0, 0xfedcba9876543210}}
	for _, bits := range []uint8{32, 64} {
		opts := &irinterp.Options{PointerBits: bits}
		for _, in := range inputs {
			got := run(t, nativeArithmetic(native), in, opts)
			want := run(t, nativeArithmetic(bits), in, opts)
			if got.Lo != want.Lo || got.Bits != want.Bits || got.Bits != int(bits) {
				t.Errorf("%d bits %#x: native %v, want %v", bits, in, got, want)
			}
		}
		negative := nativeNegative(t, native)
		for x, want := range map[uint64]uint64{0: 0, 1: 0, 0xffffffff: map[uint8]uint64{32: 1, 64: 0}[bits], ^uint64(0): 1} {
			if bits == 32 && x > 0xffffffff {
				x &= 0xffffffff
			}
			r, err := irinterp.Run(negative, []uint64{x}, opts)
			if err != nil || r.Lo != want {
				t.Errorf("%d bits: %#x < 0 is %v (%v), want %d", bits, x, r, err, want)
			}
		}
	}
	memory := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: native},
		{Op: ir.OpLoad32, Bits: 32, A: 0},
	}, Result: 1}
	word := uint32(0x5a5a5a5a)
	address := uint64(uintptr(unsafe.Pointer(&word)))
	host := uint8(8 * unsafe.Sizeof(uintptr(0)))
	for _, bits := range []uint8{0, 32, 64} {
		r, err := irinterp.Run(memory, []uint64{address}, &irinterp.Options{PointerBits: bits})
		if bits == 0 || bits == host {
			if err != nil || r.Lo != uint64(word) {
				t.Errorf("%d bits: Load32 returned %v, %v", bits, r, err)
			}
		} else if !errors.Is(err, irinterp.ErrUnsupported) {
			t.Errorf("%d bits on a %d-bit host: Load32 returned %v", bits, host, err)
		}
	}
	tied := nativeArithmetic(native)
	tied.HostPointerBits = 64
	if _, err := irinterp.Run(tied, []uint64{1, 2}, &irinterp.Options{PointerBits: 32}); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("a program tied to 64-bit pointers ran at 32 bits: %v", err)
	}
	if _, err := irinterp.Run(tied, []uint64{1, 2}, &irinterp.Options{PointerBits: 64}); err != nil {
		t.Errorf("a program tied to 64-bit pointers at 64 bits: %v", err)
	}
	if _, err := irinterp.Run(tied, []uint64{1, 2}, &irinterp.Options{PointerBits: 16}); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("16-bit pointers: %v", err)
	}
}

// TestBuilderNativeBothWidths runs a Builder program of native values
// (ParamNative, ConstNative, CastNative) at both pointer widths: the same
// sealed program computes at 32 bits for 386 and at 64 bits elsewhere, and
// a ConstNative that does not fit 32 bits is refused at 32, not truncated.
func TestBuilderNativeBothWidths(t *testing.T) {
	b := nyanjit.NewBuilder()
	x, y := b.ParamNative(), b.ParamNative()
	r := b.Add(b.Mul(x, b.ConstNative(3)), b.And(y, b.ConstNative(^uint64(7))))
	r = b.Xor(r, b.ShiftRight(r, 5))
	b.Return(b.Add(r, b.CastNative(b.ConstBits(8, 0x80))))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if p.Signature().Params[0].Bits != native || p.Signature().Results[0].Bits != native {
		t.Fatalf("Builder program words %+v, want native", p.Signature())
	}
	for _, bits := range []uint8{32, 64} {
		mask := ^uint64(0) >> (64 - bits)
		for _, in := range [][]uint64{{0, 0}, {5, 0x1f}, {0x7fffffff, 0xffffffff}, {0x123456789, ^uint64(0)}} {
			a, c := in[0]&mask, in[1]&mask
			v := (a*3 + c&^7) & mask
			want := (v ^ v>>5 + 0x80) & mask
			got, err := irinterp.Run(p, []uint64{a, c}, &irinterp.Options{PointerBits: bits})
			if err != nil || got.Lo != want || got.Bits != int(bits) {
				t.Errorf("%d bits %#x: %v, %v; want %#x", bits, in, got, err, want)
			}
		}
	}
	b = nyanjit.NewBuilder()
	b.Return(b.Add(b.ParamNative(), b.ConstNative(1<<40)))
	wide, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := irinterp.Run(wide, []uint64{1}, &irinterp.Options{PointerBits: 32}); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("ConstNative(1<<40) at 32 bits: %v, want ErrInvalidProgram", err)
	}
	if r, err := irinterp.Run(wide, []uint64{1}, &irinterp.Options{PointerBits: 64}); err != nil || r.Lo != 1<<40+1 {
		t.Errorf("ConstNative(1<<40) at 64 bits: %v, %v", r, err)
	}
}
