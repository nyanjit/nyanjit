package compile_test

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

var stackArchitectures = []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"}

var stackTiers = []compile.Tier{compile.TierOptimized, compile.TierBaseline}

// stackProgram returns a raw program for pointer width bits with one area of
// words pointer-sized words and alignment align. It reads word 0, stores its
// argument to the last word, and returns the old word 0 plus the stored word
// loaded back: its argument, since the area is zeroed at entry.
func stackProgram(t testing.TB, bits uint8, words, align int) *ir.SealedProgram {
	t.Helper()
	p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: words * int(bits/8), Align: align}}}
	add := func(ins ir.Instruction) int {
		p.Instructions = append(p.Instructions, ins)
		return len(p.Instructions) - 1
	}
	load, store := ir.OpLoad64, ir.OpStore64
	if bits == 32 {
		load, store = ir.OpLoad32, ir.OpStore32
	}
	x := add(ir.Instruction{Op: ir.OpParam, Bits: bits})
	base := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	old := add(ir.Instruction{Op: load, Bits: bits, A: base, Aligned: bits == 32})
	last := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: base, B: add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: uint64((words - 1) * int(bits/8))})})
	add(ir.Instruction{Op: store, Bits: bits, A: last, B: x, Aligned: bits == 32})
	loaded := add(ir.Instruction{Op: load, Bits: bits, A: last, Aligned: bits == 32})
	p.Result = add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: old, B: loaded})
	sealed, err := ir.SealOwned(p)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func pointerBits(arch string) uint8 {
	if arch == "386" {
		return 32
	}
	return 64
}

// Areas live in the frame with a platform stack and in the workspace
// without one, on every target and tier; native code reads them as zero on
// every entry, although the previous call wrote them.
func TestStackAreaPlacement(t *testing.T) {
	t.Run("zero pairs", stackZeroPairs)
	if runtime.GOOS == "linux" {
		t.Run("entry", stackEntryLoops)
	}
	for _, arch := range stackArchitectures {
		for _, tier := range stackTiers {
			bits := pointerBits(arch)
			words := 6
			p := stackProgram(t, bits, words, int(bits/8))
			for _, f := range []compile.Func{
				{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}},
				{ABI: abi.C},
			} {
				name := fmt.Sprintf("%s/tier%d/stack%d", arch, tier, f.Stack.Practice)
				u, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: tier}, f)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				r, need := u.Report(), words*int(bits/8)
				if f.Stack.Practice == abi.StackPlatform {
					if r.StackBytes() < need || r.WorkspaceBytes() != 0 {
						t.Errorf("%s: %d stack bytes, %d workspace bytes; want at least %d on the stack", name, r.StackBytes(), r.WorkspaceBytes(), need)
					}
				} else if r.WorkspaceBytes() < need || r.StackBytes() != 0 || r.SpillStorage() != abi.SpillWorkspace {
					t.Errorf("%s: %d workspace bytes (%v), %d stack bytes; want at least %d in the workspace", name, r.WorkspaceBytes(), r.SpillStorage(), r.StackBytes(), need)
				}
				if _, err := u.Listing(); err != nil {
					t.Errorf("%s: listing: %v", name, err)
				}
				if arch != runtime.GOARCH {
					continue
				}
				template, err := u.Template()
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				code, err := template.Bind(nil)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				for _, x := range []uintptr{0x5a5a, 7, 0x1234} {
					if got, err := code.Call(x); err != nil || got != x {
						t.Errorf("%s(%#x) = %#x, %v; the area was not zeroed at entry", name, x, got, err)
					}
				}
				code.Close()
			}
		}
	}
}

// Areas count toward the spill words: beyond them Lower returns a
// *LimitError at both tiers.
func TestStackAreaSpillWordsLimit(t *testing.T) {
	for _, arch := range stackArchitectures {
		for _, tier := range stackTiers {
			bits := pointerBits(arch)
			spec := compile.TargetSpec{Architecture: arch, Tier: tier}
			if _, err := lowerUnit(stackProgram(t, bits, 3000, int(bits/8)), spec, compile.Func{ABI: abi.C}); err != nil {
				t.Errorf("%s/%v: 3000 words: %v", arch, tier, err)
			}
			_, err := lowerUnit(stackProgram(t, bits, 4097, int(bits/8)), spec, compile.Func{ABI: abi.C})
			var limit *compile.LimitError
			if !errors.As(err, &limit) || limit.Kind != compile.LimitSpillWords || limit.Needed <= limit.Limit {
				t.Errorf("%s/%v: 4097 words: %v", arch, tier, err)
			}
		}
	}
}

