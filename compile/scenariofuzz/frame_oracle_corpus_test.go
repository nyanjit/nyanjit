//go:build (linux || (darwin && arm64)) && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package scenariofuzz

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irconform"
	"github.com/nyanjit/nyanjit/instrument/workload"
	"github.com/nyanjit/nyanjit/ir"
)

type frameProgram struct {
	name   string
	p      *ir.SealedProgram
	floats bool
	// goABI: the program may take abi.Go (no float words, no C-only
	// operations).
	goABI bool
}

// frameEdgePrograms are hand-built frame shapes: frames of every size
// class (with stack probes above 4 KiB), callee-saved registers live
// across calls, early returns, tail calls, checkpoints and Resume, frame
// values and switches.
func frameEdgePrograms(t *testing.T) []frameProgram {
	var out []frameProgram
	add := func(name string, goABI bool, build func(b *n.Builder)) {
		b := n.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, frameProgram{name: "edge/" + name, p: p, goABI: goABI})
	}
	calls := func(live int, tail bool) func(*n.Builder) {
		return func(b *n.Builder) {
			x, p, callee := b.Param(), b.ParamNative(), b.ParamNative()
			early := b.NewLabel()
			b.Branch(b.IsZero(x), early)
			vs := make([]n.Value, live)
			for k := range vs {
				vs[k] = b.LoadBits(b.Add(p, b.ConstNative(uint64(8*k))), 64)
			}
			s := b.CallC(callee, x)
			for k, v := range vs {
				s = b.Add(b.ShiftLeft(s, uint8(k%5+1)), v)
			}
			if tail {
				b.TailCallC(callee, s)
			} else {
				b.Return(s)
			}
			b.Bind(early)
			b.Return(b.Add(x, b.Const(1)))
		}
	}
	for _, live := range []int{0, 1, 4, 12, 40, 70, 300, 600, 1100} {
		add(fmt.Sprintf("calls/%d", live), false, calls(live, false))
		add(fmt.Sprintf("tail/%d", live), false, calls(live, true))
	}
	// StackData embeds the host pointer width. These byte arrays have
	// target-independent layouts, so use a native stack address in IR.
	for _, area := range []struct{ size, mask int }{{16, 15}, {5000, 1023}, {65536, 4095}} {
		b := n.NewBuilder()
		x, callee := b.Param(), b.ParamNative()
		fail := b.NewLabel()
		index := b.CastNative(b.And(x, b.Const(uint64(area.mask))))
		address := b.IndexedAddress(b.Symbol("area"), index, b.ConstNative(uint64(area.size)), 1, fail)
		r := b.Add(x, b.CastUnsigned(b.LoadBits(address, 8), 64))
		b.Return(b.Add(r, b.CallC(callee, r)))
		b.Bind(fail)
		b.Return(b.Const(0))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		raw := p.Clone()
		raw.StackAreas = []ir.StackArea{{Bytes: area.size, Align: 1}}
		for i := range raw.Instructions {
			ins := &raw.Instructions[i]
			if ins.Op == ir.OpConst && ins.Symbol == "area" {
				ins.Op, ins.Symbol = ir.OpStackAddress, ""
			}
		}
		p, err = ir.SealOwned(raw)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, frameProgram{name: fmt.Sprintf("edge/area/%d", area.size), p: p})
	}
	add("checkpoint", false, func(b *n.Builder) {
		record, value, top, entry := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
		k := b.CastNative(b.LoadBits(b.ConstNative(0x1000), 64))
		returned := b.Checkpoint(record, k)
		b.CheckpointStart(record, top, entry, k)
		second := b.NewLabel()
		b.Branch(b.CompareImmediate(returned, ir.BranchNotEqual, 0), second)
		b.Resume(record, value, k)
		b.Bind(second)
		b.Return(returned)
	})
	add("checkpoint-calls", false, func(b *n.Builder) {
		record, callee := b.ParamNative(), b.ParamNative()
		k := b.CastNative(b.LoadBits(b.ConstNative(0x1000), 64))
		vs := make([]n.Value, 6)
		for i := range vs {
			vs[i] = b.LoadBits(b.Add(record, b.ConstNative(uint64(64+8*i))), 64)
		}
		returned := b.Checkpoint(record, k)
		s := b.CallC(callee, returned)
		for _, v := range vs {
			s = b.Add(s, v)
		}
		b.Return(s)
	})
	add("resume-only", false, func(b *n.Builder) {
		record, value := b.ParamNative(), b.ParamNative()
		b.Resume(record, value, b.CastNative(b.LoadBits(b.ConstNative(0x1000), 64)))
	})
	add("frame-values", false, func(b *n.Builder) {
		callee := b.ParamNative()
		r := b.CallC(callee, b.ReturnAddress())
		b.Return(b.Add(b.CastNative(r), b.FrameAddress()))
	})
	add("switch", true, func(b *n.Builder) {
		x := b.Param()
		cases := make([]n.Label, 9)
		for i := range cases {
			cases[i] = b.NewLabel()
		}
		other := b.NewLabel()
		b.Switch(x, cases, other)
		for i, c := range cases {
			b.Bind(c)
			b.Return(b.Const(uint64(i * 7)))
		}
		b.Bind(other)
		b.Return(b.Const(99))
	})
	// Jump tables in framed code: a dense switch whose cases call, and
	// one in a loop whose Vars give its edges stubs. A large table spans
	// several of the engine's data records.
	add("switch-calls", false, func(b *n.Builder) {
		x, callee := b.ParamNative(), b.ParamNative()
		cases := make([]n.Label, 12)
		for i := range cases {
			cases[i] = b.NewLabel()
		}
		other := b.NewLabel()
		b.Switch(x, cases, other)
		for i, c := range cases {
			b.Bind(c)
			b.Return(b.Add(b.CallC(callee, b.ConstNative(uint64(i))), b.CastUnsigned(x, 64)))
		}
		b.Bind(other)
		b.Return(b.CastUnsigned(x, 64))
	})
	add("switch-large", true, func(b *n.Builder) {
		x := b.Param()
		targets := make([]n.Label, 40)
		for i := range targets {
			targets[i] = b.NewLabel()
		}
		cases := make([]n.Label, 300)
		for i := range cases {
			cases[i] = targets[(i*7)%len(targets)]
		}
		other := b.NewLabel()
		b.Switch(b.CastUnsigned(x, 32), cases, other)
		for i, c := range targets {
			b.Bind(c)
			b.Return(b.Const(uint64(i * 3)))
		}
		b.Bind(other)
		b.Return(b.Const(1))
	})
	add("switch-loop", true, func(b *n.Builder) {
		p, iters := b.ParamNative(), b.Param()
		acc, i := b.Var(b.Const(1)), b.Var(b.Const(0))
		head, next, other, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(head)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, iters), done)
		op := b.CastUnsigned(b.Load8(b.Add(p, b.CastNative(b.And(b.Get(i), b.Const(255))))), 32)
		cases := make([]n.Label, 16)
		for k := range cases {
			cases[k] = b.NewLabel()
		}
		b.Switch(op, cases, other)
		for k, c := range cases {
			b.Bind(c)
			b.Set(acc, b.Add(b.Mul(b.Get(acc), b.Const(31)), b.Const(uint64(k))))
			b.Jump(next)
		}
		b.Bind(other)
		b.Set(acc, b.Xor(b.Get(acc), b.Const(5)))
		b.Bind(next)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(head)
		b.Bind(done)
		b.Return(b.Get(acc))
	})
	add("vector-call", false, func(b *n.Builder) {
		p, callee := b.ParamNative(), b.ParamNative()
		v := b.VLoad(ir.Vec(2, 64), p)
		vs := make([]n.Value, 12)
		for k := range vs {
			vs[k] = b.LoadBits(b.Add(p, b.ConstNative(uint64(16+8*k))), 64)
		}
		r := b.CallC(callee, b.ExtractLane(v, 0))
		for k, x := range vs {
			r = b.Add(b.ShiftLeft(r, uint8(k%5+1)), x)
		}
		b.Return(b.Add(r, b.ExtractLane(v, 1)))
	})
	return out
}

