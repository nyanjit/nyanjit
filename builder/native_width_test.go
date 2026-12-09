package builder

import (
	"errors"
	"strconv"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// Builder values of the target's pointer width are native (ir.NativeWidth):
// the program says "pointer-sized" and lowering picks 32 or 64 bits.

// nativeOf checks that v is a native Value whose instruction has Bits
// ir.NativeWidth.
func nativeOf(t *testing.T, b *Builder, name string, v Value, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if v.Type() != ir.Native() || v.Bits() != 0 {
		t.Errorf("%s: type %v, Bits %d; want native, 0", name, v.Type(), v.Bits())
	}
	if ins := b.testInstruction(v.id); ins.Bits != ir.NativeWidth {
		t.Errorf("%s: %v has Bits %d, want NativeWidth", name, ins.Op, ins.Bits)
	}
}

func TestNativeProducers(t *testing.T) {
	b := NewBuilder()
	param, err := b.ParamNative()
	nativeOf(t, b, "ParamNative", param, err)
	if got := b.sig.Params[0]; got != (abi.Word{Bits: ir.NativeWidth}) {
		t.Errorf("ParamNative word %+v", got)
	}
	bits, err := b.ParamBits(ir.NativeWidth)
	nativeOf(t, b, "ParamBits(NativeWidth)", bits, err)
	word, err := b.ParamWord(abi.Word{Kind: abi.WordPointer, Bits: ir.NativeWidth})
	nativeOf(t, b, "ParamWord(native pointer)", word, err)
	wide, _ := b.Param()
	// A native constant keeps all 64 bits: the target decides whether it
	// fits (lowering rejects this one on 386), never the Builder.
	constant, err := b.ConstNative(0x0123456789abcdef)
	nativeOf(t, b, "ConstNative", constant, err)
	if imm := b.testInstruction(constant.id).Imm; imm != 0x0123456789abcdef {
		t.Errorf("ConstNative Imm %#x", imm)
	}
	ones, err := b.ConstBits(ir.NativeWidth, ^uint64(0))
	nativeOf(t, b, "ConstBits(NativeWidth)", ones, err)
	if imm := b.testInstruction(ones.id).Imm; imm != ^uint64(0) {
		t.Errorf("ConstBits(NativeWidth) Imm %#x", imm)
	}
	cast, err := b.CastNative(wide)
	nativeOf(t, b, "CastNative", cast, err)
	castBits, err := b.CastUnsigned(wide, ir.NativeWidth)
	nativeOf(t, b, "CastUnsigned(NativeWidth)", castBits, err)
	symbol, err := b.Symbol("table")
	nativeOf(t, b, "Symbol", symbol, err)
	ra, err := b.ReturnAddress()
	nativeOf(t, b, "ReturnAddress", ra, err)
	cfa, err := b.FrameAddress()
	nativeOf(t, b, "FrameAddress", cfa, err)
	loaded, err := b.AtomicLoad(param, ir.NativeWidth)
	nativeOf(t, b, "AtomicLoad(NativeWidth)", loaded, err)
	key, _ := b.CastNative(must(b.Load64(param)))
	returned, err := b.Checkpoint(param, key)
	nativeOf(t, b, "Checkpoint", returned, err)
	area, err := StackData[uint64](b)
	if err != nil {
		t.Fatal(err)
	}
	address, err := area.Addr()
	nativeOf(t, b, "StackData address", address, err)
	sum, err := b.Add(param, constant)
	nativeOf(t, b, "Add(native, native)", sum, err)
	literal, err := b.LiteralBits(ir.NativeWidth, 8)
	if err != nil || literal.Type() != ir.Native() {
		t.Fatalf("LiteralBits(NativeWidth): %v, %v", literal.Type(), err)
	}
	scaled, err := b.materialize(param.Add(literal.Mul(constant)))
	nativeOf(t, b, "native expression", scaled, err)
	if err := b.Return(sum); err != nil {
		t.Fatal(err)
	}
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if got := program.Signature().Results; len(got) != 1 || got[0] != (abi.Word{Bits: ir.NativeWidth}) {
		t.Errorf("derived result words %+v, want one native word", got)
	}
}

// testInstruction returns instruction id of an unsegmented Builder.
func (b *Builder) testInstruction(id int) instruction { return b.flatCode()[id] }

// must is a test helper for Builder results.
func must(v Value, err error) Value {
	if err != nil {
		panic(err)
	}
	return v
}

func TestNativeMixingAndShifts(t *testing.T) {
	b := NewBuilder()
	native, _ := b.ParamNative()
	wide, _ := b.Param()
	for name, err := range map[string]error{
		"Add(native, 64)":     func() error { _, err := b.Add(native, wide); return err }(),
		"Sub(64, native)":     func() error { _, err := b.Sub(wide, native); return err }(),
		"Select(native, 64)":  func() error { _, err := b.Select(wide, native, wide); return err }(),
		"MulHigh(native, 64)": func() error { _, err := b.MulHigh(native, wide); return err }(),
		"CompareValue":        func() error { _, err := b.CompareValue(native, ir.BranchLess, wide); return err }(),
		"Compare":             func() error { _, err := b.Compare(native, ir.BranchLess, wide); return err }(),
		"ShiftLeft 32":        func() error { _, err := b.ShiftLeft(native, 32); return err }(),
		"RotateLeft 40":       func() error { _, err := b.RotateLeft(native, 40); return err }(),
		"ShiftRightArith 63":  func() error { _, err := b.ShiftRightArithmetic(native, 63); return err }(),
		"expression shift 32": func() error { _, err := b.materialize(native.ShiftRight(32)); return err }(),
		"SignExtend(64, NativeWidth)": func() error {
			_, err := b.SignExtend(wide, ir.NativeWidth)
			return err
		}(),
		"FAdd(native)":   func() error { _, err := b.FAdd(native, native); return err }(),
		"Store64 native": b.Store64(native, native),
	} {
		if !errors.Is(err, ErrInvalidFunction) {
			t.Errorf("%s: %v, want ErrInvalidFunction", name, err)
		}
	}
	shifted, err := b.ShiftLeft(native, 31)
	nativeOf(t, b, "ShiftLeft 31", shifted, err)
	if imm := b.testInstruction(shifted.id).Imm; imm != 31 {
		t.Errorf("ShiftLeft count %d", imm)
	}
	rotated, err := b.RotateRight(native, 7)
	nativeOf(t, b, "RotateRight 7", rotated, err)
	for _, op := range []func(Value) (Value, error){b.ReverseBytes, b.LeadingZeros, b.TrailingZeros, b.OnesCount} {
		v, err := op(native)
		nativeOf(t, b, "unary", v, err)
	}
	quotient, err := b.Div(native, native)
	nativeOf(t, b, "Div", quotient, err)
	high, err := b.MulHigh(native, native)
	nativeOf(t, b, "MulHigh", high, err)
	// SignExtend from the native width gives a 64-bit value, Imm NativeWidth.
	extended, err := b.SignExtend(native, ir.NativeWidth)
	if err != nil || extended.Type() != ir.Scalar(64) {
		t.Fatalf("SignExtend(native, NativeWidth): %v, %v", extended.Type(), err)
	}
	if ins := b.testInstruction(extended.id); ins.Op != ir.OpSignExtend || ins.Imm != uint64(ir.NativeWidth) || ins.A != native.id {
		t.Errorf("SignExtend(native, NativeWidth) emitted %+v", ins)
	}
	low, err := b.SignExtend(native, 32)
	if err != nil || low.Type() != ir.Scalar(64) {
		t.Fatalf("SignExtend(native, 32): %v, %v", low.Type(), err)
	}
	deferred, err := b.materialize(native.SignExtend(ir.NativeWidth))
	if err != nil || deferred.Type() != ir.Scalar(64) {
		t.Fatalf("deferred SignExtend(NativeWidth): %v, %v", deferred.Type(), err)
	}
	// Overflow of a native product compares at the native width.
	product, _ := b.Mul(native, native)
	if _, err := b.Overflow(product); err != nil {
		t.Fatalf("Overflow(native Mul): %v", err)
	}
}

// TestNativeAddressOperands checks the IR's address rule in the Builder:
// native, 64- and 32-bit addresses, but not narrower ones; and call and
// tail-call targets native or 64 bits wide.
func TestNativeAddressOperands(t *testing.T) {
	for _, bits := range []uint8{ir.NativeWidth, 64, 32, 16} {
		ok := bits != 16
		b := NewBuilder()
		address, err := b.ParamBits(bits)
		if err != nil {
			t.Fatal(err)
		}
		value, _ := b.Param()
		word, _ := b.ConstBits(32, 1)
		check := func(name string, err error) {
			t.Helper()
			if ok && err != nil || !ok && !errors.Is(err, ErrInvalidFunction) {
				t.Errorf("%d-bit address, %s: %v", bits, name, err)
			}
		}
		check("Load8", func() error { _, err := b.Load8(address); return err }())
		check("Load32", func() error { _, err := b.Load32(address); return err }())
		check("Load64", func() error { _, err := b.Load64(address); return err }())
		check("LoadBits 8", func() error { _, err := b.LoadBits(address, 8); return err }())
		check("LoadBits 64", func() error { _, err := b.LoadBits(address, 64); return err }())
		check("LoadBits 128", func() error { _, err := b.LoadBits(address, 128); return err }())
		check("Store8", b.Store8(address, value))
		check("Store32", b.Store32(address, word))
		check("Store64", b.Store64(address, value))
		check("StoreBits", b.StoreBits(address, word))
		check("AtomicLoad", func() error { _, err := b.AtomicLoad(address, 64); return err }())
		check("AtomicAdd", func() error { _, err := b.AtomicAdd(address, value); return err }())
		check("Prefetch", b.Prefetch(address, ir.PrefetchRead))
		check("VLoad", func() error { _, err := b.VLoad(ir.Vec(2, 64), address); return err }())
		check("StorePointer", b.StorePointer(address, value))
		target := bits == ir.NativeWidth || bits == 64
		_, err = b.CallC(address, value)
		if target && err != nil || !target && !errors.Is(err, ErrInvalidFunction) {
			t.Errorf("%d-bit call target: %v", bits, err)
		}
		err = b.TailCallC(address, value)
		if target && err != nil || !target && !errors.Is(err, ErrInvalidFunction) {
			t.Errorf("%d-bit tail-call target: %v", bits, err)
		}
	}
	// Native call arguments and results, and native StorePointer values.
	b := NewBuilder()
	target, _ := b.ParamNative()
	arg, _ := b.ConstNative(5)
	result, err := b.Call(abi.C, target, abi.Signature{Params: []abi.Word{{Bits: ir.NativeWidth}}, Results: []abi.Word{{Bits: ir.NativeWidth}}}, arg)
	if err != nil || len(result) != 1 {
		t.Fatalf("native Call: %v", err)
	}
	nativeOf(t, b, "native call result", result[0], nil)
	if err := b.StorePointer(target, arg); err != nil {
		t.Errorf("StorePointer(native, native): %v", err)
	}
	if _, err := b.Call(abi.C, target, abi.Signature{Params: []abi.Word{{Bits: 64}}}, arg); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("a 64-bit word for a native argument: %v", err)
	}
}

