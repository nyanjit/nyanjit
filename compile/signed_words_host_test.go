//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// Extension of narrow integers by kind at C boundaries (signed_words.go),
// run against C code: Clang-compiled functions (cSignedStubs) that report
// the argument words they receive, that rely on the caller's or callee's
// extension as their psABI lets them, and that leave a narrow result's
// upper bits as they please.

// signedValues are 64-bit inputs whose low 8, 16 and 32 bits cover both
// signs and the extremes, with garbage above them.
var signedValues = []uint64{
	0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xfffe, 0xffff, 0x7fffffff, 0x80000000, 0xfffffffd, 0xffffffff,
	0x1234_5678_9abc_def0, 0xdead_beef_8765_4381, 0x0123_4567_0000_8080, 0xffff_ffff_ffff_ff85,
}

func sext(x uint64, w uint8) uint64 { s := 64 - w; return uint64(int64(x<<s) >> s) }

func zext(x uint64, w uint8) uint64 {
	if w == 64 {
		return x
	}
	return x & (1<<w - 1)
}

// nativeWord truncates x to the host's register.
func nativeWord(x uint64) uint64 { return uint64(uintptr(x)) }

// signedArgumentWord is the register (on 386 the stack word) in which a C
// callee receives a narrow argument x of w bits and kind on arch: every
// narrow value zero-extended, then sign-extended as signExtendsArgument
// and the riscv64/loong64 32-bit rule say.
func signedArgumentWord(arch string, kind abi.WordKind, w uint8, x uint64) uint64 {
	signed := kind == abi.WordSigned
	switch {
	case (arch == "amd64" || arch == "arm64") && signed && w < 32, (arch == "riscv64" || arch == "loong64") && (signed || w == 32), arch == "ppc64le" && signed:
		return sext(x, w)
	case arch == "386" && signed && w < 32:
		return uint64(uint32(sext(x, w)))
	}
	return zext(x, w)
}

// signedTiers runs body at the baseline tier, at the optimized tier (the
// baseline engine) and through the SSA pipeline.
func signedTiers(t *testing.T, body func(t *testing.T, tier compile.Tier)) {
	t.Run("baseline", func(t *testing.T) { body(t, compile.TierBaseline) })
	t.Run("optimized", func(t *testing.T) { body(t, compile.TierOptimized) })
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		body(t, compile.TierOptimized)
	})
}

var signedStubCodes sync.Map // name -> *execution.Code, for the process lifetime

// signedStub maps the C function name of cSignedStubs and returns its
// address.
func signedStub(t *testing.T, name string) uintptr {
	t.Helper()
	code, ok := cSignedStubs[runtime.GOARCH][name]
	if !ok {
		t.Fatalf("no %s stub for %s", name, runtime.GOARCH)
	}
	if c, ok := signedStubCodes.Load(name); ok {
		entry, _ := c.(*execution.Code).EntryAddress()
		return entry
	}
	c, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C}, nil)
	if err != nil {
		t.Fatal(err)
	}
	actual, _ := signedStubCodes.LoadOrStore(name, c)
	entry, err := actual.(*execution.Code).EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

