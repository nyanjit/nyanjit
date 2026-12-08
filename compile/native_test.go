package compile_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

const nativeWidth = ir.NativeWidth

var nativeArchitectures = []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"}

// nativeTargetBits is the pointer width of arch.
func nativeTargetBits(arch string) uint8 {
	if arch == "386" {
		return 32
	}
	return 64
}

// nativeImmediate is the constant a program of width w writes for x: its
// 64-bit pattern, or its low 32 bits at width 32.
func nativeImmediate(w uint8, x int64) uint64 {
	if w == 32 {
		return uint64(uint32(x))
	}
	return uint64(x)
}

var nativePlatform = compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}

// nativeCase is a program of width w (native, 32 or 64 bits), lowered with f.
type nativeCase struct {
	name    string
	program func(t *testing.T, w uint8) *ir.Program
	f       compile.Func
	// stream reports whether a Stream lowers it as Lower does.
	stream bool
}

// nativeArithmetic is straight-line integer arithmetic on two parameters of
// width w, with casts and a sign extension between w and 64 bits.
func nativeArithmetic(_ *testing.T, w uint8) *ir.Program {
	sext := ir.Instruction{Op: ir.OpSignExtend, Bits: 64, A: 16, Imm: uint64(w)}
	if w == 64 {
		sext = ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 16}
	}
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpAdd, Bits: w, A: 0, B: 1},
		{Op: ir.OpConst, Bits: w, Imm: nativeImmediate(w, -8)},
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

// nativeLoop sums n, n-1, ..., 1 in a Var of width w, through a header
// label parameter and a branch whose comparisons have immediates written
// for w: i == 0 || i >u -1 || !(i >s -1), which holds for i >= 0 only at 0.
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

// nativeMemory reads and writes 32-bit words through a native address
// parameter and a stack area at a native address: p[0]+1 is stored to p[0]
// and the area, and the result is p's 64-bit word plus the area's word.
func nativeMemory(_ *testing.T, w uint8) *ir.Program {
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpLoad32, Bits: 32, A: 0},
		{Op: ir.OpConst, Bits: 32, Imm: 1},
		{Op: ir.OpAdd, Bits: 32, A: 1, B: 2},
		{Op: ir.OpStore32, Bits: 32, A: 0, B: 3},
		{Op: ir.OpStackAddress, Bits: w},
		{Op: ir.OpStore32, Bits: 32, A: 5, B: 3},
		{Op: ir.OpLoad32, Bits: 32, A: 5},
		{Op: ir.OpLoad64, Bits: 64, A: 0},
		{Op: ir.OpCastUnsigned, Bits: w, A: 8},
		{Op: ir.OpCastUnsigned, Bits: w, A: 7},
		{Op: ir.OpAdd, Bits: w, A: 9, B: 10},
	}, Result: 11, StackAreas: []ir.StackArea{{Bytes: 16, Align: 8}}}
}

// nativeCall passes native words to a C call with a listed Signature.
func nativeCall(_ *testing.T, w uint8) *ir.Program {
	sig := abi.Signature{Params: []abi.Word{{Bits: w}, {Kind: abi.WordSigned, Bits: w}}, Results: []abi.Word{{Bits: w}}}
	return &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpParam, Bits: w},
		{Op: ir.OpConst, Bits: w, Imm: 0x1000},
		{Op: ir.OpCallC, Bits: w, Args: []int{2, 0, 1}, Signature: &sig},
	}, Result: 3}
}

// nativeFrame returns the frame address, a native value.
func nativeFrame(_ *testing.T, w uint8) *ir.Program {
	return &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpFrameAddress, Bits: w}}}
}

// nativeTailCall tail-calls a native target with native arguments.
func nativeTailCall(t *testing.T, w uint8) *ir.Program {
	t.Helper()
	pb := ir.NewProgramBuilder()
	e := pb.Entry()
	target := pb.Param(e, abi.Word{Bits: w})
	x := pb.Param(e, abi.Word{Bits: w})
	pb.TailCall(e, target, pb.Append(e, ir.Instruction{Op: ir.OpAdd, Bits: w, A: x, B: x}))
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatalf("width %d: %v", w, err)
	}
	return sealed.Clone()
}

