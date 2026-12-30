//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"errors"
	"math"
	"runtime"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/savedprobe"
	"github.com/nyanjit/nyanjit/foreign"
)

// wrapSignature is the signature of the clobbering stubs: one native word
// in, one out.
var wrapSignature = abi.Signature{Params: []abi.Word{{Bits: hostBits}}, Results: []abi.Word{{Bits: hostBits}}}

// wrapClobbering wraps a stub that returns its argument plus one after
// overwriting register name, which its effect declares, and returns the
// wrapper and its entry address.
func wrapClobbering(t *testing.T, name string, float bool) (foreign.ForeignFunc, uintptr) {
	t.Helper()
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: wrapSignature})
	if err != nil {
		t.Fatal(err)
	}
	if float {
		effect.ClobberedFPRegisters = append(effect.ClobberedFPRegisters, name)
	} else {
		effect.ClobberedRegisters = append(effect.ClobberedRegisters, name)
	}
	fn, err := foreign.New(stubCode(t, clobberingStub(t, name, float)), wrapSignature, &effect)
	if err != nil {
		t.Fatal(err)
	}
	w, code, err := foreign.Wrap(fn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { code.Close() })
	entry, err := code.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return w, entry
}

// clobberingAll returns a stub that overwrites every register of regs and
// returns its first argument plus one: the clobbering stubs' bodies, then
// one stub's tail.
func clobberingAll(t *testing.T, regs []savedprobe.Register) []byte {
	t.Helper()
	tail := map[string]int{"amd64": 5, "386": 8}[runtime.GOARCH]
	if tail == 0 {
		tail = 8
	}
	var code []byte
	for _, reg := range regs {
		stub := clobberingStub(t, reg.Name, reg.Float)
		code = append(code, stub[:len(stub)-tail]...)
	}
	last := clobberingStub(t, regs[0].Name, regs[0].Float)
	return append(code, last[len(last)-tail:]...)
}

// TestForeignWrapPreserves calls, from the assembly C caller that seeds
// every register the C ABI preserves (g recorded), the wrapper of a stub
// that clobbers one of them: every register keeps its value, the reserved
// ones (effectReserved), which generated code may not let a call clobber,
// included.
func TestForeignWrapPreserves(t *testing.T) {
	requireForeign(t)
	var all []savedprobe.Register
	for _, reg := range savedprobe.Registers {
		if !reg.Fixed {
			all = append(all, reg)
		}
	}
	t.Run("all", func(t *testing.T) {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: wrapSignature})
		if err != nil {
			t.Fatal(err)
		}
		for _, reg := range all {
			if reg.Float {
				effect.ClobberedFPRegisters = append(effect.ClobberedFPRegisters, reg.Name)
			} else {
				effect.ClobberedRegisters = append(effect.ClobberedRegisters, reg.Name)
			}
		}
		fn, err := foreign.New(stubCode(t, clobberingAll(t, all)), wrapSignature, &effect)
		if err != nil {
			t.Fatal(err)
		}
		_, code, err := foreign.Wrap(fn)
		if err != nil {
			t.Fatal(err)
		}
		defer code.Close()
		entry, err := code.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		probeWrapper(t, entry)
	})
	for _, reg := range all {
		t.Run(reg.Name, func(t *testing.T) {
			_, entry := wrapClobbering(t, reg.Name, reg.Float)
			probeWrapper(t, entry)
		})
	}
}

// probeWrapper calls entry(5) from the assembly C caller and checks that
// it returns 6 with every register the C ABI preserves intact.
func probeWrapper(t *testing.T, entry uintptr) {
	t.Helper()
	seed := savedprobe.Seeds()
	regs := seed
	done := make(chan uintptr)
	go func() {
		savedGrow(2000)
		done <- savedprobe.Call(entry, 5, &regs)
	}()
	if result, changed := <-done, savedprobe.Changed(&seed, &regs); result != 6 || len(changed) != 0 {
		t.Errorf("result %d, changed %v; want 6, none", result, changed)
	}
}

// wrapCalls are, per target, registers whose clobbering stubs
// TestForeignWrapCallers wraps: every reserved one a callee could
// overwrite, one ordinary preserved register and a preserved FP one.
var wrapCalls = map[string][]struct {
	name  string
	float bool
}{
	"amd64":   {{"RBP", false}, {"R14", false}, {"RBX", false}},
	"386":     {{"EBP", false}, {"EBX", false}},
	"arm64":   {{"X28", false}, {"X29", false}, {"X19", false}, {"V8", true}},
	"riscv64": {{"X8", false}, {"X9", false}, {"X27", false}, {"X18", false}, {"F8", true}},
	"loong64": {{"R22", false}, {"R23", false}, {"R29", false}, {"R30", false}, {"R24", false}, {"F24", true}},
	"ppc64le": {{"R29", false}, {"R30", false}, {"R31", false}, {"R14", false}, {"F14", true}},
}

