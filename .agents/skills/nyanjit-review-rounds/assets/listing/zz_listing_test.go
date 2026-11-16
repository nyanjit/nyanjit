package scenariofuzz

// Mutant equivalence check: one row per (arch, tier, program, config) with
// the listing hash or the error. ZZLISTOUT=file ZZLISTARCH=amd64,arm64
// [ZZLISTGEN=a:b] [ZZLISTSHAPES=6,7,...]. Each row seeds the global random
// source from its key, so hardened rows are repeatable too.

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"hash/fnv"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/cryptotest"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irconform"
	"github.com/moriyoshi/nyanjit/instrument/workload"
	"github.com/moriyoshi/nyanjit/ir"
)

type listProgram struct {
	name    string
	p       *ir.SealedProgram
	floats  abi.FloatPassing
	context compile.Context
	novec   bool
	exact   *compile.Func
	goOnly  bool
}

var listEnv = Env{
	Leaf: [5]uint64{0x7f0000001000, 0x7f0000002000, 0x7f0000003000, 0x7f0000004000, 0x7f0000005000},
	GoFn: [5]uint64{0x7f0000101000, 0x7f0000102000, 0x7f0000103000, 0x7f0000104000},
}

func listPrograms(t *testing.T) []listProgram {
	var out []listProgram
	for _, w := range workload.All() {
		sizes := []int{w.Size}
		if w.Size > 4 {
			sizes = append(sizes, w.Size/4)
		}
		for _, n := range sizes {
			pr := listProgram{name: fmt.Sprintf("wl/%s/%d", w.Name, n), p: w.Build(n), novec: w.Scalar}
			if w.Foreign {
				pr.context = compile.ContextForeign
			}
			out = append(out, pr)
		}
	}
	for _, c := range irconform.Cases() {
		p, err := c.Build()
		if err != nil {
			out = append(out, listProgram{name: "conf/" + c.Name + "/BUILDERR"})
			continue
		}
		pr := listProgram{name: "conf/" + c.Name, p: p, floats: c.Floats}
		for _, ins := range p.Instructions() {
			if ins.Op == ir.OpSyscall {
				pr.context = compile.ContextExternal
			}
			if (ins.Op == ir.OpCallC || ins.Op == ir.OpCallGo) && pr.context == compile.ContextNative {
				pr.context = compile.ContextForeign
			}
		}
		if ctl := p.Control(); ctl != nil {
			for _, s := range ctl.Steps {
				if !s.IsLabel && s.Term == ir.TermTailCall && pr.context == compile.ContextNative {
					pr.context = compile.ContextForeign
				}
			}
		}
		out = append(out, pr)
	}
	from, to := envRange("ZZLISTGEN", 0, 0)
	presets := []string{"calls+vars+big", "calls+sys+vars+wide+fp+narrow+switch", "fp+narrow+switch+big", "vars+switch", "calls+vars+fp+small", "sys+vars+big+wide", "calls+vars+fp+tail+ret+big"}
	for seed := from; seed < to; seed++ {
		for _, preset := range presets {
			pseed := seed*131 + int64(len(preset))*7919 + int64(preset[0])
			p, m, err := Generate(pseed, listEnv, knobPreset(preset))
			if err != nil {
				t.Fatalf("generate %d %s: %v", seed, preset, err)
			}
			pr := listProgram{name: fmt.Sprintf("gen/%s/%d", preset, seed), p: p}
			if m.HasSyscall {
				pr.context = compile.ContextExternal
			} else if m.HasCall {
				pr.context = compile.ContextForeign
			}
			out = append(out, pr)
		}
	}
	// Both arities are frozen so native6/8argshape selections on each target are included.
	for seed := int64(0); seed < 24; seed++ {
		for _, shape := range listShapes() {
			for _, arity := range []int{6, 8} {
				widths := scenarioWidths(arity, shape == 7 && seed%2 == 0)
				env := scenarioEnv{targets: [2]uint64{0x1000, 0x2000}, widths: [2][]uint8{scenarioWidths(6, false), widths}}
				if shape == 16 {
					env.widths[0] = widths
				}
				if shape == 7 && seed%5 == 0 {
					env.floats[1] = abi.FloatArgument(2) | abi.FloatArgument(4)
				}
				p, _, e := scenarioProgram(shape, seed, 400, env)
				if e != nil {
					t.Fatal(e)
				}
				context := compile.ContextForeign
				if shape == 18 {
					context = compile.ContextNative // as its runtime check lowers it
				}
				out = append(out, listProgram{name: fmt.Sprintf("scenario/%d/%d/arity%d", shape, seed, arity), p: p, context: context})
			}
		}
	}
	if path := os.Getenv("CORPUS_FILE"); path != "" {
		records, e := loadScenarioCorpus(path)
		if e != nil {
			t.Fatal(e)
		}
		for _, r := range records {
			p, e := ir.Seal(r.Program)
			if e != nil {
				t.Fatal(e)
			}
			f := r.Func
			out = append(out, listProgram{name: fmt.Sprintf("wao/sql/%d", r.Function), p: p, context: f.Context, floats: f.Floats, exact: &f})
		}
	}

	return out
}