func frameCorpus(t *testing.T) []frameProgram {
	out := frameEdgePrograms(t)
	for _, c := range irconform.Cases() {
		p, err := c.Build()
		if err != nil {
			continue
		}
		if len(c.Signature.Params) != 0 || len(c.Signature.Results) != 0 {
			q := p.Clone()
			q.Signature = c.Signature.Clone()
			if p, err = ir.SealOwned(q); err != nil {
				t.Fatal(err)
			}
		}
		out = append(out, frameProgram{name: "conf/" + c.Name, p: p, floats: frameFloatWord(p.Signature()), goABI: !frameFloatWord(p.Signature())})
	}
	for _, w := range workload.All() {
		sizes := []int{w.Size}
		if w.Size > 4 {
			sizes = append(sizes, w.Size/4)
		}
		for _, size := range sizes {
			out = append(out, frameProgram{name: fmt.Sprintf("wl/%s/%d", w.Name, size), p: w.Build(size), goABI: true})
		}
	}
	// FRAMEORACLE_FULL=1 takes six scenario seeds, FRAMEORACLE_SEEDS any
	// number.
	seeds := 2
	if testing.Short() {
		seeds = 1
	}
	if frameOracleFull() {
		seeds = 6
	}
	if v := os.Getenv("FRAMEORACLE_SEEDS"); v != "" {
		if _, err := fmt.Sscan(v, &seeds); err != nil {
			t.Fatalf("FRAMEORACLE_SEEDS %q: %v", v, err)
		}
	}
	// Scenario builders enforce the host C ABI before cross-lowering.
	// Keep an eight-word C call in the corpus even on a six-word host
	// by constructing it directly in IR for targets that support it.
	arities := []int{6, 8}
	if abi.MaxArguments() < 8 {
		arities = arities[:1]
		raw := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: ir.NativeWidth}}}
		args := []int{0}
		for i := 1; i <= 8; i++ {
			raw.Instructions = append(raw.Instructions, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: uint64(i)})
			args = append(args, i)
		}
		raw.Result = len(raw.Instructions)
		raw.Instructions = append(raw.Instructions, ir.Instruction{Op: ir.OpCallC, Args: args})
		p, err := ir.SealOwned(raw)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, frameProgram{name: "scenario/call/arity8", p: p})
	}
	for seed := int64(0); seed < int64(seeds); seed++ {
		for _, shape := range []int{6, 7, 8, 15, 16, 17, 18, 19, 20, 21} {
			for _, arity := range arities {
				widths := scenarioWidths(arity, shape == 7 && seed%2 == 0)
				env := scenarioEnv{targets: [2]uint64{0x1000, 0x2000}, widths: [2][]uint8{scenarioWidths(6, false), widths}}
				if shape == 16 {
					env.widths[0] = widths
				}
				if shape == 7 && seed%5 == 0 {
					env.floats[1] = fArg(2) | fArg(4)
				}
				p, _, err := scenarioProgram(shape, seed, 400, env)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, frameProgram{name: fmt.Sprintf("scenario/%d/%d/arity%d", shape, seed, arity), p: p})
			}
		}
	}
	return out
}