// signedCaller maps the C caller stub name, f(entry, x) for a native entry
// address and a 64-bit x, for Code.Call.
func signedCaller(t *testing.T, name string) *execution.Code {
	t.Helper()
	code, ok := cSignedStubs[runtime.GOARCH][name]
	if !ok {
		t.Fatalf("no %s stub for %s", name, runtime.GOARCH)
	}
	c, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C, Foreign: true,
		Signature: abi.Signature{Params: []abi.Word{{Bits: hostBits}, {Bits: 64}}, Results: []abi.Word{{Bits: 64}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// signedCompile compiles build for f at tier and binds it.
func signedCompile(t *testing.T, tier compile.Tier, f compile.Func, build func(b *n.Builder)) *execution.Code {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilderFor(target, f)
	build(b)
	u, err := b.Lower()
	if err != nil {
		t.Fatal(err)
	}
	tp, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tp.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { code.Close() })
	return code
}

// signedForeign is a C entry that calls C.
var signedForeign = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}

func callWide(t *testing.T, code *execution.Code, args ...any) uint64 {
	t.Helper()
	lo, hi, err := code.CallPair(execution.Words(args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return execution.Wide(lo, hi)
}

// signedPatterns are the argument words of the raw reporter calls.
var signedPatterns = [][3]abi.Word{
	{{Kind: abi.WordSigned, Bits: 8}, {Bits: 16}, {Kind: abi.WordSigned, Bits: 32}},
	{{Bits: 8}, {Kind: abi.WordSigned, Bits: 16}, {Kind: abi.WordSigned, Bits: 8}},
	{{Kind: abi.WordSigned, Bits: 32}, {Kind: abi.WordSigned, Bits: 8}, {Bits: 32}},
	{{Kind: abi.WordSigned, Bits: 16}, {Bits: 32}, {Kind: abi.WordSigned, Bits: 16}},
}

// rawSignature is the Signature of a raw reporter call with pattern's
// words: its result is the native word (a 386 CallEffect describes no pair
// result).
func rawSignature(pattern [3]abi.Word) abi.Signature {
	return abi.Signature{Params: pattern[:], Results: []abi.Word{{Bits: hostBits}}}
}

// rawCall builds f(x, y, z) that calls the raw reporter of argument k with
// the low bits of x, y and z as pattern's words, through call, and returns
// the word it reports.
func rawCall(raw uintptr, pattern [3]abi.Word, call func(b *n.Builder, target n.Value, sig abi.Signature, args ...n.Value) []n.Value) func(b *n.Builder) {
	return func(b *n.Builder) {
		x, y, z := b.Param(), b.Param(), b.Param()
		args := []n.Value{b.CastUnsigned(x, pattern[0].Bits), b.CastUnsigned(y, pattern[1].Bits), b.CastUnsigned(z, pattern[2].Bits)}
		r := call(b, b.ConstNative(uint64(raw)), rawSignature(pattern), args...)[0]
		if hostBits == 32 {
			r = b.CastUnsigned(r, 64)
		}
		b.Return(r)
	}
}

// TestSignedCArguments checks the word a C callee receives for each narrow
// argument at every position, of either kind, at both tiers and through the
// SSA pipeline; and that a CallEffect promising ZeroExtendedNarrow passes
// them zero-extended whatever their kind.
func TestSignedCArguments(t *testing.T) {
	requireForeign(t)
	arch := runtime.GOARCH
	signedTiers(t, func(t *testing.T, tier compile.Tier) {
		for p, pattern := range signedPatterns {
			for k := range 3 {
				for _, promised := range []bool{false, true} {
					raw := signedStub(t, fmt.Sprintf("raw%d", k))
					call := func(b *n.Builder, target n.Value, sig abi.Signature, args ...n.Value) []n.Value {
						return b.Call(abi.C, target, sig, args...)
					}
					if promised {
						effect, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: rawSignature(pattern)})
						if err != nil {
							t.Fatal(err)
						}
						effect.ZeroExtendedNarrow = true
						call = func(b *n.Builder, target n.Value, sig abi.Signature, args ...n.Value) []n.Value {
							return b.CallWithEffect(target, effect, args...)
						}
					}
					code := signedCompile(t, tier, signedForeign, rawCall(raw, pattern, call))
					for i, x := range signedValues {
						y, z := signedValues[(i+5)%len(signedValues)], signedValues[(i+11)%len(signedValues)]
						in := [3]uint64{x, y, z}
						want := signedArgumentWord(arch, pattern[k].Kind, pattern[k].Bits, in[k])
						if promised {
							want = zext(in[k], pattern[k].Bits)
						}
						if got := callWide(t, code, x, y, z); got != want {
							t.Errorf("pattern %d argument %d (%+v) promised %v: x, y, z = %#x, %#x, %#x: callee got %#x, want %#x", p, k, pattern[k], promised, x, y, z, got, want)
						}
					}
				}
			}
		}
	})
}

// TestSignedCCallees calls Clang-compiled callees of signed char, short and
// int parameters, which on amd64, riscv64, loong64 and ppc64le rely on the
// caller's extension, and of narrow signed results, which leave the upper
// bits as their psABI lets them: the results are the C values, and a narrow
// result is zero-extended at its width (the IR contract) whatever the
// callee left above it.
func TestSignedCCallees(t *testing.T) {
	requireForeign(t)
	signed := func(w uint8) abi.Word { return abi.Word{Kind: abi.WordSigned, Bits: w} }
	i64 := abi.Word{Bits: 64}
	signedTiers(t, func(t *testing.T, tier compile.Tier) {
		for _, w := range []uint8{8, 16, 32} {
			name := map[uint8]string{8: "sc", 16: "ss", 32: "si"}[w]
			take, give := signedStub(t, "take_"+name), signedStub(t, "give_"+name)
			takes := signedCompile(t, tier, signedForeign, func(b *n.Builder) {
				x := b.Param()
				b.Return(b.Call(abi.C, b.ConstNative(uint64(take)), abi.Signature{Params: []abi.Word{signed(w)}, Results: []abi.Word{i64}}, b.CastUnsigned(x, w))[0])
			})
			// The result zero-extended, and sign-extended by the body.
			gives := [2]*execution.Code{}
			for k := range gives {
				gives[k] = signedCompile(t, tier, signedForeign, func(b *n.Builder) {
					x := b.Param()
					r := b.Call(abi.C, b.ConstNative(uint64(give)), abi.Signature{Params: []abi.Word{i64}, Results: []abi.Word{signed(w)}}, x)[0]
					if k == 0 {
						b.Return(b.CastUnsigned(r, 64))
					} else {
						b.Return(b.SignExtend(r, w))
					}
				})
			}
			for _, x := range signedValues {
				if got := callWide(t, takes, x); got != sext(x, w) {
					t.Errorf("take_%s(%#x) = %#x, want %#x", name, x, got, sext(x, w))
				}
				if got := callWide(t, gives[0], x); got != zext(x, w) {
					t.Errorf("give_%s(%#x) zero-extended = %#x, want %#x", name, x, got, zext(x, w))
				}
				if got := callWide(t, gives[1], x); got != sext(x, w) {
					t.Errorf("give_%s(%#x) sign-extended = %#x, want %#x", name, x, got, sext(x, w))
				}
			}
		}
		mix := signedStub(t, "take_mix")
		words := []abi.Word{{Bits: 8}, signed(8), {Bits: 32}, signed(16), signed(32)}
		mixes := signedCompile(t, tier, signedForeign, func(b *n.Builder) {
			x, y := b.Param(), b.Param()
			args := []n.Value{b.CastUnsigned(y, 8), b.CastUnsigned(x, 8), b.CastUnsigned(y, 32), b.CastUnsigned(b.ShiftRight(x, 8), 16), b.CastUnsigned(b.ShiftRight(x, 24), 32)}
			b.Return(b.Call(abi.C, b.ConstNative(uint64(mix)), abi.Signature{Params: words, Results: []abi.Word{i64}}, args...)[0])
		})
		for i, x := range signedValues {
			y := signedValues[(i+7)%len(signedValues)]
			a, bb, c := int64(int8(x)), int64(int16(x>>8)), int64(int32(x>>24))
			want := uint64(a + bb*3 + c*5 + int64(uint8(y))*7 + int64(uint32(y))*11)
			if got := callWide(t, mixes, x, y); got != want {
				t.Errorf("take_mix(x %#x, y %#x) = %#x, want %#x", x, y, got, want)
			}
		}
	})
}

// rawResult calls code's entry through the raw execution.Call path and
// returns the result register (EAX on 386) as the entry left it.
func rawResult(t *testing.T, code *execution.Code, args ...any) uint64 {
	t.Helper()
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	var words execution.ArgumentWords
	copy(words[:], execution.Words(args...))
	// The entry may spill to the workspace Code.Call would supply.
	workspace, err := execution.Scratch(4096)
	if err != nil {
		t.Fatal(err)
	}
	defer execution.FreeScratch(workspace)
	return uint64(execution.Call(abi.C, entry, &words, uintptr(unsafe.Pointer(&workspace[0]))))
}

// entryResultRegister is the register in which a C entry on arch leaves a
// narrow result x of w bits and kind: sign-extended for WordSigned (not a
// 32-bit one on arm64 and amd64, whose psABIs leave the upper half
// unspecified: the body's zero extension stays), and for a 32-bit
// WordUnsigned one on riscv64 and loong64, else zero-extended; with
// Func.ZeroExtendedNarrow (promised) always zero-extended.
func entryResultRegister(arch string, kind abi.WordKind, w uint8, x uint64, promised bool) uint64 {
	switch {
	case promised:
		return zext(x, w)
	case kind == abi.WordSigned && w == 32 && (arch == "arm64" || arch == "amd64"):
		return zext(x, w)
	case kind == abi.WordSigned, w == 32 && (arch == "riscv64" || arch == "loong64"):
		return nativeWord(sext(x, w))
	}
	return zext(x, w)
}

// signedCStack is the stack of the C entries TestSignedCEntries passes to
// C callers: an abi.StackNoUse entry is no C function, since it may keep
// state in its workspace register (on 386 it saves EBX at [EBP]), which a C
// caller does not supply. 240 bytes is what execution grants a non-foreign
// entry on a 32-bit host.
var signedCStack = compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}

