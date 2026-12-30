//go:build (linux || (darwin && arm64)) && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package varfuzz

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/compile/testdata/faulthandler"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestVarFaults injects guarded accesses (fault_inject_test.go) into
// generated Var programs, whose handlers hash the root Vars and the values
// live at the access, and runs every configuration natively, faulting
// through the test signal handler, against the interpreter, whose
// Options.Fault faults the accesses that touch the guard page. Go-managed
// configurations must refuse them. NYANJIT_VAR_FAULT_SWEEP (default 24)
// sizes it.
func TestVarFaults(t *testing.T) {
	requireForeign(t)

	h := faulthandler.Install(t)
	defer h.Report(t)
	mem, page, guard := faulthandler.Pages(t)
	reset := func() {
		for k := 0; k < 4096; k += 8 {
			binary.LittleEndian.PutUint64(mem[k:], uint64(k)*0x0101010101010101^0xa5a5a5a5a5a5a5a5)
		}
	}
	tg, err := getTargets()
	if err != nil {
		t.Fatal(err)
	}
	_ = tg
	count := envInt("NYANJIT_VAR_FAULT_SWEEP", 24)
	faulted, completed, programs, atomics := 0, 0, 0, 0
	for seed := range count {
		for _, fp := range []bool{false, true} {
			for _, calls := range []bool{false, true} {
				p := Generate(seed, fp, calls)
				params := paramsFor(seed)
				if _, bad := Interpret(p, params); bad != "" {
					continue
				}
				prog, src, err := finish(p)
				if err != nil {
					t.Fatalf("seed %d: %v\n%s", seed, err, src)
				}
				rng := rand.New(rand.NewSource(seed*31 + 7))
				q, sites, ok := injectFaults(prog.Clone(), rng, 1+rng.Intn(4), uint64(page), uint64(guard))
				for _, site := range sites {
					if site.atomic {
						atomics++
					}
				}
				if !ok {
					continue
				}
				sealed, err := ir.Seal(q)
				if err != nil {
					t.Fatalf("seed %d fp %v calls %v: the injected program is invalid: %v", seed, fp, calls, err)
				}
				programs++
				reset()
				fault := func(address uint64, bytes int, write bool) (uint64, bool) {
					if faultFaults(address, bytes, uint64(guard)) {
						return max(address, uint64(guard)), true
					}
					return 0, false
				}
				want, err := irinterp.Run(sealed, params[:sealed.Arity()], &irinterp.Options{Fault: fault,
					Call: func(c irinterp.Call) (uint64, error) { return calleeFormula(c.Args), nil }})
				if err != nil {
					t.Fatalf("seed %d interpreter: %v", seed, err)
				}
				for _, c := range configs(p) {
					for _, cfg := range []Config{c, baselineTwin(c)} {
						name := fmt.Sprintf("seed%d/fp%v/calls%v/%s", seed, fp, calls, cfg.name)
						target, err := compile.NewTarget(compile.TargetSpec{Tier: cfg.tier})
						if err != nil {
							t.Fatal(err)
						}
						u, err := compile.Lower(target, sealed, cfg.opt)
						if cfg.opt.Context == compile.ContextGoManaged {
							if !errors.Is(err, compile.ErrUnsupported) {
								t.Errorf("%s: Go-managed: %v", name, err)
							}
							continue
						}
						// The limits runConfig tolerates.
						limit := func(err error) bool {
							return cfg.errOK && errors.Is(err, compile.ErrStackRequired) ||
								errors.Is(err, compile.ErrBackendLimit) && strings.Contains(err.Error(), "byte stack limit")
						}
						if limit(err) {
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
						if limit(err) {
							continue
						}
						if err != nil {
							t.Errorf("%s Template: %v", name, err)
							continue
						}
						code, err := tpl.Bind(nil)
						if limit(err) {
							continue
						}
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
						before := h.Resumes()
						lo, hi, err := code.CallPair(execution.Words(params[0], uint32(params[1]), uintptr(params[2]))...)
						resumed := h.Resumes() - before
						remove()
						code.Close()
						if err != nil {
							t.Errorf("%s call: %v", name, err)
							continue
						}
						if resumed != 0 {
							faulted++
							h.Note(t, faulthandler.Guard, name)
						} else {
							completed++
						}
						if got := execution.Wide(lo, hi); !want.Matches(got, 0) {
							t.Errorf("%s: got %#x, want %v (resumed %d)", name, got, want, resumed)
						}
					}
				}
			}
		}
	}
	t.Logf("fault injection: %d programs, %d faulting runs, %d completing runs, %d atomic accesses", programs, faulted, completed, atomics)
	if programs == 0 || faulted == 0 || completed == 0 || atomics == 0 {
		t.Errorf("fault injection covered too little: %d programs, %d faulting, %d completing, %d atomic", programs, faulted, completed, atomics)
	}
}