// A platform-stack frame holds the areas within BytesAvailable.
func TestStackAreaBytesAvailable(t *testing.T) {
	for _, arch := range stackArchitectures {
		for _, tier := range stackTiers {
			bits := pointerBits(arch)
			f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 256}}
			_, err := lowerUnit(stackProgram(t, bits, 64, int(bits/8)), compile.TargetSpec{Architecture: arch, Tier: tier}, f)
			if !errors.Is(err, compile.ErrStackRequired) {
				t.Errorf("%s/%v: %d-byte area in a 256-byte budget: %v", arch, tier, 64*bits/8, err)
			}
		}
	}
}

// A Go-managed frame holds its areas at any size: its split prologue grows
// the goroutine stack, so the former managed-frame limit (640 bytes on
// 64-bit targets, 240 on 386) is gone, also on a fresh goroutine.
func TestStackAreaManagedLargeFrames(t *testing.T) {
	if !compile.SplitPrologues {
		t.Skip("needs split prologues (split_gate_on.go)")
	}
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	bits := pointerBits(runtime.GOARCH)
	for _, tier := range stackTiers {
		for _, abiFlavor := range []abi.Flavor{abi.Go, abi.C} {
			ran := 0
			for _, words := range []int{1, 8, 32, 60, 100, 200, 1000} {
				f := compile.Func{ABI: abiFlavor, Context: compile.ContextGoManaged, AssumePointerFree: true,
					Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
				u, err := lowerUnit(stackProgram(t, bits, words, int(bits/8)), compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatalf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
				}
				// Split prologues lift the former 640-byte (240 on 386)
				// managed-frame limit, for C entries on ppc64le too.
				template, err := u.Template()
				if err != nil {
					t.Fatalf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
				}
				code, err := template.Bind(nil)
				if err != nil {
					t.Fatalf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
				}
				run := func(x uintptr) {
					var got uintptr
					var err error
					if abiFlavor == abi.Go && bits == 32 {
						// A 386 Go-ABI entry writes an 8-byte result.
						var fn func(uint32) uint64
						if err := code.Func(&fn); err != nil {
							t.Error(err)
							return
						}
						got = uintptr(uint32(fn(uint32(x))))
					} else if abiFlavor == abi.Go {
						var fn func(uint64) uint64
						if err := code.Func(&fn); err != nil {
							t.Error(err)
							return
						}
						got = uintptr(fn(uint64(x)))
					} else if got, err = code.Call(x); err != nil {
						t.Error(err)
						return
					}
					if got != x {
						t.Errorf("%v/%v/%d words: f(%#x) = %#x", tier, abiFlavor, words, x, got)
					}
				}
				for _, x := range []uintptr{3, 0x77} {
					run(x)
					// A fresh goroutine starts with a small stack, which
					// the split prologue grows.
					done := make(chan struct{})
					go func() {
						defer close(done)
						run(x)
					}()
					<-done
				}
				code.Close()
				ran++
			}
			if ran != 7 {
				t.Errorf("%v/%v: %d frames ran", tier, abiFlavor, ran)
			}
		}
	}
}

// A Go-managed function with stack areas may make calls when no address of
// an area is live across them (stack_address_check_test.go has the rule):
// this one stores to its area before the call and keeps nothing.
func TestStackAreaManagedCalls(t *testing.T) {
	if hostBits != 64 {
		t.Skip("StackData binds the program to this host's pointer width; the fixture lowers for 64-bit targets")
	}
	p := finished(t, func(b *nyanjit.Builder) {
		x := b.Param()
		nyanjit.StackData[uint64](b).Store(x)
		b.Return(b.CallC(b.Symbol("callee"), x))
	})
	for _, arch := range []string{"amd64", "arm64", "riscv64", "ppc64le", "loong64"} {
		for _, tier := range stackTiers {
			f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
				Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			if _, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: tier}, f); err != nil {
				t.Errorf("%s/%v: managed call with a stack area: %v", arch, tier, err)
			}
		}
	}
}

