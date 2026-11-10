//go:build linux && ppc64le

package compile_test

import (
	"math/bits"
	"math/rand"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/compile"
)

func TestPPC64ReverseExecutesBothTiers(t *testing.T) {
	host, err := ppc64.HostCPU()
	if err != nil {
		t.Fatal(err)
	}
	for _, cpu := range []abi.PPC64CPU{abi.PPC64Power8, abi.PPC64Power9, abi.PPC64Power10} {
		if cpu > host {
			continue
		}
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
				for _, w := range []uint8{16, 32, 64} {
					for _, keepSource := range []bool{false, true} {
						target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ppc64le", Tier: tier, CPU: abi.CPUProfile{Level: cpu.String()}})
						if err != nil {
							t.Fatal(err)
						}
						unit, err := compile.Lower(target, ppcReverseInput(t, w, keepSource), compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: stack}})
						if err != nil {
							t.Fatal(err)
						}
						template, err := unit.Template()
						if err != nil {
							t.Fatal(err)
						}
						bytes, err := template.Bytes(nil)
						if err != nil || len(bytes) != unit.Report().CodeBytes() {
							t.Fatalf("size disagreement: %d, %v", len(bytes), err)
						}
						code, err := template.Bind(nil)
						if err != nil {
							t.Fatal(err)
						}
						random := rand.New(rand.NewSource(5))
						for i := 0; i < 256; i++ {
							x := random.Uint64()
							if i < 2 {
								x = uint64(0) - uint64(i)
							}
							want := bits.ReverseBytes64(x)
							if w == 16 {
								want = uint64(bits.ReverseBytes16(uint16(x)))
							}
							if w == 32 {
								want = uint64(bits.ReverseBytes32(uint32(x)))
							}
							if keepSource {
								want ^= x & (^uint64(0) >> (64 - w))
							}
							got, err := code.Call(uintptr(x))
							if err != nil || uint64(got) != want {
								t.Fatalf("CPU %s tier %d stack %d width %d keep %v input %#x: %#x, %v; want %#x", cpu, tier, stack, w, keepSource, x, got, err, want)
							}
						}
						if err := code.Close(); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
		}
	}
}
