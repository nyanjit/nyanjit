//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/cryptotest"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
)

type scenarioCounts struct {
	Programs, Units, Inputs, Calls, TraceMismatches, ResultMismatches, Errors, Refused                        int
	MaxInstructions, MaxVars, Scopes, InnerVars, LiveAcross, DuplicateArgs, MixedWidths, FloatArgs, StackArgs int
	CanaryMismatches                                                                                          int
	Reach                                                                                                     map[string]int
	Refusals                                                                                                  map[string]int
}

func scenarioWidths(arity int, mixed bool) []uint8 {
	w := make([]uint8, arity)
	for i := range w {
		w[i] = 32
	}
	w[0] = uint8(unsafe.Sizeof(uintptr(0)) * 8)
	if mixed {
		w[2] = 64
		w[4] = 64
	}
	return w
}
func TestScenarioTrace(t *testing.T) {
	requireForeign(t)
	if runtime.GOARCH == "arm64" {
		t.Run("dispatch", dispatchScenarios)
	}
	runScenarioTests(t, false)
}
func TestScenarioTraceGoManaged(t *testing.T) { runScenarioTests(t, true) }
func runScenarioTests(t *testing.T, goCall bool) {
	from, to := scenarioSeedRange("SCENARIO_SEEDS", 0, 3)
	ni := 4
	if s := os.Getenv("SCENARIO_INPUTS"); s != "" {
		var err error
		ni, err = strconv.Atoi(s)
		if err != nil || ni < 1 {
			t.Fatalf("invalid SCENARIO_INPUTS %q", s)
		}
	}
	size := 400
	if s := os.Getenv("SCENARIO_SIZE"); s != "" {
		var err error
		size, err = strconv.Atoi(s)
		if err != nil || size < 1 {
			t.Fatalf("invalid SCENARIO_SIZE %q", s)
		}
	}
	shapes := []int{6, 7, 8, 15, 16, 17, 18, 19, 20, 21, 22}
	if s := os.Getenv("SCENARIO_SHAPES"); s != "" {
		shapes = nil
		for _, v := range strings.Split(s, ",") {
			x, err := strconv.Atoi(v)
			if err != nil || x != 6 && x != 7 && x != 8 && x != 15 && x != 16 && (x < 17 || x > 22) {
				t.Fatalf("invalid SCENARIO_SHAPES member %q", v)
			}
			shapes = append(shapes, x)
		}
	}
	oracle := scenarioOracle(t)
	randomSeed := uint64(1)
	if text := os.Getenv("SCENARIO_RANDOM_SEED"); text != "" {
		var err error
		randomSeed, err = strconv.ParseUint(text, 0, 64)
		if err != nil {
			t.Fatal(err)
		}
	}
	totals := map[string]*scenarioCounts{}
	failedSeeds := map[string]bool{}
	for _, shape := range shapes {
		for seed := from; seed < to; seed++ {
			cryptotest.SetGlobalRandom(t, randomSeed^uint64(seed)^(uint64(shape)<<32))
			buf := newScenarioTraceBuffer()
			arity2 := 6
			if shape == 7 && abi.MaxArguments() > 6 && seed%2 != 0 {
				arity2 = 8
			}
			env := scenarioEnv{widths: [2][]uint8{scenarioWidths(6, false), scenarioWidths(arity2, shape == 7 && seed%2 == 0)}, goCall: goCall}
			if shape == 16 && abi.MaxArguments() > 6 && !goCall {
				env.widths[0] = scenarioWidths(8, false)
				env.widths[1] = scenarioWidths(8, false)
			}
			if shape == 7 && seed%5 == 0 && !goCall {
				env.floats[1] = fArg(2) | fArg(4)
			}
			var leaves []*execution.Code
			ids := map[uint64]uint64{}
			if goCall {
				env.widths[1] = scenarioWidths(6, false)
				env.floats[1] = 0
				env.targets = [2]uint64{scenarioGoAddress(), scenarioGoAddress()}
				ids[env.targets[0]] = 3
				scenarioGoBuffer = buf
			} else {
				for i := range env.targets {
					leaf, addr := buildScenarioRecorder(t, buf, uint64(i+1), env.widths[i], env.floats[i])
					leaves = append(leaves, leaf)
					env.targets[i] = addr
					ids[addr] = uint64(i + 1)
				}
			}
			p, m, err := scenarioProgram(shape, seed, size, env)
			if err != nil {
				t.Errorf("shape%d seed%d build: %v", shape, seed, err)
				for _, c := range leaves {
					c.Close()
				}
				continue
			}
			inputs := make([][]uint64, ni)
			wants := make([]irinterp.Result, ni)
			traces := make([][]scenarioCall, ni)
			rng := rand.New(rand.NewSource(seed*211 + int64(shape)))
			for i := range inputs {
				inputs[i] = []uint64{env.targets[0] ^ 0x5555, uint64(rng.Uint32()), uint64(rng.Uint32()), uint64(rng.Uint32()), uint64(rng.Uint32()), uint64(1 + rng.Intn(3))}
				in := inputs[i]
				wants[i], err = irinterp.Run(p, in, &irinterp.Options{MaxSteps: 5000000, Call: func(c irinterp.Call) (uint64, error) {
					id, ok := ids[c.Target]
					if !ok {
						return 0, fmt.Errorf("unknown target %#x", c.Target)
					}
					args := append([]uint64(nil), c.Args...)
					traces[i] = append(traces[i], scenarioCall{Target: id, Args: args})
					return scenarioHash(id, args), nil
				}})
				if err != nil {
					t.Fatalf("shape%d seed%d interpreter: %v", shape, seed, err)
				}
			}
			if dir := os.Getenv("SCENARIO_DUMP_DIR"); dir != "" {
				raw, _ := json.Marshal(struct {
					Program any
					Meta    scenarioMeta
					Inputs  [][]uint64
				}{p.Clone(), m, inputs})
				os.WriteFile(fmt.Sprintf("%s/shape%d-seed%d.json", dir, shape, seed), raw, 0600)
			}
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				for _, hard := range []bool{false, true} {
					key := fmt.Sprintf("shape%d/tier%d/hard%v/go%v", shape, tier, hard, goCall)
					c := totals[key]
					if c == nil {
						c = &scenarioCounts{Reach: map[string]int{}, Refusals: map[string]int{}}
						totals[key] = c
					}
					c.Programs++
					if os.Getenv("SCENARIO_VERBOSE") == "1" {
						t.Logf("START %s seed%d instructions%d vars%d", key, seed, m.Instructions, m.Vars)
					}
					if m.Instructions > c.MaxInstructions {
						c.MaxInstructions = m.Instructions
					}
					if m.Vars > c.MaxVars {
						c.MaxVars = m.Vars
					}
					c.Scopes += m.Scopes
					c.InnerVars += m.InnerVars
					c.LiveAcross += m.LiveAcross
					c.DuplicateArgs += m.DuplicateArgs
					c.MixedWidths += m.MixedWidths
					c.FloatArgs += m.FloatArgs
					c.StackArgs += m.StackArgs
					ctx := compile.ContextForeign
					if shape == 18 {
						ctx = compile.ContextNative
					}
					if goCall {
						ctx = compile.ContextGoManaged
					}
					spec := compile.TargetSpec{Tier: tier}
					flavor := abi.C
					if goCall {
						flavor = abi.Go
					}
					f := compile.Func{ABI: flavor, Context: ctx, Harden: hard, AssumePointerFree: goCall, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}}
					// Explicit Lower/Template/Bind keeps managed call ownership observable.
					target, e := compile.NewTarget(spec)
					if e != nil {
						t.Fatal(e)
					}
					u, e := compile.Lower(target, p, f)
					if shape == 18 && (goCall || runtime.GOARCH == "386") && errors.Is(e, compile.ErrBackendLimit) ||
						shape == 18 && goCall && errors.Is(e, compile.ErrUnsupported) && strings.Contains(e.Error(), "several Go-ABI result words") {
						c.Refused++
						c.Refusals["wide-result-entry"]++
						continue
					}
					if shape == 18 && goCall && e == nil {
						// A Go function returns the two words as two
						// results, which CallPair does not read
						// (compile/multi_result_linux_test.go runs them).
						c.Refused++
						c.Refusals["wide-result-entry"]++
						continue
					}
					if hard && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") && errors.Is(e, compile.ErrUnsupported) && strings.Contains(e.Error(), "hardening control flow") {
						c.Refused++
						c.Refusals["hardening-control-flow"]++
						continue
					}
					if e != nil {
						c.Errors++
						failedSeeds[fmt.Sprintf("%d/%d", shape, seed)] = true
						t.Errorf("%s seed%d Lower: %v", key, seed, e)
						continue
					}
					tpl, e := u.Template()
					var limit *compile.LimitError
					if goCall && errors.As(e, &limit) && limit.Kind == compile.LimitFrameBytes {
						c.Refused++
						c.Refusals["managed-frame-limit"]++
						continue
					}
					if e != nil {
						c.Errors++
						t.Errorf("%s seed%d Template: %v", key, seed, e)
						continue
					}
					code, e := tpl.Bind(nil)
					if e != nil {
						c.Errors++
						t.Errorf("%s seed%d Bind: %v", key, seed, e)
						continue
					}
					c.Units++
					for key, count := range m.Reach {
						c.Reach["ir/"+key] += count
					}
					observed := scenarioObserve1819(shape, runtime.GOARCH, u)
					if observed == nil {
						observed = map[string]int{}
					}
					if shape == 17 && !goCall {
						entryReach, err := scenarioObserve17(runtime.GOARCH, u)
						if err != nil {
							code.Close()
							t.Fatal(err)
						}
						for key, count := range entryReach {
							observed[key] += count
						}
					}
					for key, count := range scenarioObserve2021(shape, runtime.GOARCH, u) {
						if observed == nil {
							observed = map[string]int{}
						}
						observed[key] += count
					}
					for key, count := range observed {
						c.Reach["physical/"+key] += count
					}
					var canary *scenarioCanary
					if shape == 17 && !goCall {
						canary, e = newScenarioCanary(t, code)
						if e != nil {
							code.Close()
							t.Fatalf("shape17 canary: %v", e)
						}
					}
					for i, in := range inputs {
						buf.reset()
						args := execution.Words(uintptr(in[0]), uint32(in[1]), uint32(in[2]), uint32(in[3]), uint32(in[4]), uint32(in[5]))
						var lo, hi uintptr
						var e error
						if canary == nil {
							lo, hi, e = code.CallPair(args...)
						} else {
							lo, hi, e = canary.call(args)
							gp, fp := canary.registerCounts()
							c.Reach["canary/gpr-checks"] += gp
							c.Reach["canary/fpr-checks"] += fp
							if e != nil && strings.HasPrefix(e.Error(), "CANARY ") {
								c.CanaryMismatches++
								failedSeeds[fmt.Sprintf("%d/%d", shape, seed)] = true
								t.Errorf("CANARY %s seed%d input%d: %v", key, seed, i, e)
								e = nil // Retain the independent trace and result observations.
							}
						}
						runtime.KeepAlive(buf)
						c.Inputs++
						c.Calls += len(traces[i])
						if e != nil {
							c.Errors++
							t.Errorf("%s seed%d input%d call: %v", key, seed, i, e)
							continue
						}
						got, e := buf.entries()
						if e != nil {
							c.Errors++
							t.Errorf("%s seed%d input%d decode: %v", key, seed, i, e)
							continue
						}
						if oracle != "result" {
							if e = compareScenarioTrace(traces[i], got); e != nil {
								c.TraceMismatches++
								failedSeeds[fmt.Sprintf("%d/%d", shape, seed)] = true
								if c.TraceMismatches <= 3 {
									t.Errorf("TRACE %s seed%d input%d: %v", key, seed, i, e)
								}
							}
						}
						if oracle != "trace" && !scenarioResultMatches(wants[i], lo, hi) {
							c.ResultMismatches++
							failedSeeds[fmt.Sprintf("%d/%d", shape, seed)] = true
							if c.ResultMismatches <= 3 {
								t.Errorf("RESULT %s seed%d input%d got%x:%x want%v", key, seed, i, hi, lo, wants[i])
							}
						}
					}
					if canary != nil {
						canary.close()
					}
					code.Close()
				}
			}
			for _, c := range leaves {
				c.Close()
			}
			runtime.KeepAlive(buf)
		}
	}
	payload := struct {
		Arch, Oracle string
		Go           bool
		FailedSeeds  int
		Counts       map[string]*scenarioCounts
	}{runtime.GOARCH, oracle, goCall, len(failedSeeds), totals}
	raw, _ := json.MarshalIndent(payload, "", "  ")
	if path := os.Getenv("SCENARIO_JSON"); path != "" {
		if goCall {
			path += ".go"
		}
		os.WriteFile(path, raw, 0600)
	}
	t.Logf("SCENARIO_SUMMARY %s", raw)
}

