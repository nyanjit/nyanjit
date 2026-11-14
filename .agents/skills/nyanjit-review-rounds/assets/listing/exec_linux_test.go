//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64 || 386)

package scenariofuzz

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

var leafK = []uint64{0x9E37, 0x85EB, 0xC2B2, 0x1F3D}

func formula(args []uint64) uint64 {
	r := uint64(0x1234567)
	for i, a := range args {
		r += a * leafK[i]
	}
	return r
}

//go:noinline
func goCallee0() uint64 { return 0x1234567 }

//go:noinline
func goCallee1(a uint64) uint64 { return 0x1234567 + a*0x9E37 }

//go:noinline
func goCallee2(a, b uint64) uint64 { return 0x1234567 + a*0x9E37 + b*0x85EB }

//go:noinline
func goCallee3(a, b, c uint64) uint64 { return 0x1234567 + a*0x9E37 + b*0x85EB + c*0xC2B2 }

var (
	envOnce sync.Once
	theEnv  Env
	envErr  error
	keep    []*execution.Code
)

// buildLeaf compiles a C leaf taking arity 64-bit arguments and returning
// formula(args); its busy work clobbers many integer and FP registers and
// cancels out.
func buildLeaf(arity int) (uint64, error) {
	b := n.NewBuilder()
	var args []n.Value
	for i := 0; i < arity; i++ {
		args = append(args, b.Param())
	}
	seed := b.Const(0x5151)
	if arity > 0 {
		seed = args[0]
	}
	r := b.Const(0x1234567)
	for i, a := range args {
		r = b.Add(r, b.Mul(a, b.Const(leafK[i])))
	}
	var xs []n.Value
	for i := 0; i < 24; i++ {
		xs = append(xs, b.Add(b.Mul(seed, b.Const(uint64(i+3))), b.Const(uint64(i)*77)))
	}
	var fs []n.Value
	for i := 0; i < 20; i++ {
		f := b.FFromSigned(b.And(xs[i], b.Const(0xffff)), 64)
		fs = append(fs, b.FMul(f, b.Float64(1.5+float64(i))))
	}
	s1, s2 := xs[0], xs[len(xs)-1]
	for i := 1; i < len(xs); i++ {
		s1 = b.Xor(s1, xs[i])
		s2 = b.Xor(s2, xs[len(xs)-1-i])
	}
	f1, f2 := fs[0], fs[len(fs)-1]
	for i := 1; i < len(fs); i++ {
		f1 = b.Xor(f1, fs[i])
		f2 = b.Xor(f2, fs[len(fs)-1-i])
	}
	r = b.Xor(r, b.Xor(b.Xor(s1, s2), b.Xor(f1, f2)))
	b.Return(r)
	p, err := b.Finish()
	if err != nil {
		return 0, err
	}
	c, err := n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
	if err != nil {
		return 0, err
	}
	keep = append(keep, c)
	a, err := c.EntryAddress()
	return uint64(a), err
}

func getEnv() (Env, error) {
	envOnce.Do(func() {
		for i := 0; i <= 4; i++ {
			a, err := buildLeaf(i)
			if err != nil {
				envErr = fmt.Errorf("leaf %d: %w", i, err)
				return
			}
			theEnv.Leaf[i] = a
		}
		for i, f := range []any{goCallee0, goCallee1, goCallee2, goCallee3} {
			theEnv.GoFn[i] = uint64(reflect.ValueOf(f).Pointer())
		}
	})
	return theEnv, envErr
}

func hostSyscall(c irinterp.Call) (uint64, error) {
	var a [6]uintptr
	for i, x := range c.Args {
		a[i] = uintptr(x)
	}
	r, _, errno := syscall.RawSyscall6(uintptr(c.Target), a[0], a[1], a[2], a[3], a[4], a[5])
	if errno != 0 {
		return -uint64(errno), nil
	}
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return uint64(int64(int32(r))), nil
	}
	return uint64(r), nil
}

