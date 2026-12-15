//go:build linux && (arm64 || amd64 || loong64 || ppc64le)

package compile_test

import (
	"slices"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// TestBaselineVectorVarRun runs each shape of vectorVarBuild, with a callee
// that overwrites every caller-saved vector register, at both tiers,
// against the same program with VectorsOff.
func TestBaselineVectorVarRun(t *testing.T) {
	requireForeign(t)
	clobber := vectorClobberer(t)
	defer clobber.Close()
	callback, err := clobber.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	for _, shape := range []string{"", "yield", "latch", "inner", "home", "many"} {
		b := n.NewBuilder()
		vectorVarBuild(callback, shape)(b)
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, count := range []uintptr{0, 63, 200} {
				var got [2][]byte
				for k, spec := range []compile.TargetSpec{{Tier: tier, Vectors: compile.VectorsOff()}, {Tier: tier}} {
					buf := make([]uint32, 4*200)
					for i := range buf {
						buf[i] = uint32(i)*0x9e3779b9 + 7
					}
					code, err := n.Compile(p, spec, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}})
					if err != nil {
						t.Fatal(err)
					}
					if _, err := code.Call(execution.Words(uintptr(unsafe.Pointer(&buf[0])), count)...); err != nil {
						t.Fatal(err)
					}
					code.Close()
					got[k] = unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), 4*len(buf))
				}
				if !slices.Equal(got[0], got[1]) {
					t.Errorf("%q %v count %d: results differ from VectorsOff", shape, tier, count)
				}
			}
		}
	}
}
