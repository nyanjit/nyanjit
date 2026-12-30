//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestScenarioFaults injects guarded accesses (fault_inject_test.go) into
// the scenario programs and runs them natively, faulting through the test
// signal handler, against the interpreter, whose Options.Fault faults the
// accesses that touch the guard page. SCENARIO_FAULT_SEEDS (default 0:6)
// and SCENARIO_FAULT_VARIANTS (default 3) size it.
func TestScenarioFaults(t *testing.T) {
	requireForeign(t)

	h := faulthandler.Install(t)
	defer h.Report(t)
	mem, page, guard := faulthandler.Pages(t)
	reset := func() {
		for k := 0; k < 4096; k += 8 {
			binary.LittleEndian.PutUint64(mem[k:], uint64(k)*0x0101010101010101^0x5a5a5a5a5a5a5a5a)
		}
	}
	from, to := scenarioSeedRange("SCENARIO_FAULT_SEEDS", 0, 6)
	variants := 3
	if text := os.Getenv("SCENARIO_FAULT_VARIANTS"); text != "" {
		var err error
		if variants, err = strconv.Atoi(text); err != nil {
			t.Fatal(err)
		}
	}
	faulted, completed, programs, atomics := 0, 0, 0, 0
	for _, shape := range []int{6, 7, 8, 15, 16, 19, 20, 21} {
		for seed := from; seed < to; seed++ {
			buf := newScenarioTraceBuffer()
			env := scenarioEnv{widths: [2][]uint8{scenarioWidths(6, false), scenarioWidths(6, false)}}
			var leaves []*execution.Code
			ids := map[uint64]uint64{}
			for i := range env.targets {
				leaf, addr := buildScenarioRecorder(t, buf, uint64(i+1), env.widths[i], env.floats[i])
				leaves = append(leaves, leaf)
				env.targets[i] = addr
				ids[addr] = uint64(i + 1)
			}
			p, _, err := scenarioProgram(shape, seed, 120, env)
			if err != nil {
				t.Fatalf("shape%d seed%d: %v", shape, seed, err)
			}
			rng := rand.New(rand.NewSource(seed*7919 + int64(shape)))
			for variant := range variants {
				q, sites, ok := injectFaults(p, rng, 1+rng.Intn(4), uint64(page), uint64(guard))
				for _, site := range sites {
					if site.atomic {
						atomics++
					}
				}
				if !ok {
					continue
				}
				sealed, err := ir.SealOwned(q)
				if err != nil {
					t.Fatalf("shape%d seed%d variant%d: the injected program is invalid: %v", shape, seed, variant, err)
				}
				programs++
				in := []uint64{env.targets[0] ^ 0x5555, uint64(rng.Uint32()), uint64(rng.Uint32()), uint64(rng.Uint32()), uint64(rng.Uint32()), uint64(1 + rng.Intn(3))}
				reset()
				fault := func(address uint64, bytes int, write bool) (uint64, bool) {
					if faultFaults(address, bytes, uint64(guard)) {
						return max(address, uint64(guard)), true
					}
					return 0, false
				}
				want, err := irinterp.Run(sealed, in, &irinterp.Options{MaxSteps: 5000000, Fault: fault, Call: func(c irinterp.Call) (uint64, error) {
					id, ok := ids[c.Target]
					if !ok {
						return 0, fmt.Errorf("unknown target %#x", c.Target)
					}
					return scenarioHash(id, c.Args), nil
				}})
				if err != nil {
					t.Fatalf("shape%d seed%d variant%d interpreter: %v", shape, seed, variant, err)
				}
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					for _, hard := range []bool{false, true} {
						name := fmt.Sprintf("shape%d/seed%d/variant%d/tier%d/hard%v", shape, seed, variant, tier, hard)
						ctx := compile.ContextForeign
						if shape == 18 {
							ctx = compile.ContextNative
						}
						f := compile.Func{ABI: abi.C, Context: ctx, Harden: hard, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}}
						target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
						if err != nil {
							t.Fatal(err)
						}
						u, err := compile.Lower(target, sealed, f)
						if hard && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") && errors.Is(err, compile.ErrUnsupported) && strings.Contains(err.Error(), "hardening control flow") {
							continue
						}
						if err != nil {
							t.Errorf("%s Lower: %v", name, err)
							continue
						}
						table, err := u.FaultTable()
						if err != nil || len(table.Entries) != len(sites) {
							t.Errorf("%s: %d fault entries for %d accesses (%v)", name, len(table.Entries), len(sites), err)
						}
						tpl, err := u.Template()
						if err != nil {
							t.Errorf("%s Template: %v", name, err)
							continue
						}
						code, err := tpl.Bind(nil)
						if err != nil {
							t.Errorf("%s Bind: %v", name, err)
							continue
						}
						entry, err := code.EntryAddress()
						if err != nil {
							t.Fatal(err)
						}
						remove := h.Add(t, table, entry)
						reset()
						buf.reset()
						before := h.Resumes()
						lo, hi, err := code.CallPair(execution.Words(uintptr(in[0]), uint32(in[1]), uint32(in[2]), uint32(in[3]), uint32(in[4]), uint32(in[5]))...)
						resumed := h.Resumes() - before
						remove()
						code.Close()
						if err != nil {
							t.Errorf("%s call: %v", name, err)
							continue
						}
						// An access may lie in an earlier access's handler.
						if resumed != 0 {
							faulted++
							h.Note(t, faulthandler.Guard, name)
						} else {
							completed++
						}
						if !scenarioResultMatches(want, lo, hi) {
							t.Errorf("RESULT %s got %x:%x want %v (resumed %d)", name, hi, lo, want, resumed)
						}
					}
				}
			}
			for _, c := range leaves {
				c.Close()
			}
			runtime.KeepAlive(buf)
		}
	}
	t.Logf("fault injection: %d programs, %d faulting runs, %d completing runs, %d atomic accesses", programs, faulted, completed, atomics)
	if programs == 0 || faulted == 0 || completed == 0 || atomics == 0 {
		t.Errorf("fault injection covered too little: %d programs, %d faulting, %d completing, %d atomic", programs, faulted, completed, atomics)
	}
}