var nativeCases = []nativeCase{
	{"arithmetic", nativeArithmetic, compile.Func{ABI: abi.C, Stack: nativePlatform}, true},
	{"loop", nativeLoop, compile.Func{ABI: abi.C, Stack: nativePlatform}, true},
	{"memory", nativeMemory, compile.Func{ABI: abi.C, Stack: nativePlatform}, true},
	{"call", nativeCall, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: nativePlatform}, true},
	{"frame", nativeFrame, tailForeign, true},
	{"tail call", nativeTailCall, tailForeign, true},
}

func nativeSeal(t *testing.T, p *ir.Program) *ir.SealedProgram {
	t.Helper()
	sealed, err := ir.Seal(p)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func nativeListing(t *testing.T, target compile.Target, p ir.Input, f compile.Func) string {
	t.Helper()
	u, err := compile.Lower(target, p, f)
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return listing
}

// forNativeTiers runs check for TierBaseline, TierOptimized and the SSA
// pipeline on every target.
func forNativeTiers(t *testing.T, check func(t *testing.T, arch string, tier compile.Tier, target compile.Target)) {
	for _, ssa := range []bool{false, true} {
		t.Run(fmt.Sprintf("ssa=%v", ssa), func(t *testing.T) {
			if ssa {
				compile.WithSSAPipeline(t)
			}
			for _, arch := range nativeArchitectures {
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					if ssa && tier == compile.TierBaseline {
						continue
					}
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					t.Run(fmt.Sprintf("%s/%d", arch, tier), func(t *testing.T) { check(t, arch, tier, target) })
				}
			}
		})
	}
}

// TestNativeLowersAsFixed checks that a native program lowers, through
// Lower and through a Stream, exactly as the same program written with the
// target's pointer width: 32 bits on 386, 64 elsewhere.
func TestNativeLowersAsFixed(t *testing.T) {
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		for _, c := range nativeCases {
			native := nativeSeal(t, c.program(t, nativeWidth))
			fixed := nativeSeal(t, c.program(t, nativeTargetBits(arch)))
			want := nativeListing(t, target, fixed, c.f)
			if got := nativeListing(t, target, native, c.f); got != want {
				t.Errorf("%s: native listing\n%s\nwant\n%s", c.name, got, want)
			}
			if got := nativeListing(t, target, native.Clone(), c.f); got != want {
				t.Errorf("%s: raw native listing differs", c.name)
			}
			if !c.stream {
				continue
			}
			for _, check := range []bool{false, true} {
				f := c.f
				f.CheckSegments = check
				u, err := streamUnit(target, native, f)
				if err != nil {
					t.Errorf("%s: Stream (CheckSegments %v): %v", c.name, check, err)
					continue
				}
				if got, err := u.Listing(); err != nil || got != want {
					t.Errorf("%s: Stream (CheckSegments %v) listing (%v)\n%s\nwant\n%s", c.name, check, err, got, want)
				}
				if _, err := u.RegisterScopes(); err != nil && !errors.Is(err, compile.ErrUnsupported) {
					t.Errorf("%s: Stream RegisterScopes: %v", c.name, err)
				}
			}
		}
	})
}

// TestNativeCheckpointsLower checks that native checkpoint operations lower
// on every target as those of the target's pointer width, and that fixed
// operands of another width are a backend limit: the IR checks one width,
// lowering checks it against the target (docs/ir.md §4.9).
func TestNativeCheckpointsLower(t *testing.T) {
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		bits := nativeTargetBits(arch)
		for name, p := range checkpointPrograms(nativeWidth) {
			if name == "vector" {
				continue
			}
			want := nativeListing(t, target, nativeSeal(t, checkpointPrograms(bits)[name]), tailForeign)
			if got := nativeListing(t, target, nativeSeal(t, p), tailForeign); got != want {
				t.Errorf("%s: native listing\n%s\nwant\n%s", name, got, want)
			}
		}
		for name, p := range checkpointPrograms(96 - bits) {
			sealed := nativeSeal(t, p)
			if _, err := compile.Lower(target, sealed, tailForeign); !errors.Is(err, compile.ErrBackendLimit) {
				t.Errorf("%s with %d-bit operands: Lower returned %v", name, 96-bits, err)
			}
			if name == "vector" {
				continue
			}
			if _, err := streamUnit(target, sealed, tailForeign); !errors.Is(err, compile.ErrBackendLimit) {
				t.Errorf("%s with %d-bit operands: Stream returned %v", name, 96-bits, err)
			}
		}
	})
}

