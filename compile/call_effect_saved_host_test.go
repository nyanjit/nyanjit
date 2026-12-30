//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"runtime"
	"slices"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/savedprobe"
)

// clobberingStub returns, for the current target, a C function that
// overwrites register name and returns its first argument plus one.
func clobberingStub(t *testing.T, name string, float bool) []byte {
	t.Helper()
	// The register number, for the fixed-width encodings.
	number := uint32(0)
	for _, c := range name {
		if c >= '0' && c <= '9' {
			number = 10*number + uint32(c-'0')
		}
	}
	switch runtime.GOARCH {
	case "arm64":
		tail := []uint32{0x91000400, 0xd65f03c0} // add x0, x0, #1; ret
		if float {
			// movz x9, #0x5a5a; fmov dN, x9
			return le32(append([]uint32{0xd28b4b49, 0x9e670120 | number}, tail...)...)
		}
		return le32(append([]uint32{0xd28b4b40 | number}, tail...)...) // movz xN, #0x5a5a
	case "amd64":
		mov := map[string][]byte{"RBX": {0xbb}, "RBP": {0xbd}, "R12": {0x41, 0xbc}, "R13": {0x41, 0xbd}, "R14": {0x41, 0xbe}, "R15": {0x41, 0xbf}}[name]
		// mov r32, 0x5a5a5a5a; lea rax, [rdi+1]; ret
		return append(append(mov, 0x5a, 0x5a, 0x5a, 0x5a), 0x48, 0x8d, 0x47, 0x01, 0xc3)
	case "386":
		mov := map[string]byte{"EBX": 0xbb, "ESI": 0xbe, "EDI": 0xbf, "EBP": 0xbd}[name]
		// mov r32, 0x5a5a5a5a; mov eax, [esp+4]; add eax, 1; ret
		return []byte{mov, 0x5a, 0x5a, 0x5a, 0x5a, 0x8b, 0x44, 0x24, 0x04, 0x83, 0xc0, 0x01, 0xc3}
	case "riscv64":
		tail := []uint32{0x00150513, 0x00008067} // addi a0, a0, 1; ret
		if float {
			// lui x5, 0x5a5a5; fmv.d.x fN, x5
			return le32(append([]uint32{0x5a5a52b7, 0xf2028053 | number<<7}, tail...)...)
		}
		return le32(append([]uint32{0x5a5a5037 | number<<7}, tail...)...) // lui xN, 0x5a5a5
	case "loong64":
		tail := []uint32{0x02c00484, 0x4c000020} // addi.d a0, a0, 1; jirl zero, ra, 0
		if float {
			// lu12i.w r12, 0x5a5a5; movgr2fr.d fN, r12
			return le32(append([]uint32{0x14b4b4ac, 0x0114a980 | number}, tail...)...)
		}
		return le32(append([]uint32{0x14b4b4a0 | number}, tail...)...) // lu12i.w rN, 0x5a5a5
	case "ppc64le":
		tail := []uint32{0x38630001, 0x4e800020} // addi r3, r3, 1; blr
		if float {
			// lis r12, 0x5a5a; mtvsrd fN, r12
			return le32(append([]uint32{0x3d805a5a, 0x7c0c0166 | number<<21}, tail...)...)
		}
		return le32(append([]uint32{0x3c005a5a | number<<21}, tail...)...) // lis rN, 0x5a5a
	}
	t.Fatalf("no clobbering stub for %s", runtime.GOARCH)
	return nil
}

// TestCallEffectSavedRegisters calls, from an assembly C caller that seeds
// every register the C ABI preserves, a C entry whose CallWithEffect callee
// overwrites one of them, which its effect declares: the entry must restore
// it for its caller, at both tiers and through the SSA pipeline, for every
// preserved general and floating-point register an effect may clobber
// (effectReserved lists those it may not, which Lower refuses). The SSA
// pipeline once saved only registers of its allocation banks, so it left
// loong64's R23 (the workspace register, now refused) unsaved, and no
// floating-point register an effect clobbered.
func TestCallEffectSavedRegisters(t *testing.T) {
	requireForeign(t)
	arch := runtime.GOARCH
	signature := abi.Signature{Params: []abi.Word{{Bits: abi.NativeWidth}}, Results: []abi.Word{{Bits: abi.NativeWidth}}}
	base, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: abi.C, Signature: signature})
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range savedprobe.Registers {
		if reg.Fixed || slices.Contains(effectReserved[arch], reg.Name) {
			continue
		}
		stub := stubCode(t, clobberingStub(t, reg.Name, reg.Float))
		effect := base.Clone()
		if reg.Float {
			effect.ClobberedFPRegisters = append(effect.ClobberedFPRegisters, reg.Name)
		} else {
			effect.ClobberedRegisters = append(effect.ClobberedRegisters, reg.Name)
		}
		t.Run(reg.Name, func(t *testing.T) {
			signedTiers(t, func(t *testing.T, tier compile.Tier) {
				code := signedCompile(t, tier, signedForeign, func(b *n.Builder) {
					p := b.ParamNative()
					b.Return(b.Add(b.CallWithEffect(b.ConstNative(uint64(stub)), effect, p)[0], b.ConstNative(10)))
				})
				entry, err := code.EntryAddress()
				if err != nil {
					t.Fatal(err)
				}
				seed := savedprobe.Seeds()
				regs := seed
				done := make(chan uintptr)
				go func() {
					// The caller runs on the goroutine stack: grow it
					// past the entry's frame first.
					savedGrow(2000)
					done <- savedprobe.Call(entry, 5, &regs)
				}()
				result := <-done
				if changed := savedprobe.Changed(&seed, &regs); result != 16 || len(changed) != 0 {
					t.Errorf("result %d, changed %v; want 16, none", result, changed)
				}
			})
		})
	}
}

//go:noinline
func savedGrow(depth int) int {
	var pad [64]byte
	pad[depth&63] = byte(depth)
	if depth == 0 {
		return int(pad[0])
	}
	return savedGrow(depth-1) + int(pad[depth&63])
}
