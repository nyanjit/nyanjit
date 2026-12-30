//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"encoding/binary"
	"fmt"
	"math/rand"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestFaultInjectFrameAddresses keeps frame-chosen addresses out of the
// injected handlers' hashes. The interpreter's stack areas are host buffers,
// so a handler that hashed a stack area's address, a value derived from one
// or a Var holding one returned a number the native frame cannot reproduce
// (shape 21's StackData slot, SCENARIO_FAULT_SEEDS 20, 21, 26, 42, ...).
// The program reduces shape 21 to the slot, its upper half's address in a
// root Var and the data loaded back, which the handlers may still hash.
func TestFaultInjectFrameAddresses(t *testing.T) {
	requireForeign(t)
	h := faulthandler.Install(t)
	defer h.Report(t)
	mem, page, guard := faulthandler.Pages(t)
	reset := func() {
		for k := 0; k < 4096; k += 8 {
			binary.LittleEndian.PutUint64(mem[k:], uint64(k)*0x0101010101010101^0x5a5a5a5a5a5a5a5a)
		}
	}
	b := n.NewBuilder()
	x, y := b.ParamBits(32), b.ParamBits(32)
	slot := n.StackData[struct{ Lo, Hi uint32 }](b)
	addr := slot.Addr()
	upper := b.Var(b.Add(addr, b.ConstNative(4)))
	b.Store32(b.Get(upper), x)
	b.Store32(addr, y)
	lo := b.Load32(addr)
	b.Return(b.Xor(lo, b.Load32(b.Get(upper))))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	failed, faulted := 0, 0
	for seed := range int64(32) {
		rng := rand.New(rand.NewSource(seed))
		q, sites, ok := injectFaults(p, rng, 1+rng.Intn(2), uint64(page), uint64(guard))
		if !ok {
			continue
		}
		sealed, err := ir.SealOwned(q)
		if err != nil {
			t.Fatalf("seed%d: the injected program is invalid: %v", seed, err)
		}
		in := []uint64{uint64(rng.Uint32()), uint64(rng.Uint32())}
		reset()
		want, err := irinterp.Run(sealed, in, &irinterp.Options{MaxSteps: 10000, Fault: func(address uint64, bytes int, write bool) (uint64, bool) {
			if faultFaults(address, bytes, uint64(guard)) {
				return max(address, uint64(guard)), true
			}
			return 0, false
		}})
		if err != nil {
			t.Fatalf("seed%d interpreter: %v", seed, err)
		}
		bad := false
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(target, sealed, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
			if err != nil {
				t.Fatalf("seed%d tier%d Lower: %v", seed, tier, err)
			}
			table, err := u.FaultTable()
			if err != nil || len(table.Entries) != len(sites) {
				t.Fatalf("seed%d tier%d: %d fault entries for %d accesses (%v)", seed, tier, len(table.Entries), len(sites), err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := code.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			remove := h.Add(t, table, entry)
			reset()
			before := h.Resumes()
			glo, ghi, err := code.CallPair(execution.Words(uint32(in[0]), uint32(in[1]))...)
			resumed := h.Resumes() - before
			remove()
			code.Close()
			if err != nil {
				t.Fatalf("seed%d tier%d call: %v", seed, tier, err)
			}
			if resumed != 0 {
				faulted++
				h.Note(t, faulthandler.Guard, fmt.Sprintf("seed%d tier%d", seed, tier))
			}
			if !scenarioResultMatches(want, glo, ghi) {
				t.Errorf("seed%d tier%d: got %x:%x want %v (resumed %d)", seed, tier, ghi, glo, want, resumed)
				bad = true
			}
		}
		if bad {
			failed++
		}
	}
	if failed != 0 {
		t.Errorf("%d of 32 seeds disagree with the interpreter", failed)
	}
	if faulted == 0 {
		t.Error("no run faulted")
	}
}