// Areas align to at most 2048 bytes, the alignment a goroutine stack move
// keeps, on every target. An address narrower than a pointer is a backend
// limit.
func TestStackAreaAlignmentAndWidthLimits(t *testing.T) {
	for _, tier := range stackTiers {
		for _, c := range []struct {
			arch  string
			align int
			ok    bool
		}{
			{"386", 4, true}, {"386", 8, true}, {"386", 16, true}, {"386", 256, true}, {"386", 2048, true}, {"386", 4096, false},
			{"amd64", 16, true}, {"arm64", 16, true}, {"riscv64", 16, true}, {"ppc64le", 16, true}, {"loong64", 16, true},
			{"amd64", 64, true}, {"arm64", 2048, true}, {"riscv64", 32, true}, {"ppc64le", 256, true}, {"loong64", 128, true},
			{"amd64", 4096, false}, {"arm64", 4096, false}, {"riscv64", 1 << 16, false}, {"ppc64le", 4096, false}, {"loong64", 4096, false},
		} {
			for _, stack := range []abi.StackPractice{abi.StackPlatform, abi.StackNoUse} {
				f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack}}
				if stack == abi.StackPlatform {
					f.Stack.BytesAvailable = 4096
				}
				_, err := lowerUnit(stackProgram(t, pointerBits(c.arch), 3, c.align), compile.TargetSpec{Architecture: c.arch, Tier: tier}, f)
				if c.ok && err != nil || !c.ok && !errors.Is(err, compile.ErrBackendLimit) {
					t.Errorf("%s/%v/%v: alignment %d: %v", c.arch, tier, stack, c.align, err)
				}
			}
		}
		_, err := lowerUnit(stackProgram(t, 32, 3, 4), compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{ABI: abi.C})
		if !errors.Is(err, compile.ErrBackendLimit) {
			t.Errorf("%v: 32-bit stack address on arm64: %v", tier, err)
		}
	}
}