func callOracle(c irinterp.Call) (uint64, error) {
	switch c.Op {
	case ir.OpSyscall:
		return hostSyscall(c)
	case ir.OpCallC, ir.OpCallGo:
		if unsafe.Sizeof(uintptr(0)) == 4 {
			// leaves and Go callees see 64-bit arguments either way
		}
		return formula(c.Args), nil
	}
	return 0, irinterp.ErrUnsupported
}

type execCfg struct {
	name string
	f    compile.Func
	spec compile.TargetSpec
}

var baselineCPU = map[string]string{
	"amd64": "x86-64-v1", "386": "i686", "arm64": "armv8.0-a", "loong64": "la64v1.0", "ppc64le": "power8", "riscv64": "rv64gc",
}

func execConfigs(m Meta) []execCfg {
	plat := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}
	zero := compile.TargetSpec{CPU: abi.CPUProfile{Level: baselineCPU[runtime.GOARCH]}}
	var cs []execCfg
	add := func(name string, f compile.Func) {
		cs = append(cs, execCfg{name: name, f: f})
		cs = append(cs, execCfg{name: name + "/zcpu", f: f, spec: zero})
	}
	ctx := compile.ContextNative
	if m.HasSyscall {
		ctx = compile.ContextExternal
	} else if m.HasCall {
		ctx = compile.ContextForeign
	}
	if os.Getenv("ZZFOREIGN") == "1" && !m.HasSyscall {
		ctx = compile.ContextForeign
	}
	if ctx == compile.ContextForeign {
		plat.BytesAvailable = 1 << 16
	}
	if !m.HasGo {
		add("C/Plat", compile.Func{ABI: abi.C, Stack: plat, Context: ctx})
		add("C/Plat/Harden", compile.Func{ABI: abi.C, Stack: plat, Context: ctx, Harden: true})
		add("C/Plat/Compact", compile.Func{ABI: abi.C, Stack: plat, Context: ctx, PreferCompactLoops: true})
		gctx := ctx
		if ctx == compile.ContextForeign {
			gctx = compile.ContextExternal
			add("C/Plat/Ext", compile.Func{ABI: abi.C, Stack: plat, Context: gctx})
		}
		if m.HasTail > 0 {
			return cs
		}
		add("Go/Plat", compile.Func{ABI: abi.Go, Stack: plat, Context: gctx})
		if ctx != compile.ContextForeign {
			add("C/NoUse", compile.Func{ABI: abi.C, Context: ctx})
		}
	}
	// Go calls run only through GM/Go below: an external unit mapped here has no
	// registered frame, so a Go callee that is preempted, runs a GC or grows its
	// stack cannot unwind through it (rvcrash-20261112/report.txt).
	if os.Getenv("ZZMANAGED") != "0" {
		gm := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}
		add("GM/Go", compile.Func{ABI: abi.Go, Stack: gm, Context: compile.ContextGoManaged, AssumePointerFree: true})
		add("GM/C", compile.Func{ABI: abi.C, Stack: gm, Context: compile.ContextGoManaged, AssumePointerFree: true})
	}
	if os.Getenv("ZZBASE") == "1" {
		var bs []execCfg
		for _, c := range cs {
			c.name = "B/" + c.name
			c.spec.Tier = compile.TierBaseline
			bs = append(bs, c)
		}
		cs = append(cs, bs...)
	}
	return cs
}

func externalCode(template *execution.Template) (*execution.Code, error) {
	code, err := template.Bytes(nil)
	if err != nil {
		return nil, err
	}
	r := template.Report()
	words := 0
	for _, location := range r.ArgumentLocations() {
		words += len(location.Words)
	}
	return execution.NewCode(code, execution.CodeOptions{
		ABI: r.ABI(), Arity: len(r.ArgumentLocations()), ArgumentWords: words, ResultWords: r.ResultWords(),
		WorkspaceBytes: r.WorkspaceBytes(), StackBytes: r.StackBytes() + r.CallStackBytes(), Floats: r.Floats(),
	}, nil)
}

