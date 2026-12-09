package ir_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

const native = ir.NativeWidth

// nativeConst is the immediate a program of width w writes for x: its
// 64-bit pattern, or its low 32 bits at width 32.
func nativeConst(w uint8, x int64) uint64 {
	if w == 32 {
		return uint64(uint32(x))
	}
	return uint64(x)
}

// nativeArith is a straight-line program of integer operations on values
// of width w: native, 32 or 64 bits. Resolving the native program gives
// the 32- and 64-bit ones exactly.
func nativeArith(w uint8) *ir.Program {
	sext := ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: 16, Imm: uint64(w)}
	if w == 64 {
		sext = ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 16}
	}
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpAdd, Bits: w, A: 0, B: 1},
		{Op: ir.OpConst, Bits: w, Imm: nativeConst(w, -8)},
		{Op: ir.OpAnd, Bits: w, A: 2, B: 3},
		{Op: ir.OpSub, Bits: w, A: 4, B: 1},
		{Op: ir.OpMul, Bits: w, A: 5, B: 0},
		{Op: ir.OpShiftLeft, Bits: w, A: 6, Imm: 3},
		{Op: ir.OpShiftRightArithmetic, Bits: w, A: 7, Imm: 31},
		{Op: ir.OpRotateLeft, Bits: w, A: 8, Imm: 5},
		{Op: ir.OpXor, Bits: w, A: 9, B: 0},
		{Op: ir.OpCompare, Bits: w, A: 10, B: 1, Imm: uint64(ir.BranchLess)},
		{Op: ir.OpSelect, Bits: w, A: 11, B: 10, C: 1},
		{Op: ir.OpMinSigned, Bits: w, A: 12, B: 0},
		{Op: ir.OpMaxUnsigned, Bits: w, A: 13, B: 1},
		{Op: ir.OpOnesCount, Bits: w, A: 14},
		{Op: ir.OpShiftRightBy, Bits: w, A: 14, B: 15},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 16},
		sext,
		{Op: ir.OpXor, Bits: 64, A: 17, B: 18},
		{Op: ir.OpCastUnsigned, Bits: w, A: 19},
		{Op: ir.OpReverseBytes, Bits: w, A: 20},
		{Op: ir.OpOr, Bits: w, A: 21, B: 20},
	}, Result: 22}
}

// nativeLoop sums n, n-1, ..., 1 in a Var of width w, with a header label
// parameter and a branch whose comparisons have immediates written for w
// (zero-extended for unsigned conditions at 32 bits).
func nativeLoop(t *testing.T, w uint8) *ir.Program {
	t.Helper()
	imm := func(x int64, unsigned bool) int64 {
		switch {
		case w != 32:
			return x
		case unsigned:
			return int64(uint32(x))
		}
		return int64(int32(x))
	}
	typ := ir.Scalar(w)
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	n := pb.Param(e, abi.Word{Bits: w})
	zero := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: w})
	v := pb.Var(e, typ, zero)
	head := pb.NewBlock(typ)
	body, done := pb.NewBlock(), pb.NewBlock()
	pb.Jump(e, head, n)
	i := pb.BlockParam(head, 0)
	compare := func(c ir.BranchCondition, x int64) *ir.PredicateExpr {
		unsigned := c == ir.BranchEqual || c == ir.BranchNotEqual || c >= ir.BranchBelow
		return &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: c, Value: i, Immediate: imm(x, unsigned)}
	}
	// i == 0 || i >u -1 || !(i >s -1): only i == 0 holds for i >= 0.
	predicate := &ir.PredicateExpr{Kind: ir.PredicateOr, Left: compare(ir.BranchEqual, 0), Right: &ir.PredicateExpr{
		Kind: ir.PredicateOr, Left: compare(ir.BranchAbove, -1),
		Right: &ir.PredicateExpr{Kind: ir.PredicateNot, Left: compare(ir.BranchGreater, -1)},
	}}
	pb.Branch(head, predicate, done, nil, body, nil)
	s := pb.Append(body, ir.Instruction{Op: ir.OpGet, Type: typ, Bits: w, Variable: v})
	s2 := pb.Append(body, ir.Instruction{Op: ir.OpAdd, Bits: w, A: s, B: i})
	pb.Append(body, ir.Instruction{Op: ir.OpSet, Type: typ, Bits: w, Variable: v, A: s2})
	one := pb.Append(body, ir.Instruction{Op: ir.OpConst, Bits: w, Imm: 1})
	pb.Jump(body, head, pb.Append(body, ir.Instruction{Op: ir.OpSub, Bits: w, A: i, B: one}))
	pb.Return(done, pb.Append(done, ir.Instruction{Op: ir.OpGet, Type: typ, Bits: w, Variable: v}))
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatalf("width %d: %v", w, err)
	}
	return sealed.Clone()
}