type frameConfig struct {
	name          string
	harden, align bool
	f             compile.Func
}

func frameConfigs(arch string) []frameConfig {
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}
	cfgs := []frameConfig{
		{name: "ext/C", f: compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: stack}},
		{name: "ext/C/Harden", f: compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: stack, Harden: true}},
		{name: "ext/C/Align", align: true, f: compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: stack}},
		{name: "ext/Go", f: compile.Func{ABI: abi.Go, Context: compile.ContextExternal, Stack: stack}},
		{name: "ext/C/NoUse", f: compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackNoUse}}},
	}
	if arch == runtime.GOARCH {
		cfgs = append(cfgs, frameConfig{name: "foreign/C", f: compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: stack}})
	}
	if !frameOracleFull() {
		// Hardening and loop alignment only move code; a default run
		// keeps the frame shapes.
		cfgs = slices.DeleteFunc(cfgs, func(c frameConfig) bool { return c.name == "ext/C/Harden" || c.name == "ext/C/Align" })
	}
	return cfgs
}

// frameOracleFull reports FRAMEORACLE_FULL=1: every config and six scenario
// seeds, as the acceptance run took.
func frameOracleFull() bool { return os.Getenv("FRAMEORACLE_FULL") == "1" }

// frameCode links u's code at a fixed base, every symbol bound to a
// distinct address.
func frameCode(u *compile.Unit) ([]byte, error) {
	tpl, err := u.Template()
	if err != nil {
		return nil, err
	}
	symbols := execution.Symbols{}
	for k, r := range tpl.Relocations() {
		if r.Symbol != "" {
			symbols[r.Symbol] = 0x7f0000100000 + uint64(k)*0x1000
		}
	}
	return tpl.LinkAt(symbols, 0x400000)
}