func compileFor(p *ir.SealedProgram, c execCfg) (code *execution.Code, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("PANIC: %v\n%s", r, debug.Stack())
		}
	}()
	if c.f.Context == compile.ContextExternal {
		t, err := compile.NewTarget(c.spec)
		if err != nil {
			return nil, err
		}
		u, err := compile.Lower(t, p, c.f)
		if err != nil {
			return nil, err
		}
		tpl, err := u.Template()
		if err != nil {
			return nil, err
		}
		return externalCode(tpl)
	}
	return n.Compile(p, c.spec, c.f)
}

// skippable reports compile errors that are legitimate refusals.
func skippable(err error, c execCfg) bool {
	s := err.Error()
	switch {
	case errors.Is(err, compile.ErrStackRequired), errors.Is(err, compile.ErrCPUUnsupported):
		return true
	case errors.Is(err, compile.ErrUnsupported) && (c.f.Harden || c.spec.Tier == compile.TierBaseline || c.f.Context == compile.ContextGoManaged):
		return true
	case errors.Is(err, compile.ErrBackendLimit) && (strings.Contains(s, "stack") || strings.Contains(s, "frame") || strings.Contains(s, "registration") || c.f.Context == compile.ContextGoManaged):
		return true
	case strings.Contains(s, "spill storage needs"):
		// a LimitSpillWords refusal, counted among the skips by reason
		return true
	case strings.Contains(s, "code base is required"):
		return true
	case strings.Contains(s, "registration") || strings.Contains(s, "goregister") ||
		c.f.Context == compile.ContextGoManaged && strings.Contains(s, "external execution boundary"):
		return true
	}
	return false
}

type tally struct {
	programs, compiled, skipped, runs, mismatches, errors, oracleSkips int
	skipReasons                                                        map[string]int
}

func knobPreset(name string) Knobs {
	k := Knobs{MaxSlots: 16, MaxBlocks: 40}
	for _, f := range strings.Split(name, "+") {
		switch f {
		case "calls":
			k.Calls = true
		case "sys":
			k.Syscalls = true
		case "go":
			k.GoCalls = true
		case "vars":
			k.Vars = true
		case "wide":
			k.WideVars = true
		case "fp":
			k.FP = true
		case "narrow":
			k.Narrow = true
		case "switch":
			k.Switch = true
		case "big":
			k.MaxSlots, k.MaxBlocks = 34, 70
		case "tail":
			k.Tail = true
		case "ret":
			k.EarlyReturn = true
		case "small":
			k.MaxSlots, k.MaxBlocks = 6, 14
		}
	}
	return k
}

func envRange(name string, a, b int64) (int64, int64) {
	if s := os.Getenv(name); s != "" {
		parts := strings.Split(s, ":")
		x, _ := strconv.ParseInt(parts[0], 0, 64)
		y, _ := strconv.ParseInt(parts[1], 0, 64)
		return x, y
	}
	return a, b
}

