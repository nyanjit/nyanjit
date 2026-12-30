//go:build nyanjit_alloc_check && (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irconform"
	"github.com/nyanjit/nyanjit/instrument/workload"
	"github.com/nyanjit/nyanjit/ir"
)

type checkerSweepConfig struct {
	name string
	fn   compile.Func
}

// These are the six review-listing configurations. Native C keeps the
// program's required context; Go entries cannot expose C floating arguments.
func checkerSweepConfigs(base compile.Func, floats bool) []checkerSweepConfig {
	platform := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}
	c := base
	c.ABI, c.Stack, c.Harden, c.AssumePointerFree = abi.C, platform, false, false
	out := []checkerSweepConfig{{"nat/C/Plat", c}}
	c.Harden = true
	out = append(out, checkerSweepConfig{"nat/C/Plat/Harden", c})
	if !floats && base.Context != compile.ContextExternal {
		goManaged := base
		goManaged.ABI, goManaged.Context, goManaged.Stack = abi.Go, compile.ContextGoManaged, platform
		goManaged.Harden, goManaged.AssumePointerFree = false, true
		out = append(out, checkerSweepConfig{"gm/Go/Plat", goManaged})
	}
	c.Context, c.Harden = compile.ContextExternal, false
	out = append(out, checkerSweepConfig{"ext/C/Plat", c})
	if !floats {
		goExternal := c
		goExternal.ABI = abi.Go
		out = append(out, checkerSweepConfig{"ext/Go/Plat", goExternal})
	}
	c.Stack = compile.StackPolicy{Practice: abi.StackNoUse}
	return append(out, checkerSweepConfig{"ext/C/NoUse", c})
}

func checkerSweepContext(p *ir.SealedProgram) compile.Context {
	context := compile.ContextNative
	for _, ins := range p.Instructions() {
		if ins.Op == ir.OpSyscall {
			context = compile.ContextExternal
		}
		if (ins.Op == ir.OpCallC || ins.Op == ir.OpCallGo) && context == compile.ContextNative {
			context = compile.ContextForeign
		}
	}
	if control := p.Control(); control != nil {
		for _, step := range control.Steps {
			if !step.IsLabel && step.Term == ir.TermTailCall && context == compile.ContextNative {
				context = compile.ContextForeign
			}
		}
	}
	return context
}