type frameStats struct {
	units, boundaries, rows, undefined, skipped, lowerErr, unsupported int
	// checkpoints counts the checkpoint edge programs lowered where
	// checkpoints are allowed: every target from any host, since their
	// operands are native.
	checkpoints int
	failures    []string
}

// frameCheckpointProgram reports whether name is an edge program with
// checkpoint operations.
func frameCheckpointProgram(name string) bool {
	return strings.HasPrefix(name, "edge/checkpoint") || name == "edge/resume-only"
}

// runFrameOracle checks every program of the corpus under every config at
// tier on arch.
func runFrameOracle(t *testing.T, arch string, tier compile.Tier, programs []frameProgram, st *frameStats) {
	spec := compile.TargetSpec{Architecture: arch, Tier: tier}
	for _, cfg := range frameConfigs(arch) {
		s := spec
		if cfg.align {
			s.LoopAlignment = 32
		}
		target, err := compile.NewTarget(s)
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		for _, pr := range programs {
			if cfg.f.ABI == abi.Go && !pr.goABI {
				continue
			}
			if only := os.Getenv("FRAMEORACLE_ONLY"); only != "" && !strings.HasPrefix(pr.name, only) {
				continue
			}
			key := fmt.Sprintf("%s|%d|%s|%s", arch, tier, pr.name, cfg.name)
			u, err := compile.Lower(target, pr.p, cfg.f)
			checkpointsAllowed := cfg.f.ABI == abi.C && cfg.f.Stack.Practice == abi.StackPlatform
			if err != nil {
				if frameCheckpointProgram(pr.name) && checkpointsAllowed {
					st.failures = append(st.failures, fmt.Sprintf("%s: a checkpoint program does not lower: %v", key, err))
				}
				st.lowerErr++
				continue
			}
			if frameCheckpointProgram(pr.name) {
				st.checkpoints++
			}
			ft, err := u.FrameTable()
			if err != nil {
				// A workspace that keeps callee-saved registers has no table.
				if cfg.f.Stack.Practice == abi.StackNoUse && errors.Is(err, compile.ErrUnsupported) {
					st.unsupported++
					continue
				}
				st.failures = append(st.failures, fmt.Sprintf("%s: FrameTable: %v", key, err))
				continue
			}
			code, err := frameCode(u)
			if err != nil {
				st.skipped++
				continue
			}
			res, err := checkFrameTable(arch, code, ft, cfg.f.ABI == abi.Go)
			st.units++
			st.rows += len(ft.Rows)
			if res != nil {
				st.boundaries += res.boundaries
				for _, r := range ft.Rows {
					if r.Undefined {
						st.undefined++
					}
				}
			}
			if err != nil {
				listing, _ := u.Listing()
				msg := fmt.Sprintf("%s:\n%v", key, err)
				if len(st.failures) < 3 {
					msg += "\n" + frameRowsText(ft) + listing
				}
				st.failures = append(st.failures, msg)
			}
		}
	}
}

