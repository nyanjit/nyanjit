//go:build linux && (amd64 || arm64)

package compile_test

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"regexp"
	"runtime"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/cpuprofile"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
)

// TestCarrylessMulRun runs carrylessProgram at both tiers, sealed and
// through a Stream, for every selector pair, shape, flag and a width of
// one, two and three chunks, and compares the products with irinterp's.
// With the host's pmull or pclmulqdq each chunk's product must be one
// native instruction.
func TestCarrylessMulRun(t *testing.T) {
	extension, multiply := "pclmulqdq", regexp.MustCompile(`(?m)  pclmulqdq `)
	if runtime.GOARCH == "arm64" {
		extension, multiply = "pmull", regexp.MustCompile(`(?m)  pmull2? `)
	}
	// The allocation checker scalarizes the baseline engine's vectors.
	native := cpuprofile.Host().Has(extension) && !compile.AllocationCheckEnabled
	m, address := simdMemory(t)
	random := rand.New(rand.NewPCG(7, 13))
	special := []uint64{0, ^uint64(0), 1 << 63, 1, 0x8000000000000001, 0x5555555555555555}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, sealed := range []bool{true, false} {
			for _, lanes := range []uint16{2, 4, 6} {
				for selector := uint16(0); selector < 4; selector++ {
					for shape, products := range []int{1, 1, 3, 71} {
						name := fmt.Sprintf("tier %v, sealed %v, %d lanes, selector %02b, shape %d", tier, sealed, lanes, selector, shape)
						b := n.NewBuilder()
						carrylessProgram(b, lanes, selector, shape)
						p, err := b.Finish()
						if err != nil {
							t.Fatal(err)
						}
						u, err := carrylessUnit(target, lanes, selector, shape, sealed)
						if err != nil {
							t.Fatal(name, err)
						}
						l, err := u.Listing()
						if err != nil {
							t.Fatal(err)
						}
						if got := len(multiply.FindAllString(l, -1)); native && !carrylessExpands(tier, shape) && got != products*int(lanes)/2 {
							t.Errorf("%s: %d native products, want %d", name, got, products*int(lanes)/2)
						}
						template, err := u.Template()
						if err != nil {
							t.Fatal(name, err)
						}
						code, err := template.Bind(nil)
						if err != nil {
							t.Fatal(name, err)
						}
						for sample := range 8 {
							for k := range int(lanes) {
								a, c := random.Uint64(), random.Uint64()
								if sample < 4 {
									a, c = special[(sample+k)%len(special)], special[(2*sample+3*k+1)%len(special)]
								}
								writeSIMDLane(m[k*8:], 64, a)
								writeSIMDLane(m[64+k*8:], 64, c)
							}
							for flag := range uint64(2) {
								if shape != 2 && flag != 0 {
									continue
								}
								for k := 128; k < 256; k++ {
									m[k] = 0xa5
								}
								inputs := bytes.Clone(m[:128])
								args := []uint64{uint64(address), uint64(address + 64), uint64(address + 128), flag}
								if _, err := irinterp.Run(p, args, nil); err != nil {
									t.Fatal(name, err)
								}
								want := bytes.Clone(m[128:256])
								stored := 8 * int(lanes)
								if shape == 3 {
									stored *= 2
								}
								if bytes.Equal(want[:stored], bytes.Repeat([]byte{0xa5}, stored)) || !bytes.Equal(want[stored:], bytes.Repeat([]byte{0xa5}, 128-stored)) {
									t.Fatalf("%s: irinterp stored %x", name, want)
								}
								for k := 128; k < 256; k++ {
									m[k] = 0xa5
								}
								if _, err := code.Call(uintptr(args[0]), uintptr(args[1]), uintptr(args[2]), uintptr(flag)); err != nil {
									t.Fatal(name, err)
								}
								if !bytes.Equal(m[:128], inputs) {
									t.Errorf("%s, sample %d, flag %d: modified an input", name, sample, flag)
								}
								if got := m[128:256]; !bytes.Equal(got, want) {
									t.Errorf("%s, sample %d, flag %d:\ngot  %x\nwant %x", name, sample, flag, got[:stored], want[:stored])
								}
							}
						}
						code.Close()
					}
				}
			}
		}
	}
}