// nativeCall passes native arguments to a C call with a listed native
// Signature and a TermTailCall-free return of its result.
func nativeCall(w uint8) *ir.Program {
	sig := abi.Signature{Params: []abi.Word{{Bits: w}, {Kind: abi.WordSigned, Bits: w}}, Results: []abi.Word{{Bits: w}}}
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpConst, Bits: w, Imm: 0x1000},
		{Op: ir.OpCallC, Bits: w, Args: []int{2, 0, 1}, Signature: &sig},
	}, Result: 3}
}

func sealNative(t *testing.T, p *ir.Program) *ir.SealedProgram {
	t.Helper()
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

// TestNativeResolveGolden checks that resolving each native program gives
// the program written with 32- or 64-bit widths, field for field.
func TestNativeResolveGolden(t *testing.T) {
	programs := map[string]func(uint8) *ir.Program{
		"arith": nativeArith,
		"loop":  func(w uint8) *ir.Program { return nativeLoop(t, w) },
		"call":  nativeCall,
	}
	for name, program := range programs {
		sealed := sealNative(t, program(native))
		for _, bits := range []uint8{32, 64} {
			resolved, err := sealed.Resolve(bits)
			if err != nil {
				t.Fatalf("%s: Resolve(%d): %v", name, bits, err)
			}
			if resolved == sealed {
				t.Fatalf("%s: Resolve(%d) returned the native program", name, bits)
			}
			want := sealNative(t, program(bits)).Clone()
			if got := resolved.Clone(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: Resolve(%d) =\n%+v\nwant\n%+v", name, bits, got, want)
			}
			if err := resolved.Clone().Validate(); err != nil {
				t.Errorf("%s: Resolve(%d) is invalid: %v", name, bits, err)
			}
			if again, _ := sealed.Resolve(bits); again != resolved {
				t.Errorf("%s: Resolve(%d) is not cached", name, bits)
			}
			if sig := resolved.Signature(); len(sig.Params) != 0 && sig.Params[0].Bits != bits {
				t.Errorf("%s: Resolve(%d) left the entry word %+v", name, bits, sig.Params[0])
			}
		}
		// Resolve shares the source's storage where it changes nothing,
		// and never writes it.
		if got, want := sealed.Clone(), sealNative(t, program(native)).Clone(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: resolving changed the native program:\n%+v\nwant\n%+v", name, got, want)
		}
	}
}

// TestNativeResolveFixed checks that Resolve returns a program without
// native values itself, at both widths.
func TestNativeResolveFixed(t *testing.T) {
	sealed := sealNative(t, nativeArith(64))
	for _, bits := range []uint8{32, 64} {
		if resolved, err := sealed.Resolve(bits); err != nil || resolved != sealed {
			t.Errorf("Resolve(%d) = %p, %v; want the program itself", bits, resolved, err)
		}
	}
	for _, bits := range []uint8{0, 16, 128, native} {
		if _, err := sealed.Resolve(bits); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("Resolve(%d) returned %v", bits, err)
		}
	}
	var zero *ir.SealedProgram
	if _, err := zero.Resolve(64); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("Resolve of nil returned %v", err)
	}
}