func frameRowsText(ft compile.FrameTable) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CodeBytes %#x\n", ft.CodeBytes)
	for _, r := range ft.Rows {
		if r.Undefined {
			fmt.Fprintf(&b, "  %04x undefined\n", r.Offset)
			continue
		}
		fmt.Fprintf(&b, "  %04x cfa r%d%+d %v\n", r.Offset, r.CFARegister, r.CFAOffset, r.Saved)
	}
	return b.String()
}

var frameArchs = []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"}

// TestFrameTableOracle checks Unit.FrameTable against the decoded code of
// the conformance corpus, the workloads, the scenario shapes and the edge
// programs, at both tiers on all six targets (FRAMEORACLE_ARCH,
// FRAMEORACLE_TIERS and FRAMEORACLE_ONLY narrow it; FRAMEORACLE_FULL=1
// adds the hardened and loop-aligned configs and more scenario seeds). TestFrameTableOracleSSA runs it again with
// the SSA pipeline forced at TierOptimized.
func TestFrameTableOracle(t *testing.T) {
	archs := frameArchs
	if s := os.Getenv("FRAMEORACLE_ARCH"); s != "" {
		archs = strings.Split(s, ",")
	}
	tiers := []compile.Tier{compile.TierBaseline, compile.TierOptimized}
	if os.Getenv("FRAMEORACLE_TIERS") == "optimized" {
		tiers = tiers[1:]
	}
	programs := frameCorpus(t)
	for _, arch := range archs {
		for _, tier := range tiers {
			var st frameStats
			runFrameOracle(t, arch, tier, programs, &st)
			t.Logf("%s tier %d: %d units, %d boundaries, %d rows (%d Undefined), %d not lowered, %d not linked, %d workspace saves refused, %d checkpoint units, %d failures",
				arch, tier, st.units, st.boundaries, st.rows, st.undefined, st.lowerErr, st.skipped, st.unsupported, st.checkpoints, len(st.failures))
			if st.checkpoints == 0 && os.Getenv("FRAMEORACLE_ONLY") == "" {
				t.Errorf("%s tier %d: no checkpoint program lowered", arch, tier)
			}
			sort.Strings(st.failures)
			for k, f := range st.failures {
				if k == 6 {
					t.Errorf("%s tier %d: %d more failures", arch, tier, len(st.failures)-k)
					break
				}
				t.Errorf("%s", f)
			}
			if st.units == 0 {
				t.Errorf("%s tier %d: no units", arch, tier)
			}
		}
	}
}

// TestFrameTableOracleSSA runs TestFrameTableOracle at TierOptimized with
// every program taking the SSA pipeline (NYANJIT_INTERNAL_OPTIMIZED=ssa,
// read when the package initializes, so in a child process).
func TestFrameTableOracleSSA(t *testing.T) {
	if os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
		t.Skip("the child runs TestFrameTableOracle")
	}
	args := []string{"-test.run", "^TestFrameTableOracle$", "-test.v"}
	if testing.Short() {
		args = append(args, "-test.short")
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "NYANJIT_INTERNAL_OPTIMIZED=ssa", "FRAMEORACLE_TIERS=optimized")
	out, err := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, " units, ") {
			t.Log(strings.TrimSpace(line))
		}
	}
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// frameFloatWord reports a float word in sig, which abi.Go entries refuse.
func frameFloatWord(sig abi.Signature) bool {
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			if w.Kind == abi.WordFloat {
				return true
			}
		}
	}
	return false
}