var addrRE = regexp.MustCompile(`(mov[zk] X16, )#0x[0-9a-f]+`)

var list14 = compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}

var listCfgs = []struct {
	name string
	fn   func(pr listProgram) (compile.Func, bool)
}{
	{"nat/C/Plat", func(pr listProgram) (compile.Func, bool) {
		return compile.Func{ABI: abi.C, Floats: pr.floats, Context: pr.context, Stack: list14}, true
	}},
	{"nat/C/Plat/Harden", func(pr listProgram) (compile.Func, bool) {
		return compile.Func{ABI: abi.C, Floats: pr.floats, Context: pr.context, Stack: list14, Harden: true}, true
	}},
	{"gm/Go/Plat", func(pr listProgram) (compile.Func, bool) {
		if pr.floats != 0 || pr.context == compile.ContextExternal {
			return compile.Func{}, false
		}
		return compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, Stack: list14, AssumePointerFree: true}, true
	}},
	{"ext/C/Plat", func(pr listProgram) (compile.Func, bool) {
		return compile.Func{ABI: abi.C, Floats: pr.floats, Context: compile.ContextExternal, Stack: list14}, true
	}},
	{"ext/Go/Plat", func(pr listProgram) (compile.Func, bool) {
		if pr.floats != 0 {
			return compile.Func{}, false
		}
		return compile.Func{ABI: abi.Go, Context: compile.ContextExternal, Stack: list14}, true
	}},
	{"ext/C/NoUse", func(pr listProgram) (compile.Func, bool) {
		return compile.Func{ABI: abi.C, Floats: pr.floats, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackNoUse}}, true
	}},
}

