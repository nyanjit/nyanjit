//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"encoding/binary"
	"math"
	"runtime"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// clobberWords are the words TestCallEffectClobbersRun loads, on the heap.
var clobberWords = &[5]uint32{11, 22, 33, 44, 55}

// stubCode maps machine code as a C function and returns its address.
func stubCode(t *testing.T, code []byte) uintptr {
	t.Helper()
	c, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	entry, err := c.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

// le32 encodes fixed-width instructions little-endian.
func le32(words ...uint32) []byte {
	b := make([]byte, 0, 4*len(words))
	for _, w := range words {
		b = binary.LittleEndian.AppendUint32(b, w)
	}
	return b
}

// clobberingIncrement is, per target, a C function that returns its first
// argument plus one after overwriting callee-saved registers, which it
// names.
var clobberingIncrement = map[string]struct {
	registers []string
	code      []byte
}{
	// mov ebx, 0x5a5a5a5a; mov esi, 0x5a5a5a5a; mov edi, 0x5a5a5a5a;
	// mov eax, [esp+4]; add eax, 1; ret
	"386": {[]string{"EBX", "ESI", "EDI"}, []byte{0xbb, 0x5a, 0x5a, 0x5a, 0x5a, 0xbe, 0x5a, 0x5a, 0x5a, 0x5a, 0xbf, 0x5a, 0x5a, 0x5a, 0x5a,
		0x8b, 0x44, 0x24, 0x04, 0x83, 0xc0, 0x01, 0xc3}},
	// mov ebx, 0x5a5a5a5a; lea rax, [rdi+1]; ret
	"amd64": {[]string{"RBX"}, []byte{0xbb, 0x5a, 0x5a, 0x5a, 0x5a, 0x48, 0x8d, 0x47, 0x01, 0xc3}},
	// movz x19, #0x5a5a; add x0, x0, #1; ret
	"arm64": {[]string{"X19"}, le32(0xd28b4b53, 0x91000400, 0xd65f03c0)},
	// lui x18, 0x5a5a5; addi a0, a0, 1; ret
	"riscv64": {[]string{"X18"}, le32(0x5a5a5937, 0x00150513, 0x00008067)},
	// lu12i.w r24, 0x5a5a5; addi.d a0, a0, 1; jirl zero, ra, 0 (R23, the
	// workspace register, is one an effect may not clobber)
	"loong64": {[]string{"R24"}, le32(0x14b4b4b8, 0x02c00484, 0x4c000020)},
	// lis r14, 0x5a5a; addi r3, r3, 1; blr
	"ppc64le": {[]string{"R14"}, le32(0x3dc05a5a, 0x38630001, 0x4e800020)},
}

// TestCallEffectClobbersRun runs calls whose CallEffect is PreflightCall's
// with one callee-saved register added to its clobbers, at both tiers and
// through the SSA pipeline: the callee overwrites that register, so the
// values live across the call must leave it and the entry must restore it.
// The 386 baseline tier used to refuse every CallEffect. On 386 a second
// call takes a binary64 result in x87 ST0.
func TestCallEffectClobbersRun(t *testing.T) {
	requireForeign(t)
	arch := runtime.GOARCH
	stub := clobberingIncrement[arch]
	inc := stubCode(t, stub.code)
	intSig := abi.Signature{Params: []abi.Word{{Bits: abi.NativeWidth}}, Results: []abi.Word{{Bits: abi.NativeWidth}}}
	intEffect, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: intSig})
	if err != nil {
		t.Fatal(err)
	}
	intEffect.ClobberedRegisters = append(intEffect.ClobberedRegisters, stub.registers...)
	var identity uintptr
	var floatEffect abi.CallEffect
	if arch == "386" {
		// fld qword [esp+4]; ret
		identity = stubCode(t, []byte{0xdd, 0x44, 0x24, 0x04, 0xc3})
		floatSig := abi.Signature{Params: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}, Results: []abi.Word{{Kind: abi.WordFloat, Bits: 64}}}
		if floatEffect, err = abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: floatSig}); err != nil {
			t.Fatal(err)
		}
	}
	signedTiers(t, func(t *testing.T, tier compile.Tier) {
		code := signedCompile(t, tier, signedForeign, func(b *n.Builder) {
			var live []n.Value
			for i := range 6 {
				p := b.ParamNative()
				live = append(live, b.Add(b.Mul(p, b.ConstNative(3)), b.ConstNative(uint64(i))))
			}
			r := b.CallWithEffect(b.ConstNative(uint64(inc)), intEffect, live[0])[0]
			for _, v := range live {
				r = b.Add(r, v)
			}
			b.Return(r)
		})
		got, err := code.Call(execution.Words(1, 2, 3, 4, 5, 6)...)
		code.Close()
		if want := uintptr((3 + 0) + 1 + (3 + 0) + (6 + 1) + (9 + 2) + (12 + 3) + (15 + 4) + (18 + 5)); err != nil || got != want {
			t.Errorf("register-clobbering call: got %d, %v, want %d", got, err, want)
		}
		// Loaded values, which the call might change, stay in registers
		// across it rather than being recomputed after it.
		code = signedCompile(t, tier, signedForeign, func(b *n.Builder) {
			p := b.ParamNative()
			var live []n.Value
			for i := range 5 {
				at := b.Add(p, b.ConstNative(uint64(4*i)))
				live = append(live, b.CastNative(b.Load32(at)))
			}
			r := b.CallWithEffect(b.ConstNative(uint64(inc)), intEffect, live[0])[0]
			for _, v := range live {
				r = b.Add(r, v)
			}
			b.Return(r)
		})
		got, err = code.Call(execution.Words(&clobberWords[0])...)
		code.Close()
		if want := uintptr(11 + 1 + 11 + 22 + 33 + 44 + 55); err != nil || got != want {
			t.Errorf("register-clobbering call with loaded values: got %d, %v, want %d", got, err, want)
		}
		if arch != "386" {
			return
		}
		code = signedCompile(t, tier, signedForeign, func(b *n.Builder) {
			x := b.ParamBits(64)
			b.Return(b.CallWithEffect(b.ConstNative(uint64(identity)), floatEffect, x)[0])
		})
		defer code.Close()
		for _, f := range []float64{0, 1.5, -3.25e100, math.Inf(-1)} {
			lo, hi, err := code.CallPair(execution.Words(math.Float64bits(f))...)
			if got := execution.Wide(lo, hi); err != nil || got != math.Float64bits(f) {
				t.Errorf("x87 result of %v: got %#x, %v", f, got, err)
			}
		}
	})
}
