//go:build linux && (arm64 || amd64 || loong64 || ppc64le)

package compile_test

import (
	"runtime"
	"slices"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselineVectorLaneLoadRun runs each shape of vectorLaneLoadBuild,
// with a callee that overwrites every caller-saved vector register (on
// arm64 also the upper halves of V8-V15), at both tiers, against the same
// program with VectorsOff.
func TestBaselineVectorLaneLoadRun(t *testing.T) {
	requireForeign(t)
	clobber := vectorClobberer(t)
	defer clobber.Close()
	callback, err := clobber.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOARCH == "arm64" {
		callback = upperHalfClobberer(t)
	}
	for _, c := range laneLoadShapes {
		p := vectorLaneLoadProgram(t, callback, c.shape)
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			var got [2][]byte
			for k, spec := range []compile.TargetSpec{{Tier: tier, Vectors: compile.VectorsOff()}, {Tier: tier}} {
				src := onHeap(make([]uint32, 64))
				for i := range src {
					src[i] = uint32(i)*0x9e3779b9 + 0x01800000
				}
				dst := onHeap(make([]uint32, 32))
				for i := range dst {
					dst[i] = uint32(i) * 0x01010101
				}
				code, err := n.Compile(p, spec, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := code.Call(execution.Words(uintptr(unsafe.Pointer(&src[0])), uintptr(unsafe.Pointer(&dst[0])), 40)...); err != nil {
					t.Fatal(err)
				}
				code.Close()
				got[k] = slices.Clone(unsafe.Slice((*byte)(unsafe.Pointer(&dst[0])), 4*len(dst)))
			}
			if !slices.Equal(got[0], got[1]) {
				t.Errorf("%q %v: results differ from VectorsOff\n%x\n%x", c.shape, tier, got[0], got[1])
			}
		}
	}
}

// upperHalfClobberer returns raw arm64 code that fills every caller-saved V
// register with its argument, and the upper halves of the callee-saved
// V8-V15 too, which C allows, and returns.
func upperHalfClobberer(t *testing.T) uintptr {
	t.Helper()
	var words []uint32
	for r := uint32(0); r < 32; r++ {
		if r < 8 || r >= 16 {
			words = append(words, 0x4E080C00|r) // DUP Vr.2D, X0
		} else {
			words = append(words, 0x4E181C00|r) // INS Vr.D[1], X0
		}
	}
	words = append(words, 0xD65F03C0) // RET
	code := make([]byte, 0, 4*len(words))
	for _, w := range words {
		code = append(code, byte(w), byte(w>>8), byte(w>>16), byte(w>>24))
	}
	c, err := execution.NewCode(code, execution.CodeOptions{ABI: abi.C, Signature: wordsSignature(1, 64)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	address, err := c.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	return address
}

// TestBaselineVectorIndexedRun runs vectorIndexedBuild at both tiers
// against the same program with VectorsOff.
func TestBaselineVectorIndexedRun(t *testing.T) {
	requireForeign(t)
	b := n.NewBuilder()
	vectorIndexedBuild(b)
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		var got [2][]byte
		for k, spec := range []compile.TargetSpec{{Tier: tier, Vectors: compile.VectorsOff()}, {Tier: tier}} {
			src := onHeap(make([]uint32, 4*20))
			for i := range src {
				src[i] = uint32(i)*0x9e3779b9 + 3
			}
			dst := onHeap(make([]uint32, 4*40))
			for i := range dst {
				dst[i] = uint32(i) * 0x01010101
			}
			code, err := n.Compile(p, spec, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := code.Call(execution.Words(uintptr(unsafe.Pointer(&src[0])), uintptr(unsafe.Pointer(&dst[0])), 19)...); err != nil {
				t.Fatal(err)
			}
			code.Close()
			got[k] = slices.Clone(unsafe.Slice((*byte)(unsafe.Pointer(&dst[0])), 4*len(dst)))
		}
		if !slices.Equal(got[0], got[1]) {
			t.Errorf("%v: results differ from VectorsOff", tier)
		}
	}
}
