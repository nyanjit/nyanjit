//go:build linux && (arm64 || amd64)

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

// TestBaselineVectorPinRun runs wao's float loop with its constants pinned,
// in each shape of vectorPinBuild, with a callee that overwrites every
// caller-saved vector register, against the same program with VectorsOff.
func TestBaselineVectorPinRun(t *testing.T) {
	requireForeign(t)
	clobber := vectorClobberer(t)
	defer clobber.Close()
	callback, err := clobber.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	for _, shape := range []string{"", "yield", "hot", "first", "before", "fork", "branch", "split"} {
		b := n.NewBuilder()
		vectorPinBuild(callback, shape)(b)
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		for _, count := range []uintptr{200, 201} {
			var got [2][]byte
			for k, spec := range []compile.TargetSpec{{Tier: compile.TierBaseline, Vectors: compile.VectorsOff()}, {Tier: compile.TierBaseline}} {
				buf := make([]float32, 4*201)
				for i := range buf {
					buf[i] = float32(i%37) * 0.25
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
				t.Errorf("%q count %d: results differ from VectorsOff", shape, count)
			}
		}
	}
}