// TestSignedCEntries checks generated C entries with narrow parameters and
// results. A WordSigned parameter arrives with whatever upper bits the
// caller leaves (Code.Call passes garbage; Clang's C callers extend only as
// their psABI requires) and the body sees it zero-extended. A narrow result
// leaves extended as the psABI has the callee do (entryResultRegister), so
// Clang's riscv64, loong64 and ppc64le callers, which do not extend it
// again, read the C value; with Func.ZeroExtendedNarrow it leaves
// zero-extended. Code.Call returns either extended by its kind.
func TestSignedCEntries(t *testing.T) {
	requireForeign(t)
	arch := runtime.GOARCH
	signedTiers(t, func(t *testing.T, tier compile.Tier) {
		for _, w := range []uint8{8, 16, 32} {
			name := map[uint8]string{8: "sc", 16: "ss", 32: "si"}[w]
			word := abi.Word{Kind: abi.WordSigned, Bits: w}
			params := signedCompile(t, tier, compile.Func{ABI: abi.C, Stack: signedCStack}, func(b *n.Builder) {
				b.Return(b.SignExtend(b.ParamWord(word), w))
			})
			caller := signedCaller(t, "call_"+name)
			entry, err := params.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			for _, x := range signedValues {
				dirty := x | 0xa5a5_5a5a_a5a5_5a5a<<w
				if w == 32 && hostBits == 32 {
					dirty = x
				}
				if got := callWide(t, params, uintptr(dirty)); got != sext(x, w) {
					t.Errorf("parameter %+v: f(%#x) = %#x, want %#x", word, dirty, got, sext(x, w))
				}
				if got := callWide(t, caller, entry, x); got != sext(x, w) {
					t.Errorf("parameter %+v: call_%s(f, %#x) = %#x, want %#x", word, name, x, got, sext(x, w))
				}
			}
		}
		for _, kind := range []abi.WordKind{abi.WordSigned, abi.WordUnsigned} {
			for _, w := range []uint8{8, 16, 32} {
				word := abi.Word{Kind: kind, Bits: w}
				name := map[uint8]string{8: "c", 16: "s", 32: "i"}[w]
				if kind == abi.WordSigned {
					name = "s" + name
				} else {
					name = "u" + name
				}
				user := signedCaller(t, "use_"+name)
				for _, promised := range []bool{false, true} {
					results := signedCompile(t, tier, compile.Func{ABI: abi.C, ZeroExtendedNarrow: promised, Stack: signedCStack}, func(b *n.Builder) {
						b.Results(word)
						b.Return(b.CastUnsigned(b.Param(), w))
					})
					entry, err := results.EntryAddress()
					if err != nil {
						t.Fatal(err)
					}
					for _, x := range signedValues {
						if got, want := rawResult(t, results, x), entryResultRegister(arch, kind, w, x, promised); got != want {
							t.Errorf("result %+v promised %v: f(%#x) left %#x, want %#x", word, promised, x, got, want)
						}
						got, err := results.Call(execution.Words(x)...)
						if err != nil {
							t.Fatal(err)
						}
						want := zext(x, w)
						if kind == abi.WordSigned {
							want = nativeWord(sext(x, w))
						}
						if uint64(got) != want {
							t.Errorf("result %+v promised %v: Code.Call f(%#x) = %#x, want %#x", word, promised, x, got, want)
						}
						if promised {
							continue
						}
						// use_ui returns (int)f(x).
						want = zext(x, w)
						if kind == abi.WordSigned || w == 32 {
							want = sext(x, w)
						}
						if got := callWide(t, user, entry, x); got != want {
							t.Errorf("result %+v: use_%s(f, %#x) = %#x, want %#x", word, name, x, got, want)
						}
					}
				}
			}
		}
	})
}