// TestNativeResolveConstants checks the constant rule: at 32 bits a native
// constant must be the zero or sign extension of its low 32 bits, which
// become the constant; at 64 bits any constant stands.
func TestNativeResolveConstants(t *testing.T) {
	for _, test := range []struct {
		imm  uint64
		ok32 bool
		want uint64
	}{
		{0, true, 0}, {0x7fffffff, true, 0x7fffffff}, {0xffffffff, true, 0xffffffff},
		{^uint64(7), true, 0xfffffff8}, {1 << 63, false, 0}, {1 << 32, false, 0},
		{0xffffffff00000000, false, 0}, {0x80000000, true, 0x80000000}, {^uint64(0x7fffffff), true, 0x80000000},
	} {
		sealed := sealNative(t, &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Bits: native, Imm: test.imm}}})
		if resolved, err := sealed.Resolve(64); err != nil || resolved.Instructions()[0].Imm != test.imm || resolved.Instructions()[0].Bits != 64 {
			t.Errorf("%#x: Resolve(64) = %+v, %v", test.imm, resolved, err)
		}
		resolved, err := sealed.Resolve(32)
		var invalid *ir.ValidationError
		switch {
		case !test.ok32:
			if !errors.As(err, &invalid) || invalid.Index != 0 {
				t.Errorf("%#x: Resolve(32) returned %v; want a ValidationError at value 0", test.imm, err)
			}
		case err != nil:
			t.Errorf("%#x: Resolve(32): %v", test.imm, err)
		case resolved.Instructions()[0].Imm != test.want:
			t.Errorf("%#x: Resolve(32) gives %#x, want %#x", test.imm, resolved.Instructions()[0].Imm, test.want)
		}
	}
}

// TestNativeResolveImmediates checks the comparison immediates of native
// operands at 32 bits: an immediate beyond the zero or sign extension of
// its low 32 bits is rejected.
func TestNativeResolveImmediates(t *testing.T) {
	p := nativeLoop(t, native)
	sealed := sealNative(t, p)
	if _, err := sealed.Resolve(32); err != nil {
		t.Fatal(err)
	}
	for _, step := range p.Control.Steps {
		if step.Predicate != nil {
			step.Predicate.Left.Immediate = 1 << 40
		}
	}
	sealed = sealNative(t, p)
	if _, err := sealed.Resolve(64); err != nil {
		t.Errorf("Resolve(64): %v", err)
	}
	if _, err := sealed.Resolve(32); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("Resolve(32) of a 41-bit immediate returned %v", err)
	}
}

// TestNativeHostPointerBits checks that a program tied to a host's pointer
// width resolves only at that width, and that the field is 0, 32 or 64.
func TestNativeHostPointerBits(t *testing.T) {
	for _, program := range []*ir.Program{nativeArith(native), nativeArith(64)} {
		for _, host := range []uint8{32, 64} {
			p := program.Clone()
			p.HostPointerBits = host
			sealed := sealNative(t, p)
			if sealed.HostPointerBits() != host || sealed.Clone().HostPointerBits != host {
				t.Fatalf("HostPointerBits %d not kept", host)
			}
			for _, bits := range []uint8{32, 64} {
				_, err := sealed.Resolve(bits)
				if bits == host && err != nil {
					t.Errorf("host %d: Resolve(%d): %v", host, bits, err)
				}
				if bits != host && !errors.Is(err, ir.ErrInvalidProgram) {
					t.Errorf("host %d: Resolve(%d) returned %v", host, bits, err)
				}
			}
		}
	}
	p := nativeArith(native)
	p.HostPointerBits = 16
	if err := p.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("HostPointerBits 16 validated: %v", err)
	}
	// A typed parameter embeds a host Go layout, so it needs
	// HostPointerBits; a nil entry (an untyped parameter) does not.
	typed := entryProgram(64)
	typed.ParameterTypes = []reflect.Type{reflect.TypeFor[*[4]byte](), nil}
	typed.Signature.Params = []abi.Word{{Kind: abi.WordPointer, Bits: 64}, {Bits: 32}}
	if err := typed.Validate(); !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("ParameterTypes without HostPointerBits validated: %v", err)
	}
	typed.HostPointerBits = 64
	if err := typed.Validate(); err != nil {
		t.Errorf("ParameterTypes with HostPointerBits: %v", err)
	}
	untyped := entryProgram(64)
	untyped.ParameterTypes = []reflect.Type{nil, nil}
	if err := untyped.Validate(); err != nil {
		t.Errorf("nil ParameterTypes entries without HostPointerBits: %v", err)
	}
}