// TestNativeLoad32On386 is nyancc's reproducer, ParamBits(32); Load32;
// Return, with a native address built on any host: on 386 it lowers to a
// 32-bit load without SSE, as the 32-bit program does, and FrameAddress
// lowers there too.
func TestNativeLoad32On386(t *testing.T) {
	program := func(w uint8) *ir.SealedProgram {
		return nativeSeal(t, &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: w},
			{Op: ir.OpLoad32, Bits: 32, A: 0},
		}, Result: 1})
	}
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		if arch != "386" {
			return
		}
		f := compile.Func{ABI: abi.C, Stack: nativePlatform}
		got := nativeListing(t, target, program(nativeWidth), f)
		if want := nativeListing(t, target, program(32), f); got != want {
			t.Errorf("native listing\n%s\nwant\n%s", got, want)
		}
		lower := strings.ToLower(got)
		if strings.Contains(lower, "xmm") || strings.Contains(lower, "movd") || strings.Count(lower, "dword ptr [e") < 1 {
			t.Errorf("not one plain 32-bit load:\n%s", got)
		}
		frame := nativeListing(t, target, nativeSeal(t, nativeFrame(t, nativeWidth)), tailForeign)
		if strings.Contains(strings.ToLower(frame), "xmm") {
			t.Errorf("FrameAddress uses SSE:\n%s", frame)
		}
	})
}

// TestNativeErrors checks what resolution rejects on 386 and accepts on a
// 64-bit target: a native constant, bound symbol or comparison immediate
// beyond 32 bits, and a program tied to another host's pointer width; and
// what the IR rejects everywhere: native mixed with 64 bits.
func TestNativeErrors(t *testing.T) {
	f := compile.Func{ABI: abi.C, Stack: nativePlatform}
	constant := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Bits: nativeWidth, Imm: 1 << 32}}}
	symbol := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Bits: nativeWidth, Symbol: "big"}}}
	immediate := nativeLoop(t, nativeWidth)
	for _, step := range immediate.Control.Steps {
		if step.Predicate != nil {
			step.Predicate.Left.Immediate = 1 << 40
		}
	}
	host := nativeArithmetic(t, nativeWidth)
	host.HostPointerBits = 64
	mixed := &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: nativeWidth}, {Op: ir.OpParam, Bits: 64}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
	}, Result: 2}
	bound := f
	bound.Constants = map[string]uint64{"big": 1 << 32}
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		for name, test := range map[string]struct {
			p *ir.Program
			f compile.Func
		}{"constant": {constant, f}, "symbol": {symbol, bound}, "immediate": {immediate, f}, "host": {host, f}} {
			_, err := compile.Lower(target, test.p, test.f)
			_, streamErr := streamUnit(target, nativeSeal(t, test.p), test.f)
			if arch != "386" {
				if err != nil || streamErr != nil {
					t.Errorf("%s: Lower %v, Stream %v", name, err, streamErr)
				}
				continue
			}
			var invalid *ir.ValidationError
			if !errors.Is(err, compile.ErrInvalidFunction) || name != "symbol" && !errors.As(err, &invalid) {
				t.Errorf("%s: Lower returned %v", name, err)
			}
			if name != "host" && !errors.Is(streamErr, compile.ErrInvalidFunction) {
				t.Errorf("%s: Stream returned %v", name, streamErr)
			}
		}
		if _, err := compile.Lower(target, mixed, f); !errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("native + 64: Lower returned %v", err)
		}
		checked := f
		checked.CheckSegments = true
		for _, g := range []compile.Func{f, checked} {
			if !g.CheckSegments && tier == compile.TierBaseline {
				continue // the baseline tier trusts a front end that does not check
			}
			s, err := compile.NewStream(target, g)
			if err != nil {
				t.Fatal(err)
			}
			err = compile.ProgramSegments(mixed, s.Segment)
			if err == nil {
				_, err = s.Unit()
			}
			if !errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("native + 64: Stream (CheckSegments %v) returned %v", g.CheckSegments, err)
			}
		}
	})
}