func TestZZListing(t *testing.T) {
	path := os.Getenv("ZZLISTOUT")
	if path == "" {
		t.Skip("ZZLISTOUT unset")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	defer w.Flush()
	programs := listPrograms(t)
	rows, findings, panics := 0, 0, 0
	for _, arch := range strings.Split(os.Getenv("ZZLISTARCH"), ",") {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			targets := map[bool]compile.Target{}
			for _, off := range []bool{false, true} {
				s := compile.TargetSpec{Architecture: arch, Tier: tier}
				if off {
					s.Vectors = compile.VectorsOff()
				}
				tg, err := compile.NewTarget(s)
				if err != nil {
					t.Fatalf("%s %d: %v", arch, tier, err)
				}
				targets[off] = tg
			}
			for _, pr := range programs {
				if only := os.Getenv("ZZLISTONLY"); only != "" && !strings.HasPrefix(pr.name, only) {
					continue
				}
				if pr.p == nil {
					fmt.Fprintf(w, "%s|%d|%s BUILDERR\n", arch, tier, pr.name)
					continue
				}
				for _, cfg := range listCfgs {
					fn, ok := cfg.fn(pr)
					if pr.exact != nil {
						if cfg.name != "ext/C/Plat" {
							continue
						}
						fn = *pr.exact
						ok = true
					}
					if pr.goOnly && cfg.name != "gm/Go/Plat" {
						continue
					}
					if !ok {
						continue
					}
					key := fmt.Sprintf("%s|%d|%s|%s", arch, tier, pr.name, cfg.name)
					rows++
					// Hardening draws its constants from crypto/rand; a per-row
					// seed makes hardened rows comparable between trees.
					seed := fnv.New64a()
					seed.Write([]byte(key))
					cryptotest.SetGlobalRandom(t, seed.Sum64())
					listing, err := listOne(targets[pr.novec], pr.p, fn)
					if err != nil {
						if strings.Contains(err.Error(), "allocation checker") {
							findings++
							if findings <= 10 {
								t.Errorf("CHECKER %s: %v", key, err)
							}
						}
						if strings.HasPrefix(err.Error(), "PANIC") {
							panics++
							if panics <= 10 {
								t.Errorf("COMPILER %s: %v", key, err)
							}
						}
						fmt.Fprintf(w, "%s ERR %s\n", key, strings.ReplaceAll(strings.SplitN(err.Error(), "\n", 2)[0], " ", "_"))
						continue
					}
					if d := os.Getenv("ZZLISTDUMP"); d != "" && d == key {
						os.WriteFile(os.Getenv("ZZLISTDUMPOUT"), []byte(listing), 0o644)
					}
					// Go function addresses (arm64 GoManaged bridges) move with
					// the binary's layout; they are not allocation output.
					listing = addrRE.ReplaceAllString(listing, "${1}#ADDR")
					h := sha256.Sum256([]byte(listing))
					fmt.Fprintf(w, "%s OK %x\n", key, h[:10])
				}
			}
		}
	}
	t.Logf("rows %d programs %d checker-findings %d compiler-panics %d", rows, len(programs), findings, panics)
}

func listOne(tg compile.Target, p *ir.SealedProgram, fn compile.Func) (listing string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PANIC %v", r)
		}
	}()
	unit, err := compile.Lower(tg, p, fn)
	if err != nil {
		return "", err
	}
	return unit.Listing()
}

// listShapes reads the tree's scenario defaults so older trees cannot silently
// label the generic fallback as a shape they do not implement.
func listShapes() []int {
	file, err := parser.ParseFile(token.NewFileSet(), "scenario_exec_test.go", nil, 0)
	if err != nil {
		panic(err)
	}
	var defaults []int
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "runScenarioTests" {
			return true
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			a, ok := n.(*ast.AssignStmt)
			if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
				return true
			}
			id, ok := a.Lhs[0].(*ast.Ident)
			if !ok || id.Name != "shapes" || a.Tok != token.DEFINE {
				return true
			}
			lit, ok := a.Rhs[0].(*ast.CompositeLit)
			if !ok {
				panic("scenario default shapes is not a literal")
			}
			for _, e := range lit.Elts {
				v, ok := e.(*ast.BasicLit)
				if !ok || v.Kind != token.INT {
					panic("non-integer default shape")
				}
				x, err := strconv.Atoi(v.Value)
				if err != nil {
					panic(err)
				}
				defaults = append(defaults, x)
			}
			return false
		})
		return false
	})
	if len(defaults) == 0 {
		panic("scenario default shapes not found")
	}
	text := os.Getenv("ZZLISTSHAPES")
	if text == "" {
		return defaults
	}
	var out []int
	for _, item := range strings.Split(text, ",") {
		shape, err := strconv.Atoi(item)
		if err != nil {
			panic(err)
		}
		found := false
		for _, supported := range defaults {
			found = found || shape == supported
		}
		if !found {
			panic(fmt.Sprintf("shape %d is not defined in this tree", shape))
		}
		out = append(out, shape)
	}
	return out
}
