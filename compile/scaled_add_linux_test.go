//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"fmt"
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

// Every form and kind but "call" runs at both tiers against scaledAddModel:
// the folded forms, and those another reader keeps. Hardened, too, where
// the target hardens control flow (hardensControl).
func TestScaledAddRun(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("64-bit words only")
	}
	inputs := [][3]uint64{{0, 0, 0}, {1, 2, 3}, {3, 0, 7}, {0xffffffff, 0xffffffff, 1}, {0x8000000000000000, 3, 0x7fffffffffffffff}, {0x123456789abcdef0, 0xfedcba9876543210, 0x0f0f0f0f0f0f0f0f}}
	for _, form := range scaledAddForms {
		for _, kind := range append([]string{""}, scaledAddKinds...) {
			if kind == "call" || kind == "edge" && form != "mul" && form != "shift2" {
				continue
			}
			t.Run(fmt.Sprintf("%s/%s", form, kind), func(t *testing.T) {
				p := scaledAddBuilt(t, form, kind)
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					for _, harden := range []bool{false, true} {
						if harden && !hardensControl() {
							continue
						}
						f := scaledAddFn
						f.Harden = harden
						code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
						if err != nil {
							t.Fatal(err)
						}
						for _, in := range inputs {
							var cell uint64
							words := execution.Words(in[0], in[1], in[2])
							if kind == "result" {
								words = execution.Words(in[0], in[1], in[2], uint64(uintptr(unsafe.Pointer(&cell))))
							}
							got, _, err := code.CallPair(words...)
							runtime.KeepAlive(&cell)
							want, stored := scaledAddModel(form, kind, in[0], in[1], in[2])
							if err != nil || uint64(got) != want || cell != stored {
								t.Fatalf("tier %v harden %v %#x: got %#x, %#x (%v), want %#x, %#x", tier, harden, in, got, cell, err, want, stored)
							}
						}
						code.Close()
					}
				}
			})
		}
	}
}