func scenarioResultMatches(want irinterp.Result, lo, hi uintptr) bool {
	if unsafe.Sizeof(uintptr(0)) == 4 && want.Bits == 64 {
		return want.Matches(execution.Wide(lo, hi), 0)
	}
	return want.Matches(uint64(lo), uint64(hi))
}

func scenarioOracle(t *testing.T) string {
	t.Helper()
	oracle := os.Getenv("SCENARIO_ORACLE")
	if oracle == "" {
		oracle = "both"
	}
	if oracle != "both" && oracle != "trace" && oracle != "result" {
		t.Fatalf("invalid SCENARIO_ORACLE %q", oracle)
	}
	return oracle
}

func TestScenarioRecorder(t *testing.T) {
	buf := newScenarioTraceBuffer()
	widths := scenarioWidths(6, false)
	c, _ := buildScenarioRecorder(t, buf, 9, widths, 0)
	defer c.Close()
	args := []uint64{0x1234, 7, 11, 13, 17, 19}
	lo, hi, e := c.CallPair(execution.Words(uintptr(args[0]), uint32(args[1]), uint32(args[2]), uint32(args[3]), uint32(args[4]), uint32(args[5]))...)
	if e != nil {
		t.Fatal(e)
	}
	got, e := buf.entries()
	if e != nil {
		t.Fatal(e)
	}
	want := []scenarioCall{{9, args}}
	if e = compareScenarioTrace(want, got); e != nil {
		t.Fatal(e)
	}
	if execution.Wide(lo, hi) != scenarioHash(9, args) {
		t.Fatalf("return got%x want%x", execution.Wide(lo, hi), scenarioHash(9, args))
	}
	runtime.KeepAlive(buf)
}