// TestNativeValidation lists where native values are accepted and where
// they are rejected: native is accepted wherever an integer operation
// takes 32 and 64 bits, and is the same width only as native.
func TestNativeValidation(t *testing.T) {
	p := func(code ...ir.Instruction) *ir.Program {
		return &ir.Program{Instructions: code, Result: len(code) - 1}
	}
	param := func(bits uint8) ir.Instruction { return ir.Instruction{Op: ir.OpParam, Bits: bits} }
	order := uint64(0) // MemoryOrderSequential
	area := func(q *ir.Program) *ir.Program { q.StackAreas = []ir.StackArea{{Bytes: 16, Align: 8}}; return q }
	signed := func(q *ir.Program, words ...abi.Word) *ir.Program { q.Signature.Params = words; return q }
	cases := []struct {
		name  string
		p     *ir.Program
		valid bool
	}{
		{"add native native", p(param(native), param(native), ir.Instruction{Op: ir.OpAdd, Bits: native, A: 0, B: 1}), true},
		{"add native 64", p(param(native), param(64), ir.Instruction{Op: ir.OpAdd, Bits: native, A: 0, B: 1}), false},
		{"add 64 native", p(param(native), param(64), ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 1, B: 0}), false},
		{"add native 32", p(param(native), param(32), ir.Instruction{Op: ir.OpAdd, Bits: native, A: 0, B: 1}), false},
		{"Type Native", p(param(native), ir.Instruction{Op: ir.OpAdd, Type: ir.Native(), Bits: native, A: 0, B: 0}), true},
		{"Type Native Bits 64", p(param(native), ir.Instruction{Op: ir.OpAdd, Type: ir.Native(), Bits: 64, A: 0, B: 0}), false},
		{"const any value", p(ir.Instruction{Op: ir.OpConst, Bits: native, Imm: 0xffffffff00000000}), true},
		{"shift 31", p(param(native), ir.Instruction{Op: ir.OpShiftLeft, Bits: native, A: 0, Imm: 31}), true},
		{"shift 32", p(param(native), ir.Instruction{Op: ir.OpShiftLeft, Bits: native, A: 0, Imm: 32}), false},
		{"rotate 40", p(param(native), ir.Instruction{Op: ir.OpRotateRight, Bits: native, A: 0, Imm: 40}), false},
		{"shift by native count", p(param(64), param(native), ir.Instruction{Op: ir.OpShiftLeftBy, Bits: 64, A: 0, B: 1}), true},
		{"compare native 64", p(param(native), param(64), ir.Instruction{Op: ir.OpCompare, Bits: native, A: 0, B: 1}), false},
		{"compare native", p(param(native), param(native), ir.Instruction{Op: ir.OpCompare, Bits: native, A: 0, B: 1, Imm: uint64(ir.BranchBelow)}), true},
		{"select native 64", p(param(64), param(native), param(64), ir.Instruction{Op: ir.OpSelect, Bits: native, A: 0, B: 1, C: 2}), false},
		{"bit count", p(param(native), ir.Instruction{Op: ir.OpLeadingZeros, Bits: native, A: 0}), true},
		{"reverse bytes", p(param(native), ir.Instruction{Op: ir.OpReverseBytes, Bits: native, A: 0}), true},
		{"division", p(param(native), param(native), ir.Instruction{Op: ir.OpDivSigned, Bits: native, A: 0, B: 1}), true},
		{"carry", p(param(native), param(native), ir.Instruction{Op: ir.OpCarryAdd, Bits: native, A: 0, B: 1}), true},
		{"cast native to 64", p(param(native), ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 0}), true},
		{"cast 64 to native", p(param(64), ir.Instruction{Op: ir.OpCastUnsigned, Bits: native, A: 0}), true},
		{"sign-extend 32 to native", p(param(64), ir.Instruction{Op: ir.OpSignExtend, Bits: native, A: 0, Imm: 32}), true},
		{"sign-extend native to 64", p(param(native), ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: 0, Imm: uint64(native)}), true},
		{"sign-extend native to native", p(param(native), ir.Instruction{Op: ir.OpSignExtend, Bits: native, A: 0, Imm: uint64(native)}), false},
		{"sign-extend 64 from native", p(param(64), ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: 0, Imm: uint64(native)}), false},
		{"sign-extend native to 32", p(param(native), ir.Instruction{Op: ir.OpSignExtend, Bits: 32, A: 0, Imm: uint64(native)}), false},
		{"FAdd", p(param(native), param(native), ir.Instruction{Op: ir.OpFAdd, Bits: native, A: 0, B: 1}), false},
		{"FSqrt", p(param(native), ir.Instruction{Op: ir.OpFSqrt, Bits: native, A: 0}), false},
		{"FFromSigned of native", p(param(native), ir.Instruction{Op: ir.OpFFromSigned, Bits: 64, A: 0}), false},
		{"FToSigned to native", p(param(64), ir.Instruction{Op: ir.OpFToSigned, Bits: native, A: 0}), false},
		{"Load64 native", p(param(native), ir.Instruction{Op: ir.OpLoad64, Bits: native, A: 0}), false},
		{"Load32 native", p(param(native), ir.Instruction{Op: ir.OpLoad32, Bits: native, A: 0}), false},
		{"Load8 native", p(param(native), ir.Instruction{Op: ir.OpLoad8, Bits: native, A: 0}), false},
		{"Load32 at native address", p(param(native), ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: 0}), true},
		{"Load64 at native address", p(param(native), ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: 0}), true},
		{"Store64 of native", p(param(native), param(native), ir.Instruction{Op: ir.OpStore64, A: 0, B: 1}, ir.Instruction{Op: ir.OpConst}), false},
		{"Store32 of native", p(param(native), param(native), ir.Instruction{Op: ir.OpStore32, Bits: 32, A: 0, B: 1}, ir.Instruction{Op: ir.OpConst}), false},
		{"Store32 at native address", p(param(native), param(32), ir.Instruction{Op: ir.OpStore32, Bits: 32, A: 0, B: 1}, ir.Instruction{Op: ir.OpConst}), true},
		{"Prefetch native", p(param(native), ir.Instruction{Op: ir.OpPrefetch, Bits: native, A: 0}, ir.Instruction{Op: ir.OpConst}), false},
		{"atomic native", p(param(native), param(native), ir.Instruction{Op: ir.OpAtomicAdd, Bits: native, A: 0, B: 1, Imm: order}), true},
		{"atomic native 64", p(param(native), param(64), ir.Instruction{Op: ir.OpAtomicAdd, Bits: native, A: 0, B: 1, Imm: order}), false},
		{"StackAddress native", area(p(ir.Instruction{Op: ir.OpStackAddress, Bits: native})), true},
		{"FrameAddress native", p(ir.Instruction{Op: ir.OpFrameAddress, Bits: native}), true},
		{"Checkpoint native", p(param(native), param(native), ir.Instruction{Op: ir.OpCheckpoint, Bits: native, A: 0, B: 1}), true},
		{"Checkpoint native 64", p(param(native), param(64), ir.Instruction{Op: ir.OpCheckpoint, Bits: native, A: 0, B: 1}), false},
		{"StorePointer native", p(param(native), param(native), ir.Instruction{Op: ir.OpStorePointer, A: 0, B: 1}, ir.Instruction{Op: ir.OpConst}), true},
		{"VSplat native", p(param(native), ir.Instruction{Op: ir.OpVSplat, Type: ir.Vec(2, 64), Bits: 64, A: 0}), false},
		{"VExtract native", p(param(64), ir.Instruction{Op: ir.OpVSplat, Type: ir.Vec(2, 64), Bits: 64, A: 0}, ir.Instruction{Op: ir.OpVExtract, Type: ir.Native(), Bits: native, A: 1}), false},
		{"VLoad at native address", p(param(native), ir.Instruction{Op: ir.OpVLoad, Type: ir.Vec(2, 64), Bits: 64, A: 0}, ir.Instruction{Op: ir.OpConst}), true},
		{"call native", nativeCall(native), true},
		{"native word", signed(p(param(native)), abi.Word{Bits: native}), true},
		{"native pointer word", signed(p(param(native)), abi.Word{Kind: abi.WordPointer, Bits: native}), true},
		{"native float word", signed(p(param(native)), abi.Word{Kind: abi.WordFloat, Bits: native}), false},
		{"native word for 64", signed(p(param(64)), abi.Word{Bits: native}), false},
		{"64-bit word for native", signed(p(param(native)), abi.Word{Bits: 64}), false},
	}
	for _, test := range cases {
		err := test.p.Validate()
		if test.valid && err != nil {
			t.Errorf("%s: %v", test.name, err)
		}
		if !test.valid && !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%s: validated (%v)", test.name, err)
		}
	}
}

