//go:build nyanjit_alloc_check && linux

package compile_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irconform"
)

func TestAllocationCheckerLoongSyscalls(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "loong64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, sample := range irconform.Cases() {
			if !strings.HasPrefix(sample.Name, "syscall/") {
				continue
			}
			t.Run(sample.Name+"/"+fmt.Sprint(tier), func(t *testing.T) {
				p, err := sample.Build()
				if err != nil {
					t.Fatal(err)
				}
				_, err = compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