// TestAllocationCheckerSweep is the single opt-in static acceptance driver.
// External corpus records are included only when NYANJIT_CORPUS names a file.
func TestAllocationCheckerSweep(t *testing.T) {
	if os.Getenv("NYANJIT_CHECKER_SWEEP") == "" {
		t.Skip("NYANJIT_CHECKER_SWEEP unset")
	}
	path := os.Getenv("NYANJIT_CHECKER_OUT")
	if path == "" {
		path = t.TempDir() + "/checker.jsonl"
	}
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := bufio.NewWriter(out)
	defer w.Flush()
	enc := json.NewEncoder(w)
	type row struct {
		Group, Name, Arch, Mode, Status, Detail string
		Tier                                    compile.Tier
		Nanoseconds                             int64
	}
	counts := map[string]int{}
	rows, findings, unexpected := 0, 0, 0
	groups := "," + os.Getenv("NYANJIT_CHECKER_GROUPS") + ","
	wantGroup := func(name string) bool { return groups == ",," || strings.Contains(groups, ","+name+",") }
	check := func(group, name, arch, mode string, tier compile.Tier, spec compile.TargetSpec, p ir.Input, fn compile.Func) {
		if !wantGroup(group) {
			return
		}
		r := row{Group: group, Name: name, Arch: arch, Mode: mode, Tier: tier, Status: "ok"}
		start := time.Now()
		func() {
			defer func() {
				if v := recover(); v != nil {
					r.Status, r.Detail = "panic", fmt.Sprint(v)
				}
			}()
			spec.Architecture, spec.Tier = arch, tier
			target, e := compile.NewTarget(spec)
			if e == nil {
				_, e = compile.Lower(target, p, fn)
			}
			if e != nil {
				r.Detail = e.Error()
				switch {
				case strings.Contains(e.Error(), "allocation checker"):
					r.Status = "finding"
				case errors.Is(e, compile.ErrStackRequired):
					r.Status = "stack-required"
				case errors.Is(e, compile.ErrBackendLimit):
					r.Status = "backend-limit"
				case errors.Is(e, compile.ErrUnsupported):
					r.Status = "unsupported"
				default:
					r.Status = "error"
				}
			}
		}()
		r.Nanoseconds = time.Since(start).Nanoseconds()
		rows++
		counts[fmt.Sprintf("%s/tier%d/%s/%s", arch, tier, group, r.Status)]++
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if r.Status == "finding" {
			findings++
			if findings <= 10 {
				t.Errorf("CHECKER %s/%s/%s/tier%d/%s: %s", group, name, arch, tier, mode, r.Detail)
			}
			if os.Getenv("NYANJIT_CHECKER_STOP_FIRST") == "1" {
				t.FailNow()
			}
		}
		if r.Status == "panic" || r.Status == "error" {
			unexpected++
			if unexpected <= 10 {
				t.Errorf("%s %s/%s/%s/tier%d: %s", r.Status, group, name, arch, tier, r.Detail)
			}
		}
	}
	checkConfigs := func(group, name, arch string, tier compile.Tier, spec compile.TargetSpec, p ir.Input, fn compile.Func) {
		for _, cfg := range checkerSweepConfigs(fn, signatureMarks(p.Clone().Signature) != 0) {
			check(group, name, arch, cfg.name, tier, spec, p, cfg.fn)
		}
	}
	var corpus []scenarioCorpusRecord
	if path := os.Getenv("NYANJIT_CORPUS"); path != "" && wantGroup("corpus") {
		corpus, err = loadScenarioCorpus(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	archs := strings.Split(os.Getenv("NYANJIT_CHECKER_ARCH"), ",")
	if archs[0] == "" {
		archs = []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"}
	}
	first, last := scenarioSeedRange("NYANJIT_CHECKER_SEEDS", 0, 24)
	for _, arch := range archs {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			if want := os.Getenv("NYANJIT_CHECKER_TIER"); want != "" && want != fmt.Sprint(tier) {
				continue
			}
			fn := compile.Func{ABI: abi.C}
			if wantGroup("workload") {
				for _, sample := range workload.All() {
					spec := compile.TargetSpec{}
					if sample.Scalar {
						spec.Vectors = compile.VectorsOff()
					}
					f := fn
					if sample.Foreign {
						f.Context = compile.ContextForeign
					}
					checkConfigs("workload", sample.Name, arch, tier, spec, sample.Build(sample.Size), f)
				}
			}
			if wantGroup("conformance") {
				for _, sample := range irconform.Cases() {
					program, e := sample.Build()
					if e != nil {
						t.Fatalf("conformance build %s: %v", sample.Name, e)
					}
					if len(sample.Signature.Params) != 0 || len(sample.Signature.Results) != 0 {
						q := program.Clone()
						q.Signature = sample.Signature.Clone()
						if program, e = ir.SealOwned(q); e != nil {
							t.Fatalf("conformance signature %s: %v", sample.Name, e)
						}
					}
					f := fn
					f.Context = checkerSweepContext(program)
					checkConfigs("conformance", sample.Name, arch, tier, compile.TargetSpec{}, program, f)
				}
			}
			if wantGroup("scenario") {
				for seed := first; seed < last; seed++ {
					for _, shape := range []int{6, 7, 8, 15, 16, 17, 18, 19, 20, 21} {
						for _, arity := range []int{6, 8} {
							widths := scenarioWidths(arity, shape == 7 && seed%2 == 0)
							env := scenarioEnv{targets: [2]uint64{0x1000, 0x2000}, widths: [2][]uint8{scenarioWidths(6, false), widths}}
							if shape == 16 {
								env.widths[0] = widths
							}
							if shape == 7 && seed%5 == 0 {
								env.floats[1] = fArg(2) | fArg(4)
							}
							program, _, e := scenarioProgram(shape, seed, 400, env)
							if e != nil {
								t.Fatal(e)
							}
							f := fn
							f.Context = compile.ContextForeign
							if shape == 18 {
								f.Context = compile.ContextNative
							}
							checkConfigs("scenario", fmt.Sprintf("shape%d/seed%d/arity%d", shape, seed, arity), arch, tier, compile.TargetSpec{}, program, f)
						}
					}
				}
			}
			for _, record := range corpus {
				spec := record.Target
				spec.CPU.Level, spec.CPU.Extensions = corpusCPULevels[arch], nil
				checkConfigs("corpus", fmt.Sprintf("function%d", record.Function), arch, tier, spec, record.Program, record.Func)
			}
		}
	}
	t.Logf("rows=%d findings=%d errors/panics=%d counts=%v", rows, findings, unexpected, counts)
}