// TestForeignWrapCallers calls the wrapper of a clobbering stub twice from
// ContextGoManaged and ContextForeign generated code, at both tiers and
// through the SSA pipeline (the managed function through the runtime's
// gateway each time, which needs g intact after the first call), and from
// Go through the wrapper's Code.
func TestForeignWrapCallers(t *testing.T) {
	requireForeign(t)
	managed := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, c := range wrapCalls[runtime.GOARCH] {
		t.Run(c.name, func(t *testing.T) {
			w, entry := wrapClobbering(t, c.name, c.float)
			call := func(b *n.Builder, x n.Value) n.Value {
				if runtime.GOARCH == "386" {
					// foreign.Call describes no 386 signature.
					return b.CallC(b.ConstNative(uint64(entry)), x)
				}
				v, err := foreign.Call(b, w, x)
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			signedTiers(t, func(t *testing.T, tier compile.Tier) {
				for name, f := range map[string]compile.Func{"managed": managed, "foreign": signedForeign} {
					code := signedCompile(t, tier, f, func(b *n.Builder) {
						p := b.ParamBits(hostBits)
						b.Return(call(b, call(b, p)))
					})
					if got, err := code.Call(5); err != nil || got != 7 {
						t.Errorf("%s caller: got %d, %v; want 7", name, got, err)
					}
				}
			})
		})
	}
}

// TestForeignWrapFromGo calls, from Go through its Code, the wrapper of a
// stub that clobbers a reserved register, which the wrapper saves.
func TestForeignWrapFromGo(t *testing.T) {
	requireForeign(t)
	name := wrapCalls[runtime.GOARCH][0].name
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: wrapSignature})
	if err != nil {
		t.Fatal(err)
	}
	effect.ClobberedRegisters = append(effect.ClobberedRegisters, name)
	fn, err := foreign.New(stubCode(t, clobberingStub(t, name, false)), wrapSignature, &effect)
	if err != nil {
		t.Fatal(err)
	}
	_, code, err := foreign.Wrap(fn)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	if got, err := code.Call(41); err != nil || got != 42 {
		t.Errorf("got %d, %v; want 42", got, err)
	}
}

// TestForeignWrapArguments wraps generated C functions of the most integer
// and float parameters a C call takes, and of both mixed, and checks that
// every argument reaches the function through the wrapper (in registers,
// and on 386 in the stack words the trampoline copies) and its integer or
// float result comes back.
func TestForeignWrapArguments(t *testing.T) {
	requireForeign(t)
	native := abi.Word{Bits: hostBits}
	f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}
	count := abi.MaxArguments()
	for _, c := range []struct {
		name  string
		param func(i int) abi.Word
	}{
		{"integers", func(int) abi.Word { return native }},
		{"floats", func(int) abi.Word { return f64 }},
		{"mixed", func(i int) abi.Word {
			if i%2 == 0 {
				return native
			}
			return f64
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			sig := abi.Signature{Params: make([]abi.Word, count)}
			for i := range sig.Params {
				sig.Params[i] = c.param(i)
			}
			allInts := c.name == "integers"
			sig.Results = []abi.Word{f64}
			if allInts {
				sig.Results = []abi.Word{native}
			}
			fnCode := signedCompile(t, compile.TierBaseline, signedForeign, func(b *n.Builder) {
				b.Results(sig.Results[0])
				var acc n.Value
				for i, w := range sig.Params {
					p := b.ParamWord(w)
					var term n.Value
					switch {
					case allInts:
						term = b.Mul(p, b.ConstBits(hostBits, uint64(i*i+3)))
					case w.Kind == abi.WordFloat:
						term = p
						for range i {
							term = b.FAdd(term, p)
						}
					default:
						term = b.FFromUnsigned(b.Mul(p, b.ConstBits(hostBits, uint64(i+2))), 64)
					}
					if i == 0 {
						acc = term
					} else if allInts {
						acc = b.Add(acc, term)
					} else {
						acc = b.FAdd(acc, term)
					}
				}
				b.Return(acc)
			})
			entry, err := fnCode.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			args := make([]any, count)
			for i, w := range sig.Params {
				if w.Kind == abi.WordFloat {
					args[i] = math.Float64bits(float64(i+1) * 1.25)
				} else {
					args[i] = uintptr(1000*i + 7)
				}
			}
			want := callWide(t, fnCode, args...)
			// Without an effect the wrapper jumps to fn; with one that
			// declares a preserved register clobbered it saves it around
			// the call (on 386 copying the argument words).
			effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: sig})
			if err != nil {
				t.Fatal(err)
			}
			effect.ClobberedRegisters = append(effect.ClobberedRegisters, wrapOrdinary[runtime.GOARCH])
			for _, e := range []*abi.CallEffect{nil, &effect} {
				fn, err := foreign.New(entry, sig, e)
				if err != nil {
					t.Fatal(err)
				}
				_, wrapped, err := foreign.Wrap(fn)
				if err != nil {
					t.Fatal(err)
				}
				if got := callWide(t, wrapped, args...); got != want {
					t.Errorf("wrapped call (effect %v): %#x, direct %#x", e != nil, got, want)
				}
				wrapped.Close()
			}
		})
	}
}