// TestNativeEmitter checks that the Emitter resolves its fragments for the
// target it emits for.
func TestNativeEmitter(t *testing.T) {
	fragment := func(w uint8) *ir.Program {
		return &ir.Program{Instructions: []ir.Instruction{
			{Op: ir.OpConst, Bits: w, Imm: nativeImmediate(w, -8)},
			{Op: ir.OpConst, Bits: w, Imm: 5},
			{Op: ir.OpAdd, Bits: w, A: 0, B: 1},
		}, Result: 2}
	}
	emit := func(target compile.Target, p ir.Input) (string, error) {
		e := compile.NewEmitter()
		if err := e.AppendProgram(p); err != nil {
			return "", err
		}
		if err := e.Exit(); err != nil {
			return "", err
		}
		return e.EmitAssembly(target, compile.Func{ABI: abi.C})
	}
	for _, arch := range nativeArchitectures {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		native := nativeSeal(t, fragment(nativeWidth))
		got, err := emit(target, native)
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		want, err := emit(target, fragment(nativeTargetBits(arch)))
		if err != nil || got != want {
			t.Errorf("%s: native fragment (%v)\n%s\nwant\n%s", arch, err, got, want)
		}
		host := fragment(nativeWidth)
		host.HostPointerBits = 64
		if _, err := emit(target, host); (arch == "386") != errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("%s: a fragment tied to 64-bit pointers returned %v", arch, err)
		}
	}
}

// TestNativeStreamLate checks a Stream whose first native value comes
// after fixed-width code in its segment, which the engine finds as it
// records the segment, also after a vector operation has started the
// scalarizer: each lowers as the program of the target's width does.
func TestNativeStreamLate(t *testing.T) {
	late := func(w uint8, vector bool) *ir.Program {
		code := []ir.Instruction{
			{Op: ir.OpConst, Bits: 64, Imm: 5},
			{Op: ir.OpConst, Bits: 64, Imm: 7},
			{Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
		}
		if vector {
			code = append(code,
				ir.Instruction{Op: ir.OpVSplat, Type: ir.Vec(2, 64), Bits: 64, A: 2},
				ir.Instruction{Op: ir.OpVExtract, Type: ir.Scalar(64), Bits: 64, A: 3, Imm: 1})
		}
		n := len(code)
		code = append(code,
			ir.Instruction{Op: ir.OpCastUnsigned, Bits: w, A: n - 1},
			ir.Instruction{Op: ir.OpConst, Bits: w, Imm: nativeImmediate(w, -8)},
			ir.Instruction{Op: ir.OpAnd, Bits: w, A: n, B: n + 1},
			ir.Instruction{Op: ir.OpShiftLeft, Bits: w, A: n + 2, Imm: 4})
		return &ir.Program{Instructions: code, Result: len(code) - 1}
	}
	f := compile.Func{ABI: abi.C, Stack: nativePlatform}
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		for _, vector := range []bool{false, true} {
			native := nativeSeal(t, late(nativeWidth, vector))
			fixed := nativeSeal(t, late(nativeTargetBits(arch), vector))
			if got, want := nativeListing(t, target, native, f), nativeListing(t, target, fixed, f); got != want {
				t.Errorf("vector %v: Lower listing\n%s\nwant\n%s", vector, got, want)
			}
			for _, check := range []bool{false, true} {
				g := f
				g.CheckSegments = check
				var listings [2]string
				for k, p := range []*ir.SealedProgram{native, fixed} {
					u, err := streamUnit(target, p, g)
					if err != nil {
						t.Fatalf("vector %v CheckSegments %v: %v", vector, check, err)
					}
					if listings[k], err = u.Listing(); err != nil {
						t.Fatal(err)
					}
				}
				if listings[0] != listings[1] {
					t.Errorf("vector %v CheckSegments %v: Stream listing\n%s\nwant\n%s", vector, check, listings[0], listings[1])
				}
			}
		}
	})
}