// TestNativeValidationControl checks native label parameters, Vars and
// returns: each mixes with native only.
func TestNativeValidationControl(t *testing.T) {
	build := func(param, arg, initial, other uint8) error {
		pb := ir.NewProgramBuilder()
		e := pb.Entry()
		x := pb.Param(e, abi.Word{Bits: arg})
		y := pb.Param(e, abi.Word{Bits: initial})
		pb.Var(e, ir.Scalar(param), y)
		b, c := pb.NewBlock(ir.Scalar(param)), pb.NewBlock()
		pb.Branch(e, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: x}, b, []int{x}, c, nil)
		pb.Return(b, pb.BlockParam(b, 0))
		pb.Return(c, pb.Append(c, ir.Instruction{Op: ir.OpConst, Bits: other}))
		_, err := pb.Seal()
		return err
	}
	if err := build(native, native, native, native); err != nil {
		t.Errorf("native label, Var and returns: %v", err)
	}
	for name, args := range map[string][4]uint8{
		"64-bit edge to a native label": {native, 64, native, native},
		"native edge to a 64-bit label": {64, native, 64, 64},
		"native Var of a 64-bit value":  {native, native, 64, native},
		"native and 64-bit returns":     {native, native, native, 64},
	} {
		if err := build(args[0], args[1], args[2], args[3]); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestNativeType checks the marker: Native is Scalar(NativeWidth), valid,
// with no fixed width.
func TestNativeType(t *testing.T) {
	n := ir.Native()
	if n != ir.Scalar(ir.NativeWidth) || !n.Valid() || n.Bits() != 0 || ir.NativeWidth != abi.NativeWidth || n.Kind != ir.ScalarKind {
		t.Errorf("Native() = %+v, Valid %v, Bits %d", n, n.Valid(), n.Bits())
	}
	if (ir.Instruction{Bits: native}).ValueType() != n {
		t.Error("Bits NativeWidth is not a native value")
	}
	if ir.Vec(2, native).Valid() || ir.Vec(2, native) != (ir.Type{}) {
		t.Error("native vector lanes are valid")
	}
}