// A 16-byte aligned area's address is rounded up at run time.
func TestStackAreaAlignedAddress(t *testing.T) {
	if runtime.GOARCH == "386" {
		t.Skip("386 frames align areas to 4 bytes")
	}
	p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: 1, Align: 1}, {Bytes: 32, Align: 16}, {Bytes: 8, Align: 8}}}
	p.Instructions = []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpStackAddress, Imm: 1},
		{Op: ir.OpConst, Imm: 15},
		{Op: ir.OpAnd, A: 1, B: 2},
		{Op: ir.OpStore64, A: 1, B: 0},
		{Op: ir.OpLoad64, A: 1},
		{Op: ir.OpAdd, A: 3, B: 5},
	}
	p.Result = 6
	for _, tier := range stackTiers {
		for _, f := range []compile.Func{{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}, {ABI: abi.C}} {
			template, err := lowerTemplate(p, compile.TargetSpec{Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			code, err := template.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := code.Call(0x40); err != nil || got != 0x40 {
				t.Errorf("%v/%v: misaligned 16-byte area: %#x, %v", tier, f.Stack.Practice, got, err)
			}
			code.Close()
		}
	}
}

// Hardened code clamps a checked index into a stack area on its success
// edge, at both tiers, as it does for every Data index.
func TestStackAreaHardenClamp(t *testing.T) {
	if hostBits != 64 {
		t.Skip("StackData binds the program to this host's pointer width; the fixture lowers for 64-bit targets")
	}
	p := finished(t, func(b *nyanjit.Builder) {
		i := b.Param()
		array := nyanjit.StackData[[8]uint64](b)
		bad := b.NewLabel()
		array.Index(i, bad).Store(i)
		b.Return(array.Field("[0]"))
		b.Bind(bad)
		b.Return(b.Const(0))
	})
	f := compile.Func{Context: compile.ContextExternal, Harden: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, c := range []struct{ arch, clamp string }{
		{"amd64", `\.byte 4[89a-f] 0f 43 `}, // CMOVAE r64, r64
		{"arm64", `csel`},
		{"ppc64le", `isel r\d+, r\d+, r\d+, 0`},
		{"riscv64", ""},
		{"loong64", ""},
	} {
		for _, tier := range stackTiers {
			listing, err := lowerListing(p, compile.TargetSpec{Architecture: c.arch, Tier: tier}, f)
			if c.clamp == "" {
				if !errors.Is(err, compile.ErrUnsupported) {
					t.Errorf("%s/%v: hardened control flow accepted without a speculation barrier: %v", c.arch, tier, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s/%v: %v", c.arch, tier, err)
			}
			if !regexp.MustCompile(c.clamp).MatchString(listing) {
				t.Errorf("%s/%v: no index clamp:\n%s", c.arch, tier, listing)
			}
		}
	}
}

// A Go-managed frame holds the areas within the managed-frame limit (640
// bytes on 64-bit targets, 240 on 386): Template returns a *LimitError
// beyond it, never a crash, and the frames below it run.
func TestStackAreaManagedFrameLimit(t *testing.T) {
	if compile.SplitPrologues {
		t.Skip("split prologues replace this behaviour (split_gate_on.go)")
	}
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	bits := pointerBits(runtime.GOARCH)
	for _, tier := range stackTiers {
		for _, abiFlavor := range []abi.Flavor{abi.Go, abi.C} {
			ran, limited := 0, 0
			for _, words := range []int{1, 8, 32, 60, 100, 200} {
				f := compile.Func{ABI: abiFlavor, Context: compile.ContextGoManaged, AssumePointerFree: true,
					Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
				u, err := lowerUnit(stackProgram(t, bits, words, int(bits/8)), compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatalf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
				}
				template, err := u.Template()
				var limit *compile.LimitError
				switch {
				case errors.As(err, &limit):
					if limit.Kind != compile.LimitFrameBytes || limit.Needed <= limit.Limit || limit.Needed < words*int(bits/8) {
						t.Errorf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
					}
					limited++
					continue
				case err != nil:
					t.Fatalf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
				case words*int(bits/8) > 640:
					t.Fatalf("%v/%v/%d words: a frame above the managed limit was accepted", tier, abiFlavor, words)
				}
				code, err := template.Bind(nil)
				if err != nil {
					t.Fatalf("%v/%v/%d words: %v", tier, abiFlavor, words, err)
				}
				for _, x := range []uintptr{3, 0x77} {
					var got uintptr
					if abiFlavor == abi.Go && bits == 32 {
						// A 386 Go-ABI entry writes an 8-byte result.
						var fn func(uint32) uint64
						if err := code.Func(&fn); err != nil {
							t.Fatal(err)
						}
						got = uintptr(uint32(fn(uint32(x))))
					} else if abiFlavor == abi.Go {
						var fn func(uint64) uint64
						if err := code.Func(&fn); err != nil {
							t.Fatal(err)
						}
						got = uintptr(fn(uint64(x)))
					} else if got, err = code.Call(x); err != nil {
						t.Fatal(err)
					}
					if got != x {
						t.Errorf("%v/%v/%d words: f(%#x) = %#x", tier, abiFlavor, words, x, got)
					}
				}
				code.Close()
				ran++
			}
			// ppc64le's managed C frames may leave no room for an area.
			if ran == 0 && !(runtime.GOARCH == "ppc64le" && abiFlavor == abi.C) || limited == 0 {
				t.Errorf("%v/%v: %d frames ran, %d over the limit", tier, abiFlavor, ran, limited)
			}
		}
	}
}

// An area aligned above the slots' alignment gets an address rounded up at
// run time, inside its own slots: on every target, at both tiers, on a
// platform stack and in a workspace, the address is aligned, and stores to
// the area's last word and to the areas around it do not overlap.
func TestStackAreaOverAlignedAddress(t *testing.T) {
	requireForeign(t)
	bits := hostBits
	for _, align := range []int{8, 16, 32, 64, 256, 2048} {
		areas := []ir.StackArea{{Bytes: 3, Align: 1}, {Bytes: 40, Align: align}, {Bytes: 8, Align: 4}}
		p := stackFixtureProgramAreas(t, bits, areas, func(fx *stackFixture) {
			a := fx.sa(fx.entry, 1)
			last := fx.op(fx.entry, ir.OpAdd, a, fx.constant(fx.entry, uint64(40-int(bits/8))))
			fx.store(fx.entry, fx.sa(fx.entry, 0), fx.constant(fx.entry, 1))
			fx.store(fx.entry, fx.sa(fx.entry, 2), fx.constant(fx.entry, 2))
			fx.store(fx.entry, a, fx.x)
			fx.store(fx.entry, last, fx.x)
			sum := fx.op(fx.entry, ir.OpAdd, fx.load(fx.entry, a), fx.load(fx.entry, last))
			sum = fx.op(fx.entry, ir.OpAdd, sum, fx.load(fx.entry, fx.sa(fx.entry, 0)))
			sum = fx.op(fx.entry, ir.OpAdd, sum, fx.load(fx.entry, fx.sa(fx.entry, 2)))
			low := fx.op(fx.entry, ir.OpAnd, a, fx.constant(fx.entry, uint64(align-1)))
			fx.r.pb.Return(fx.entry, fx.op(fx.entry, ir.OpAdd, sum, fx.op(fx.entry, ir.OpMul, low, fx.constant(fx.entry, 1<<16))))
		})
		for _, tier := range stackTiers {
			for _, f := range []compile.Func{{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}, {ABI: abi.C}} {
				template, err := lowerTemplate(p, compile.TargetSpec{Tier: tier}, f)
				if err != nil {
					t.Fatalf("align %d, %v/%v: %v", align, tier, f.Stack.Practice, err)
				}
				code, err := template.Bind(nil)
				if err != nil {
					t.Fatal(err)
				}
				want := uintptr(2*0x40 + 1 + 2)
				for depth := range 4 {
					// Different depths place the frame differently.
					atDepth(depth, func() {
						if got, err := code.Call(0x40); err != nil || got != want {
							t.Errorf("align %d, %v/%v: got %#x, %v, want %#x (an unaligned address shows above bit 16)", align, tier, f.Stack.Practice, got, err, want)
						}
					})
				}
				code.Close()
			}
		}
	}
}

// atDepth runs f below depth frames of its own.
func atDepth(depth int, f func()) {
	var pad [3]uint64
	pad[depth%3] = uint64(depth)
	if depth == 0 {
		f()
		return
	}
	atDepth(depth-1, f)
	runtime.KeepAlive(&pad)
}

// Parameterless entry loops with a stack-area counter. A heap guard caps
// the laps at 10, so a re-zeroing bug returns a wrong count, not a hang.
func stackEntryProgram(t *testing.T, kind string, guard, sink *uint64) *ir.SealedProgram {
	b := nyanjit.NewBuilder()
	top := b.NewLabel()
	b.Bind(top)
	back := top
	if kind == "alias" {
		back = b.NewLabel()
		b.Bind(back)
	}
	area := nyanjit.StackData[uint64](b).Addr()
	c := b.Add(b.Load64(area), b.Const(1))
	b.Store64(area, c)
	g := b.ConstNative(uint64(uintptr(unsafe.Pointer(guard))))
	laps := b.Add(b.Load64(g), b.Const(1))
	b.Store64(g, laps)
	f := b.FMin(b.ConstBits(64, math.Float64bits(1)), b.ConstBits(64, math.Float64bits(2)))
	b.Store64(b.ConstNative(uint64(uintptr(unsafe.Pointer(sink)))), f)
	exit := b.NewLabel()
	b.Branch(b.CompareImmediate(laps, ir.BranchGreaterEqual, 10), exit)
	more := b.Compare(c, ir.BranchLess, b.Const(3))
	switch kind {
	case "branch", "alias":
		b.Branch(more, back)
	case "jump":
		b.Branch(more.Not(), exit)
		b.Jump(back)
	case "raw":
		b.Branch(more.Not(), exit)
		b.Switch(c, []nyanjit.Label{back}, back)
	case "switch-default":
		b.Switch(b.PredicateValue(more, 64), []nyanjit.Label{exit}, back)
	case "switch":
		sel := b.PredicateValue(more, 64)
		b.Switch(sel, []nyanjit.Label{exit, back}, exit)
	}
	if kind == "branch" || kind == "alias" {
		b.Jump(exit)
	}
	b.Bind(exit)
	b.Return(c)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if kind != "raw" {
		return p
	}
	// Builder.Jump can fill a pending branch's Other edge. Replace a
	// dedicated switch so the only incoming loop edge is a real TermJump.
	raw := p.Clone()
	for i, step := range raw.Control.Steps {
		if step.Term == ir.TermSwitch {
			raw.Control.Steps[i] = ir.ControlStep{Term: ir.TermJump, Start: step.Start, End: step.End, To: step.To, Other: -1, Result: -1}
			p, err = ir.SealOwned(raw)
			if err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	t.Fatal("missing switch")
	return nil
}

func stackEntryLoops(t *testing.T) {
	for _, mode := range []string{"default", "ssa"} {
		t.Run(mode, func(t *testing.T) {
			if mode == "ssa" {
				compile.WithSSAPipeline(t)
			}
			for _, kind := range []string{"branch", "alias", "jump", "switch", "switch-default", "raw"} {
				for _, tier := range stackTiers {
					t.Run(fmt.Sprintf("%s/tier%d", kind, tier), func(t *testing.T) {
						guard, sink := new(uint64), new(uint64)
						var pins runtime.Pinner
						pins.Pin(guard)
						pins.Pin(sink)
						defer pins.Unpin()
						p := stackEntryProgram(t, kind, guard, sink)
						want, err := irinterp.Run(p, nil, nil)
						if err != nil || want.Lo != 3 || *guard != 3 {
							t.Fatalf("interpreter %v laps %d: %v", want, *guard, err)
						}
						*guard, *sink = 0, 0
						code, err := nyanjit.Compile(p, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
						if err != nil {
							t.Fatal(err)
						}
						defer code.Close()
						got, err := code.Call()
						if err != nil || !want.Matches(uint64(got), 0) || *guard != 3 || *sink != math.Float64bits(1) {
							t.Errorf("got %d laps %d min %#x want %v: %v", got, *guard, *sink, want, err)
						}
					})
				}
			}
		})
	}
}

// Check both sides of the STP offset limit and odd tails. Each store
// must continue exactly where the preceding one ended.
func stackZeroPairs(t *testing.T) {
	// Workspace pairs use X8 without a frame header. Hardening keeps
	// independent stores even when the pair would fit.
	for _, harden := range []bool{false, true} {
		text, err := lowerListing(stackProgram(t, 64, 65, 8), compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, compile.Func{ABI: abi.C, Harden: harden})
		if err != nil {
			t.Fatal(err)
		}
		want := 32
		if harden {
			want = 0
		}
		if got := strings.Count(text, "stp X16, X16, [X8,"); got != want {
			t.Fatalf("workspace harden=%v: %d pairs, want %d\n%s", harden, got, want, text)
		}
	}
	for _, words := range []int{1, 2, 3, 61, 62, 63, 64, 65, 124} {
		for _, tier := range stackTiers {
			f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			text, err := lowerListing(stackProgram(t, 64, words, 8), compile.TargetSpec{Architecture: "arm64", Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			next := 16
			for _, line := range strings.Split(text, "\n") {
				if !strings.Contains(line, "str X16, [SP,") && !strings.Contains(line, "stp X16, X16, [SP,") {
					continue
				}
				width, op := 8, "str X16,"
				if tier == compile.TierOptimized && next <= 504 && next+16 <= 16+8*words {
					width, op = 16, "stp X16, X16,"
				}
				if !strings.Contains(line, fmt.Sprintf("%s [SP, #%d]", op, next)) {
					t.Fatalf("%d words, tier %d: expected %s at %d, got %s", words, tier, op, next, line)
				}
				next += width
			}
			if next != 16+8*words {
				t.Fatalf("%d words: end %d\n%s", words, next, text)
			}
		}
	}
}
