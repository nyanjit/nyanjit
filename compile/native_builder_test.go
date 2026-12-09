package compile_test

import (
	"regexp"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// nativeBuilt finishes a root Builder's program.
func nativeBuilt(t *testing.T, build func(b *n.Builder)) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// native386SSE matches what a 64-bit value costs the 386 baseline engine:
// XMM registers and the moves and arithmetic that use them.
var native386SSE = regexp.MustCompile(`(?i)\bxmm\d|\bmovd\b|\bmovq\b|\bpunpck|\bpaddq\b|\bpsubq\b`)

// native386Pairs matches a register pair's carry arithmetic.
var native386Pairs = regexp.MustCompile(`(?i)\badc\b|\bsbb\b`)

// native386Deref matches a 32-bit load through a register other than ESP:
// the program's own load, not a stack argument's.
var native386Deref = regexp.MustCompile(`(?i)dword ptr \[e(ax|bx|cx|dx|si|di|bp)\b`)

// TestBuilderNativeOn386 lowers nyancc's 386 reproducers, built with the
// Builder on this host, for 386 at TierBaseline, TierOptimized and through
// the SSA pipeline: ParamNative; Load32; Return is one plain 32-bit load
// without SSE, as the program built with a 32-bit parameter is, and
// `int f(int *p) { return *p + 1; }` adds at 32 bits without register
// pairs. The Builder emits native widths whatever the host's.
func TestBuilderNativeOn386(t *testing.T) {
	f := compile.Func{ABI: abi.C, Stack: nativePlatform}
	load := func(native bool) *ir.SealedProgram {
		return nativeBuilt(t, func(b *n.Builder) {
			var p n.Value
			if native {
				p = b.ParamNative()
			} else {
				p = b.ParamBits(32)
			}
			b.Return(b.Load32(p))
		})
	}
	increment := func(native bool) *ir.SealedProgram {
		return nativeBuilt(t, func(b *n.Builder) {
			var p n.Value
			if native {
				p = b.ParamNative()
			} else {
				p = b.ParamBits(32)
			}
			b.Results(abi.Word{Kind: abi.WordSigned, Bits: 32})
			b.Return(b.Add(b.Load32(p), b.ConstBits(32, 1)))
		})
	}
	for _, p := range []*ir.SealedProgram{load(true), increment(true)} {
		if ins := p.Instructions()[0]; ins.Op != ir.OpParam || ins.Bits != ir.NativeWidth {
			t.Fatalf("ParamNative emitted %+v, want a native OpParam", ins)
		}
	}
	lowered := 0
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		if arch != "386" {
			return
		}
		for name, programs := range map[string][2]*ir.SealedProgram{
			"load":      {load(true), load(false)},
			"increment": {increment(true), increment(false)},
		} {
			got := nativeListing(t, target, programs[0], f)
			if want := nativeListing(t, target, programs[1], f); got != want {
				t.Errorf("%s: native listing\n%s\nwant the 32-bit program's\n%s", name, got, want)
			}
			if native386SSE.MatchString(got) {
				t.Errorf("%s: SSE in\n%s", name, got)
			}
			if k := len(native386Deref.FindAllString(got, -1)); k != 1 {
				t.Errorf("%s: %d 32-bit loads through the pointer, want 1:\n%s", name, k, got)
			}
			if name == "increment" {
				if native386Pairs.MatchString(got) || !regexp.MustCompile(`(?i)\b(add|inc|lea)\b`).MatchString(got) {
					t.Errorf("increment: not one 32-bit addition:\n%s", got)
				}
			}
			lowered++
		}
	})
	if lowered != 6 {
		t.Errorf("lowered %d 386 programs, want 6 (two programs, three pipelines)", lowered)
	}
}

// TestBuilderNativeFrameAndCheckpoints lowers Builder programs with
// FrameAddress, ReturnAddress, Checkpoint, CheckpointStart and Resume,
// built on this host, for all six targets in every pipeline: their
// operands are native, which every target resolves to its pointer width,
// and each lowers as its resolved fixed-width program. On 386 the frame
// values need no SSE.
func TestBuilderNativeFrameAndCheckpoints(t *testing.T) {
	programs := map[string]*ir.SealedProgram{
		"frame values": nativeBuilt(t, func(b *n.Builder) {
			b.Return(b.Add(b.ReturnAddress(), b.FrameAddress()))
		}),
		"checkpoints": nativeBuilt(t, func(b *n.Builder) {
			record, value, top, entry := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
			// The key is loaded at run time, at 32 bits on every target.
			key := b.CastNative(b.Load32(b.ConstNative(0x1000)))
			returned := b.Checkpoint(record, key)
			b.CheckpointStart(record, top, entry, key)
			second := b.NewLabel()
			b.Branch(b.CompareImmediate(returned, ir.BranchNotEqual, 0), second)
			b.Resume(record, value, key)
			b.Bind(second)
			b.Return(returned)
		}),
	}
	for name, p := range programs {
		for _, ins := range p.Instructions() {
			switch ins.Op {
			case ir.OpReturnAddress, ir.OpFrameAddress, ir.OpCheckpoint:
				if ins.Bits != ir.NativeWidth {
					t.Errorf("%s: the Builder emitted %v of %d bits, want native", name, ins.Op, ins.Bits)
				}
			}
		}
	}
	lowered := 0
	forNativeTiers(t, func(t *testing.T, arch string, tier compile.Tier, target compile.Target) {
		for name, p := range programs {
			listing := nativeListing(t, target, p, tailForeign)
			fixed, err := p.Resolve(nativeTargetBits(arch))
			if err != nil {
				t.Fatal(err)
			}
			if want := nativeListing(t, target, fixed, tailForeign); listing != want {
				t.Errorf("%s: native listing\n%s\nwant the %d-bit program's\n%s", name, listing, nativeTargetBits(arch), want)
			}
			// The 386 engine reloads a Checkpoint's result, which returns
			// twice, from its slot with movsd at any width (stage 4).
			if arch == "386" && name == "frame values" && native386SSE.MatchString(listing) {
				t.Errorf("%s: SSE on 386:\n%s", name, listing)
			}
			if arch == "386" && name == "checkpoints" && !strings.Contains(listing, checkpointSequence386) {
				t.Errorf("checkpoints: no Checkpoint sequence on 386:\n%s", listing)
			}
			lowered++
		}
	})
	// Two programs on six targets at TierBaseline and TierOptimized, and at
	// TierOptimized through the SSA pipeline.
	if want := 2 * 6 * 3; lowered != want {
		t.Errorf("lowered %d programs, want %d", lowered, want)
	}
}

// checkpointSequence386 starts the 386 Checkpoint sequence.
const checkpointSequence386 = "call $+5"
