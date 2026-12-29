package integration

import (
	"fmt"
	"github.com/nyanjit/nyanjit"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestFaultAccessNarrowStreams lowers, on every target at both tiers,
// sealed and as a Stream, a function whose vector operation sends it
// through vector legalization and whose faulting access is an unaligned
// narrow load or store, which the legalizer's fallback splits into bytes on
// riscv64, loong64 and ppc64le: the access stays whole for the baseline
// engine, which lowers it inside its fault range.
func TestFaultAccessNarrowStreams(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal}
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, stream := range []bool{false, true} {
				for _, store := range []bool{false, true} {
					name := fmt.Sprintf("%s/%v/stream=%v/store=%v", arch, tier, stream, store)
					b := nyanjit.NewBuilder()
					if stream {
						b = nyanjit.NewBuilderFor(target, f)
					}
					addr, x := b.ParamNative(), b.Param()
					lane := b.ExtractLane(b.Splat(ir.Vec(2, 64), x), 1)
					h := b.NewLabel()
					if store {
						b.Store16(addr, b.CastUnsigned(lane, 16))
						b.OnFault(h)
						b.Return(lane)
					} else {
						v := b.Load32(addr)
						b.OnFault(h)
						b.Return(b.Add(b.CastUnsigned(v, 64), lane))
					}
					b.Bind(h)
					b.Return(x)
					var u *compile.Unit
					if stream {
						u, err = b.Lower()
					} else if p, ferr := b.Finish(); ferr != nil {
						err = ferr
					} else {
						u, err = compile.Lower(target, p, f)
					}
					if err != nil {
						t.Errorf("%s: %v", name, err)
						continue
					}
					if table, err := u.FaultTable(); err != nil || len(table.Entries) != 1 {
						t.Errorf("%s: fault table %+v, %v", name, table, err)
					}
				}
			}
		}
	}
}
