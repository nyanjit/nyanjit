//go:build !nyanjit_no_goregister && linux && arm64 && go1.26 && !go1.28 && !nyanjit_no_split_prologue

package compile_test

import (
	"reflect"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
)

// The frame-pointer chain stays intact through generated frames that the
// split prologue itself grew the stack for: a recursion through a group
// whose 1 KiB frames outgrow a fresh goroutine's stack many times, with the
// growing callee checking the chain at the bottom.
func TestSecurityFramePointerChainAfterSplitGrowth(t *testing.T) {
	leaf := uint64(reflect.ValueOf(securityFPGrowingCallee).Pointer())
	for _, p := range splitPipelines {
		t.Run(p.name, func(t *testing.T) {
			template := splitTemplate(t, p.tier, p.ssa, managedGo(1<<16), recursive(128, "self", true))
			codes, err := execution.BindGroup([]execution.Member{{Name: "self", Template: template}}, execution.Symbols{"leaf": leaf})
			if err != nil {
				t.Fatal(err)
			}
			fn := recursionFunc(t, codes[0])
			securityFPStaleLinks = 0
			for _, d := range []uint64{1, 10, 100, 1000} {
				onFreshGoroutine(func() { fn(d) })
			}
			if securityFPStaleLinks != 0 {
				t.Fatalf("%d calls left a stale frame pointer", securityFPStaleLinks)
			}
		})
	}
}
