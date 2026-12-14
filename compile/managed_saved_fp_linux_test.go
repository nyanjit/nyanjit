//go:build nyanjit_no_split_prologue && !nyanjit_no_goregister && linux && (arm64 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"reflect"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/savedprobe"
)

// TestManagedCEntrySavedFP checks the C entry saves around a Go call
// without an explicit call effect. Use the no-split build because even
// with a pre-grown stack a preemption request can take the split slow
// path. That path may clobber registers before the entry saves them.
func TestManagedCEntrySavedFP(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	stub := reflect.ValueOf(savedprobe.ClobberFP).Pointer()
	signedTiers(t, func(t *testing.T, tier compile.Tier) {
		code := signedCompile(t, tier, f, func(b *n.Builder) {
			arg := b.ParamNative()
			b.Return(b.CallGo(b.ConstNative(uint64(stub)), arg))
		})
		entry, err := code.EntryAddress()
		if err != nil {
			t.Fatal(err)
		}
		probeWrapper(t, entry)
	})
}