type nativeFields struct {
	N int
	U uint
	P uintptr
	W int64
	S []uint32
	A [3]uint8
}

// TestDataNativeAndHostBound checks that Data views and cells make the
// program host-bound, and that Go's pointer-sized fields are native.
func TestDataNativeAndHostBound(t *testing.T) {
	host := uint8(strconv.IntSize)
	finish := func(t *testing.T, b *Builder) uint8 {
		t.Helper()
		zero, _ := b.Const(0)
		if err := b.Return(zero); err != nil {
			t.Fatal(err)
		}
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		return p.HostPointerBits()
	}
	if got := finish(t, NewBuilder()); got != 0 {
		t.Errorf("a program without views has HostPointerBits %d", got)
	}
	cell := uint64(7)
	for name, view := range map[string]func(*Builder) error{
		"ValueParam":   func(b *Builder) error { _, err := ValueParam[nativeFields](b); return err },
		"PointerParam": func(b *Builder) error { _, err := PointerParam[nativeFields](b); return err },
		"SliceParam":   func(b *Builder) error { _, err := SliceParam[uint64](b); return err },
		"StackData":    func(b *Builder) error { _, err := StackData[[2]uint64](b); return err },
		"ValueCell":    func(b *Builder) error { _, err := ValueCell(b, &cell); return err },
		"SliceCell":    func(b *Builder) error { _, err := SliceCell(b, []uint64{1, 2}); return err },
	} {
		t.Run(name, func(t *testing.T) {
			b := NewBuilder()
			if err := view(b); err != nil {
				t.Fatal(err)
			}
			if got := finish(t, b); got != host {
				t.Errorf("HostPointerBits %d, want %d", got, host)
			}
		})
	}

	b := NewBuilder()
	d, err := PointerParam[nativeFields](b)
	if err != nil {
		t.Fatal(err)
	}
	if got := b.sig.Params[0]; got != (abi.Word{Kind: abi.WordPointer, Bits: ir.NativeWidth}) {
		t.Errorf("PointerParam word %+v", got)
	}
	for _, path := range []string{"N", "U", "P"} {
		v, err := d.Field(path)
		if err != nil || v.Type() != ir.Native() {
			t.Errorf("Field(%s): %v, %v; want native", path, v.Type(), err)
		}
	}
	if v, err := d.Field("W"); err != nil || v.Type() != ir.Scalar(64) {
		t.Errorf("Field(W): %v, %v", v.Type(), err)
	}
	for _, path := range []string{"S", "A"} {
		view, _ := d.At(path)
		n, err := view.Len()
		nativeOf(t, b, path+".Len", n, err)
	}
	native, _ := b.ConstNative(3)
	wide, _ := b.Const(3)
	field, _ := d.At("N")
	if err := field.Store(native); err != nil {
		t.Errorf("Store(native) to an int field: %v", err)
	}
	if err := field.Store(wide); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("Store(64-bit) to an int field: %v", err)
	}
	other, _ := d.At("W")
	if err := other.Store(native); !errors.Is(err, ErrInvalidFunction) {
		t.Errorf("Store(native) to an int64 field: %v", err)
	}
	if err := other.Store(wide); err != nil {
		t.Errorf("Store(64-bit) to an int64 field: %v", err)
	}
	if base := d.Base(); base.Type() != ir.Native() {
		t.Errorf("Base: %v", base.Type())
	}
	if _, err := d.Rebase(wide).Load(); err == nil {
		t.Error("a 64-bit Rebase base was accepted")
	}
}

func TestNativeWidthValuesAndByteMemory(t *testing.T) {
	b := NewBuilder()
	base, err := b.ConstNative(0x100)
	if err != nil {
		t.Fatal(err)
	}
	index, err := b.ConstNative(3)
	if err != nil {
		t.Fatal(err)
	}
	address, err := b.materialize(base.Add(index.MulConst(4)))
	if err != nil {
		t.Fatal(err)
	}
	if address.Type() != ir.Native() || b.testInstruction(address.id).Op != ir.OpAddScaled {
		t.Fatalf("address %v from %v, want a native AddScaled", address.Type(), b.testInstruction(address.id).Op)
	}
	value, err := b.LoadBits(address, 8)
	if err != nil {
		t.Fatal(err)
	}
	if value.Bits() != 8 || b.testInstruction(value.id).A != address.id {
		t.Fatal("byte load widened the native address")
	}
	converted, err := b.CastNative(value)
	nativeOf(t, b, "CastNative", converted, err)
	if err := b.StoreBits(address, value); err != nil {
		t.Fatal(err)
	}
	store := b.testInstruction(b.codeLen() - 1)
	if store.Op != opStore8 || store.A != address.id || store.B != value.id {
		t.Fatal("byte store widened the native address or value")
	}
}