// TestZZExec compiles generated programs for the host and compares every
// input's native result with irinterp.
// ZZSEEDS=a:b ZZPRESETS=p1,p2 ZZINPUTS=200 ZZLOG=file
func TestZZExec(t *testing.T) {
	if os.Getenv("ZZSEEDS") == "" {
		t.Skip("ZZSEEDS unset")
	}
	env, err := getEnv()
	if err != nil {
		t.Fatal(err)
	}
	from, to := envRange("ZZSEEDS", 0, 10)
	ninputs := 200
	if s := os.Getenv("ZZINPUTS"); s != "" {
		ninputs, _ = strconv.Atoi(s)
	}
	presets := strings.Split(os.Getenv("ZZPRESETS"), ",")
	var logw *bufio.Writer
	var logf *os.File
	if path := os.Getenv("ZZLOG"); path != "" {
		logf, err = os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer logf.Close()
		logw = bufio.NewWriter(logf)
		defer logw.Flush()
	}
	note := func(format string, args ...any) {
		if logw != nil {
			fmt.Fprintf(logw, format+"\n", args...)
			logw.Flush()
			logf.Sync()
		}
	}
	tl := tally{skipReasons: map[string]int{}}
	perCfg := map[string]*[3]int{} // runs, mismatches, compiled
	maxFail := 40
	for seed := from; seed < to; seed++ {
		for _, preset := range presets {
			k := knobPreset(preset)
			pseed := seed*131 + int64(len(preset))*7919 + int64(preset[0])
			p, m, err := Generate(pseed, env, k)
			if err != nil {
				t.Errorf("seed %d %s: generate: %v", seed, preset, err)
				continue
			}
			tl.programs++
			inputs := Inputs(pseed, ninputs)
			want := make([]irinterp.Result, len(inputs))
			wantErr := make([]error, len(inputs))
			for i, in := range inputs {
				want[i], wantErr[i] = irinterp.Run(p, in, &irinterp.Options{Call: callOracle})
			}
			for _, c := range execConfigs(m) {
				note("START %d %s %s", seed, preset, c.name)
				code, err := compileFor(p, c)
				if err != nil {
					if skippable(err, c) {
						tl.skipped++
						key := c.name + ": " + firstLine(err.Error())
						if len(key) > 140 {
							key = key[:140]
						}
						tl.skipReasons[key]++
						continue
					}
					tl.errors++
					t.Errorf("seed %d %s %s: compile: %v", seed, preset, c.name, firstLine(err.Error()))
					note("ERROR %d %s %s %v", seed, preset, c.name, err)
					continue
				}
				tl.compiled++
				pc := perCfg[c.name]
				if pc == nil {
					pc = &[3]int{}
					perCfg[c.name] = pc
				}
				pc[2]++
				bad := 0
				for i, in := range inputs {
					if wantErr[i] != nil {
						tl.oracleSkips++
						continue
					}
					words := make([]any, len(in))
					for j, x := range in {
						words[j] = x
					}
					lo, hi, err := code.CallPair(execution.Words(words...)...)
					tl.runs++
					pc[0]++
					if err != nil {
						tl.errors++
						t.Errorf("seed %d %s %s: call: %v", seed, preset, c.name, err)
						break
					}
					glo, ghi := uint64(lo), uint64(hi)
					if unsafe.Sizeof(uintptr(0)) == 4 {
						glo, ghi = execution.Wide(lo, hi), 0
					}
					if !want[i].Matches(glo, ghi) {
						tl.mismatches++
						pc[1]++
						bad++
						if bad <= 2 {
							t.Errorf("MISMATCH seed %d preset %s cfg %s input %#x: got %#x want %v", seed, preset, c.name, in, glo, want[i])
							note("MISMATCH %d %s %s %#x got %#x want %v", seed, preset, c.name, in, glo, want[i])
						}
					}
				}
				if c.f.Context != compile.ContextGoManaged {
					code.Close()
				}
				if tl.mismatches+tl.errors > maxFail {
					t.Fatalf("too many failures")
				}
			}
		}
	}
	t.Logf("programs %d compiled %d skipped %d runs %d mismatches %d errors %d oracle-skips %d", tl.programs, tl.compiled, tl.skipped, tl.runs, tl.mismatches, tl.errors, tl.oracleSkips)
	note("SUMMARY programs %d compiled %d skipped %d runs %d mismatches %d errors %d oracle-skips %d", tl.programs, tl.compiled, tl.skipped, tl.runs, tl.mismatches, tl.errors, tl.oracleSkips)
	for name, pc := range perCfg {
		note("CFG %s units %d runs %d mismatches %d", name, pc[2], pc[0], pc[1])
	}
	for r, c := range tl.skipReasons {
		note("SKIP %d %s", c, r)
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