// wrapOrdinary is, per target, a preserved register lowering allocates.
var wrapOrdinary = map[string]string{"amd64": "RBX", "386": "EBX", "arm64": "X19", "riscv64": "X18", "loong64": "R24", "ppc64le": "R14"}

// TestForeignWrapRefuses checks that Wrap refuses an fn whose effect
// clobbers a register no wrapper can restore for its callers.
func TestForeignWrapRefuses(t *testing.T) {
	unrestorable := map[string][]string{
		"amd64": {"RSP"}, "386": {"ESP"}, "arm64": {"SP"},
		"riscv64": {"X2", "X3", "X4"}, "loong64": {"R3", "R2"}, "ppc64le": {"R1", "R13", "VRSAVE"},
	}[runtime.GOARCH]
	for _, name := range unrestorable {
		effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: wrapSignature})
		if err != nil {
			t.Fatal(err)
		}
		list := &effect.ClobberedRegisters
		if name == "VRSAVE" {
			list = &effect.ClobberedSpecialRegisters
		}
		*list = append(*list, name)
		fn, err := foreign.New(0x1000, wrapSignature, &effect)
		if err != nil {
			t.Fatal(err)
		}
		if _, code, err := foreign.Wrap(fn); !errors.Is(err, backend.ErrInvalidFunction) || code != nil {
			t.Errorf("%s: Wrap returned %v, %v; want ErrInvalidFunction", name, code, err)
		}
	}
	if _, _, err := foreign.Wrap(foreign.ForeignFunc{}); !errors.Is(err, backend.ErrInvalidFunction) {
		t.Errorf("zero ForeignFunc: %v; want ErrInvalidFunction", err)
	}
}

// TestForeignWrapClose checks the wrapper's lifetime: its Code holds the
// stub until Close, after which its entry is gone, and Close is idempotent.
func TestForeignWrapClose(t *testing.T) {
	requireForeign(t)
	name := wrapCalls[runtime.GOARCH][0].name
	effect, err := abi.PreflightCall(abi.CallSpec{Architecture: runtime.GOARCH, Kind: abi.FunctionCall, ABI: abi.C, Signature: wrapSignature})
	if err != nil {
		t.Fatal(err)
	}
	effect.ClobberedRegisters = append(effect.ClobberedRegisters, name)
	fn, err := foreign.New(stubCode(t, clobberingStub(t, name, false)), wrapSignature, &effect)
	if err != nil {
		t.Fatal(err)
	}
	var codes []*execution.Code
	for i := range 3 {
		_, code, err := foreign.Wrap(fn)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := code.Call(uintptr(i)); err != nil || got != uintptr(i+1) {
			t.Errorf("wrapper %d: got %d, %v", i, got, err)
		}
		codes = append(codes, code)
	}
	entries := map[uintptr]bool{}
	for _, code := range codes {
		entry, err := code.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		entries[entry] = true
	}
	if len(entries) != len(codes) {
		t.Errorf("wrappers share entries: %v", entries)
	}
	for _, code := range codes {
		if err := code.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := code.EntryAddress(); !errors.Is(err, execution.ErrClosed) {
			t.Errorf("EntryAddress after Close: %v; want ErrClosed", err)
		}
		if err := code.Close(); err != nil {
			t.Errorf("second Close: %v", err)
		}
	}
}
