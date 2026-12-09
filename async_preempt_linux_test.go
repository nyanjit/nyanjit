//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)

package nyanjit_test

// Async-safe scopes (builder.AsyncSafe, ir.ScopeExit.AsyncSafe) under the
// Go runtime. Each scenario runs in a child process (this test binary
// again, TestAsyncChild) with a deadline, since a loop the runtime cannot
// preempt hangs the whole process: nyancc's reproducer (a call-free loop
// that waits for another goroutine under GOMAXPROCS(1), and one that a
// stop-the-world collection waits for under GOMAXPROCS(2)) must return when
// its scope is marked and hang when it is not (the control); the stress
// scenarios check that preemption preserves registers, vectors, stack-area
// addresses and frames. TestAsyncPreempt drives them on the host;
// scripts under QEMU run TestAsyncChild with the same environment.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// asyncEnv reads a child's setting.
func asyncEnv(name string) string { return os.Getenv("ASYNC_" + name) }

func asyncEnvInt(name string, def int) int {
	if n, err := strconv.Atoi(asyncEnv(name)); err == nil {
		return n
	}
	return def
}

// asyncFunc is the child's function: ContextGoManaged, Go ABI unless
// ASYNC_CABI, hardened with ASYNC_HARDEN.
func asyncFunc() compile.Func {
	f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	f.Harden = asyncEnv("HARDEN") != ""
	if asyncEnv("CABI") != "" {
		f.ABI = abi.C
	}
	return f
}

// asyncScope opens the loop's scope: async-safe with ASYNC_MARK=1, a plain
// scope otherwise, so that both variants lower the same program shape.
func asyncScope(b *nyanjit.Builder) {
	if asyncEnv("MARK") == "1" {
		b.Enter(builder.AsyncSafe)
	} else {
		b.Enter()
	}
}

// asyncBind lowers build at ASYNC_TIER from a Stream, or with
// ASYNC_SEALED from a sealed program, and binds it.
func asyncBind(t testing.TB, build func(b *nyanjit.Builder)) *execution.Code {
	t.Helper()
	code, err := asyncLower(build)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// asyncLower is asyncBind's work, returning its error.
func asyncLower(build func(b *nyanjit.Builder)) (*execution.Code, error) {
	tier := compile.TierBaseline
	if asyncEnv("TIER") == "optimized" {
		tier = compile.TierOptimized
	}
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		return nil, err
	}
	var u *compile.Unit
	if asyncEnv("SEALED") != "" {
		b := nyanjit.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			return nil, err
		}
		if u, err = compile.Lower(target, p, asyncFunc()); err != nil {
			return nil, err
		}
	} else {
		b := nyanjit.NewBuilderFor(target, asyncFunc())
		build(b)
		if u, err = b.Lower(); err != nil {
			return nil, err
		}
	}
	if asyncEnv("LISTING") != "" {
		if l, err := u.Listing(); err == nil {
			fmt.Fprintln(os.Stderr, l)
		}
	}
	tmpl, err := u.Template()
	if err != nil {
		return nil, err
	}
	return tmpl.Bind(nil)
}

// asyncTight is nyancc's reproducer, long tight(volatile long *flag) { long
// x = 0; while (!*flag) x++; return x; }, with the loop in its own scope.
// ASYNC_KERNEL=minmax also counts with a MaxUnsigned, and ASYNC_KERNEL=vector
// also adds to a vector Var: the engine leaves either program to the SSA
// pipeline at TierOptimized (vectors only on some targets).
func asyncTight(b *nyanjit.Builder) {
	flag := b.ParamNative()
	x := b.Var(b.ConstNative(0))
	var v nyanjit.Var
	kernel := asyncEnv("KERNEL")
	switch kernel {
	case "vector":
		v = b.Var(b.Splat(ir.Vec(2, 64), b.Const(3)))
	case "minmax":
		v = b.Var(b.Const(0))
	}
	asyncScope(b)
	l, done := b.NewLabel(), b.NewLabel()
	b.Bind(l)
	b.Branch(b.IsZero(b.Load64(flag)).Not(), done)
	next := b.Add(b.Get(x), b.ConstNative(1))
	switch kernel {
	case "minmax":
		b.Set(v, b.MaxUnsigned(b.Add(b.Get(v), b.Const(1)), b.Get(v)))
	case "vector":
		b.Set(v, b.Add(b.Get(v), b.Splat(ir.Vec(2, 64), b.Const(1))))
	}
	b.Set(x, next)
	b.Jump(l)
	b.Bind(done)
	b.Leave()
	switch kernel {
	case "vector":
		b.Return(b.Xor(b.Get(x), b.CastNative(b.ExtractLane(b.Get(v), 0))))
		return
	case "minmax":
		b.Return(b.Xor(b.Get(x), b.CastNative(b.Get(v))))
		return
	}
	b.Return(b.Get(x))
}

var asyncFlag int64

// asyncNative returns code as func(uintptr) uintptr: through Code.Call
// with ASYNC_CABI, else Code.Func.
func asyncNative(t testing.TB, code *execution.Code) func(uintptr) uintptr {
	if asyncEnv("CABI") != "" {
		return func(x uintptr) uintptr {
			r, err := code.Call(x)
			if err != nil {
				panic(err)
			}
			return r
		}
	}
	var fn func(uintptr) uintptr
	if err := code.Func(&fn); err != nil {
		// A 386 Go entry returns a native result in a 64-bit slot.
		var wide func(uintptr) uint64
		if err2 := code.Func(&wide); err2 != nil {
			t.Fatal(err, err2)
		}
		return func(x uintptr) uintptr { return uintptr(wide(x)) }
	}
	return fn
}

// asyncWide returns code, whose parameter and result are 64-bit, as
// func(uint64) uint64.
func asyncWide(t testing.TB, code *execution.Code) func(uint64) uint64 {
	if asyncEnv("CABI") != "" && unsafe.Sizeof(uintptr(0)) == 8 {
		return func(x uint64) uint64 {
			r, err := code.Call(uintptr(x))
			if err != nil {
				panic(err)
			}
			return uint64(r)
		}
	}
	if asyncEnv("CABI") != "" {
		// 386 cdecl: the parameter in two stack words, low first, and the
		// result in EDX:EAX.
		return func(x uint64) uint64 {
			lo, hi, err := code.CallPair(uintptr(x), uintptr(x>>32))
			if err != nil {
				panic(err)
			}
			return uint64(lo) | uint64(hi)<<32
		}
	}
	var fn func(uint64) uint64
	if err := code.Func(&fn); err != nil {
		t.Fatal(err)
	}
	return fn
}

// asyncScenarios are the child's scenarios, by ASYNC_SCENARIO.
var asyncScenarios = map[string]func(t *testing.T){
	"gmp1": func(t *testing.T) {
		// GOMAXPROCS(1): another goroutine sleeps, then sets the flag.
		runtime.GOMAXPROCS(1)
		fn := asyncNative(t, asyncBind(t, asyncTight))
		go func() {
			time.Sleep(20 * time.Millisecond)
			atomic.StoreInt64(&asyncFlag, 1)
		}()
		asyncCalling()
		start := time.Now()
		x := fn(uintptr(unsafe.Pointer(&asyncFlag)))
		fmt.Printf("RESULT gmp1 returned x=%d after %v\n", x, time.Since(start))
	},
	"gc2": func(t *testing.T) {
		// GOMAXPROCS(2): the loop runs on one P, runtime.GC() stops the
		// world, then the flag is set.
		runtime.GOMAXPROCS(2)
		fn := asyncNative(t, asyncBind(t, asyncTight))
		done := make(chan uintptr)
		asyncCalling()
		go func() { done <- fn(uintptr(unsafe.Pointer(&asyncFlag))) }()
		time.Sleep(10 * time.Millisecond)
		start := time.Now()
		runtime.GC()
		gc := time.Since(start)
		atomic.StoreInt64(&asyncFlag, 1)
		x := <-done
		fmt.Printf("RESULT gc2 GC took %v, loop returned x=%d\n", gc, x)
	},
	"regs":      asyncRegisters,
	"stackaddr": asyncStackAddress,
	"frames":    asyncFrames,
}

// TestAsyncChild runs the scenario ASYNC_SCENARIO names.
func TestAsyncChild(t *testing.T) {
	scenario := asyncEnv("SCENARIO")
	if scenario == "" {
		t.Skip("child of TestAsyncPreempt")
	}
	run := asyncScenarios[scenario]
	if run == nil {
		t.Fatalf("unknown scenario %q", scenario)
	}
	run(t)
}

// asyncCompetitor counts in a goroutine until stop is set: what it counts
// while a call runs under GOMAXPROCS(1) shows that the call was preempted.
func asyncCompetitor(stop *atomic.Bool, count *atomic.Int64, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			count.Add(1)
		}
	}()
}

// asyncRegisters keeps 16 integer, 8 float and 4 vector accumulators and a
// stack area's address live across a marked loop, under GOMAXPROCS(1) with
// a competing goroutine and a collection every millisecond, and checks the
// result against a Go model.
func asyncRegisters(t *testing.T) {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(1)
	const vars, fvars, vvars = 16, 8, 4
	vec := ir.Vec(2, 64)
	useVectors := asyncEnv("NOVEC") == ""
	code := asyncBind(t, func(b *nyanjit.Builder) {
		n := b.Param()
		area := nyanjit.StackData[[4]uint64](b)
		p := b.Var(area.Addr())
		i := b.Var(b.Const(0))
		a := make([]nyanjit.Var, vars)
		for k := range a {
			a[k] = b.Var(b.Const(uint64(k + 1)))
		}
		f := make([]nyanjit.Var, fvars)
		for k := range f {
			f[k] = b.Var(b.Float64(float64(k) + 0.5))
		}
		var v []nyanjit.Var
		if useVectors {
			v = make([]nyanjit.Var, vvars)
			for k := range v {
				v[k] = b.Var(b.Splat(vec, b.Const(uint64(k)*0x0101010101010101)))
			}
		}
		asyncScope(b)
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		for k := range a {
			b.Set(a[k], b.Add(b.Get(a[k]), b.Xor(b.Get(a[(k+1)%vars]), b.Get(i))))
		}
		for k := range f {
			b.Set(f[k], b.FAdd(b.FMul(b.Get(f[k]), b.Float64(0.999)), b.Get(f[(k+1)%fvars])))
		}
		for k := range v {
			b.Set(v[k], b.Add(b.Get(v[k]), b.Xor(b.Get(v[(k+1)%vvars]), b.Splat(vec, b.Get(i)))))
		}
		// The area: slot (i & 3) += i, through the address in the Var.
		slot := b.Add(b.Get(p), b.CastNative(b.ShiftLeft(b.And(b.Get(i), b.Const(3)), 3)))
		b.Store64(slot, b.Add(b.Load64(slot), b.Get(i)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		x := b.Get(a[0])
		for _, w := range a[1:] {
			x = b.Xor(x, b.Get(w))
		}
		for _, w := range f {
			x = b.Xor(x, b.FToSigned(b.Get(w), 64))
		}
		for _, w := range v {
			x = b.Xor(x, b.Xor(b.ExtractLane(b.Get(w), 0), b.RotateLeft(b.ExtractLane(b.Get(w), 1), 7)))
		}
		for k := range 4 {
			x = b.Xor(x, b.RotateLeft(area.At(fmt.Sprintf("[%d]", k)).Load(), uint8(13*k+1)))
		}
		b.Return(x)
	})
	model := func(n uint64) uint64 {
		var a [vars]uint64
		var f [fvars]float64
		var v [vvars][2]uint64
		var area [4]uint64
		for k := range a {
			a[k] = uint64(k + 1)
		}
		for k := range f {
			f[k] = float64(k) + 0.5
		}
		for k := range v {
			v[k] = [2]uint64{uint64(k) * 0x0101010101010101, uint64(k) * 0x0101010101010101}
		}
		for i := uint64(0); i < n; i++ {
			for k := range a {
				a[k] += a[(k+1)%vars] ^ i
			}
			for k := range f {
				f[k] = f[k]*0.999 + f[(k+1)%fvars]
			}
			if useVectors {
				for k := range v {
					for lane := range 2 {
						v[k][lane] += v[(k+1)%vvars][lane] ^ i
					}
				}
			}
			area[i&3] += i
		}
		x := a[0]
		for _, w := range a[1:] {
			x ^= w
		}
		for _, w := range f {
			if w != w || w >= 9.2e18 || w <= -9.2e18 {
				x ^= 1 << 63
			} else {
				x ^= uint64(int64(w))
			}
		}
		if useVectors {
			for _, w := range v {
				x ^= w[0] ^ (w[1]<<7 | w[1]>>57)
			}
		}
		for k := range 4 {
			r := uint(13*k + 1)
			x ^= area[k]<<r | area[k]>>(64-r)
		}
		return x
	}
	fn := asyncWide(t, code)
	var stop atomic.Bool
	var competitor atomic.Int64
	var wg sync.WaitGroup
	asyncCompetitor(&stop, &competitor, &wg)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			runtime.GC()
			time.Sleep(time.Millisecond)
		}
	}()
	n := uint64(asyncEnvInt("N", 30_000_000))
	runtime.Gosched()
	before := competitor.Load()
	asyncCalling()
	start := time.Now()
	got := fn(n)
	elapsed := time.Since(start)
	during := competitor.Load() - before
	stop.Store(true)
	wg.Wait()
	want := model(n)
	fmt.Printf("RESULT regs got=%#x want=%#x competitor-during=%d elapsed=%v\n", got, want, during, elapsed)
	if got != want {
		t.Fatalf("got %#x, want %#x", got, want)
	}
	if asyncEnv("MARK") == "1" && asyncEnv("EXPECT_PREEMPT") != "" && during == 0 {
		t.Fatalf("the loop was never preempted")
	}
}

// asyncGrowStack grows the goroutine stack by about depth KiB, then
// returns.
//
//go:noinline
func asyncGrowStack(depth int) byte {
	var pad [1024]byte
	pad[depth%1024] = byte(depth)
	if depth == 0 {
		return pad[0]
	}
	return asyncGrowStack(depth-1) + pad[depth%1024]
}

// asyncStackAddress keeps a stack area's address in a Var across a marked
// loop while the collector runs and goroutine stacks grow and shrink: an
// asynchronous stop must not move the frame under the address (a poll at
// a synchronous safe point did, 20 of 20 rounds, in poll-20261209).
func asyncStackAddress(t *testing.T) {
	runtime.GOMAXPROCS(2)
	code := asyncBind(t, func(b *nyanjit.Builder) {
		n := b.Param()
		area := nyanjit.StackData[[16]uint64](b)
		p := b.Var(area.Addr())
		i := b.Var(b.Const(0))
		asyncScope(b)
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		b.Store64(b.Get(p), b.Get(i))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(area.At("[0]").Load())
	})
	fn := asyncWide(t, code)
	var stop atomic.Bool
	go func() {
		for !stop.Load() {
			runtime.GC()
		}
	}()
	rounds, n := asyncEnvInt("ROUNDS", 10), uint64(asyncEnvInt("N", 50_000_000))
	bad := 0
	asyncCalling()
	for round := range rounds {
		res := make(chan uint64)
		go func() {
			asyncGrowStack(2048)
			res <- fn(n)
		}()
		if got := <-res; got != n-1 {
			bad++
			fmt.Printf("RESULT stackaddr round %d: got %d, want %d\n", round, got, n-1)
		}
	}
	stop.Store(true)
	fmt.Printf("RESULT stackaddr %d of %d rounds wrong\n", bad, rounds)
	if bad != 0 {
		t.Fatalf("%d of %d rounds wrong", bad, rounds)
	}
}

// asyncFrames calls a function with a stack area (ASYNC_AREA: small, a
// 256-byte frame; large, above 4080 bytes, whose arm64 leave takes several
// SP steps) and short marked loops millions of times while another P
// collects in a loop, so that preemption requests land in its prologue and
// epilogue too. It checks every result.
func asyncFrames(t *testing.T) {
	runtime.GOMAXPROCS(2)
	build := func(b *nyanjit.Builder, area nyanjit.Data, words uint64) {
		n := b.Param()
		i := b.Var(b.Const(0))
		j := b.Var(b.Const(2))
		asyncScope(b)
		// Fill the area above [1] with nonzero words, so that an unwinder
		// reading a return address from a stale SP finds junk.
		fill, l, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(fill)
		b.Branch(b.Compare(b.Get(j), ir.BranchAboveEqual, b.Const(words)), l)
		b.Store64(b.Add(area.Addr(), b.CastNative(b.ShiftLeft(b.Get(j), 3))), b.Add(b.Get(j), b.Const(0x5a5a0000)))
		b.Set(j, b.Add(b.Get(j), b.Const(1)))
		b.Jump(fill)
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		slot := area.At("[1]")
		slot.Store(b.Add(slot.Load(), b.Get(i)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Add(area.At("[1]").Load(), area.At("[0]").Load()))
	}
	code, err := asyncLower(func(b *nyanjit.Builder) {
		switch asyncEnv("AREA") {
		case "large":
			build(b, nyanjit.StackData[[600]uint64](b), 600)
		default:
			build(b, nyanjit.StackData[[20]uint64](b), 20)
		}
	})
	if errors.Is(err, compile.ErrBackendLimit) && asyncEnv("AREA") == "large" {
		// Without split prologues (nyanjit_no_split_prologue, other Go
		// releases) a managed frame stays within the nosplit allowance.
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	fn := asyncWide(t, code)
	var stop atomic.Bool
	var cycles atomic.Int64
	go func() {
		for !stop.Load() {
			runtime.GC()
			cycles.Add(1)
		}
	}()
	duration := time.Second
	if d, err := time.ParseDuration(asyncEnv("DURATION")); err == nil {
		duration = d
	}
	asyncCalling()
	deadline := time.Now().Add(duration)
	calls, bad := 0, 0
	for time.Now().Before(deadline) {
		for k := uint64(0); k < 1000; k++ {
			n := k % 8
			if got, want := fn(n), n*(n-1)/2; got != want {
				bad++
			}
			calls++
		}
	}
	stop.Store(true)
	fmt.Printf("RESULT frames calls=%d wrong=%d gc-cycles=%d\n", calls, bad, cycles.Load())
	if bad != 0 {
		t.Fatalf("%d wrong results", bad)
	}
}

// asyncCallingLine is what a child prints just before it calls the
// generated code, after its start-up and compilation, which take most of
// the time under emulation and load.
const asyncCallingLine = "ASYNC-CALLING"

func asyncCalling() { fmt.Println(asyncCallingLine) }

// asyncEmulated reports whether the test runs under QEMU user mode (the
// nyanjit-qemu runner exports QEMU_LD_PREFIX and QEMU_CPU, which QEMU
// passes to the guest).
func asyncEmulated() bool { return os.Getenv("QEMU_LD_PREFIX") != "" || os.Getenv("QEMU_CPU") != "" }

// asyncOutcome is how a child run ended.
type asyncOutcome struct {
	called   bool // it reached the call (asyncCallingLine)
	returned bool // it exited by itself
	err      error
	out      string
}

// asyncRun runs a child with env. It waits up to setup for the child to
// reach its call, then up to limit for it to exit, and kills it otherwise:
// the limits time the call itself, not the process start or compilation.
func asyncRun(t *testing.T, setup, limit time.Duration, env ...string) asyncOutcome {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAsyncChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), env...)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	var mu sync.Mutex
	var out strings.Builder
	called, read := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(read)
		var once sync.Once
		buf := make([]byte, 4096)
		var line []byte
		for {
			n, err := r.Read(buf)
			mu.Lock()
			out.Write(buf[:n])
			mu.Unlock()
			for _, c := range buf[:n] {
				if c != '\n' {
					line = append(line, c)
					continue
				}
				if string(line) == asyncCallingLine {
					once.Do(func() { close(called) })
				}
				line = line[:0]
			}
			if err != nil {
				return
			}
		}
	}()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	o := asyncOutcome{}
	finish := func() asyncOutcome {
		<-read
		r.Close()
		mu.Lock()
		o.out = out.String()
		mu.Unlock()
		return o
	}
	select {
	case o.err = <-waited:
		o.returned = true
		select {
		case <-called:
			o.called = true
		default:
		}
		return finish()
	case <-called:
		o.called = true
	case <-time.After(setup):
		_ = cmd.Process.Kill()
		<-waited
		return finish()
	}
	select {
	case o.err = <-waited:
		o.returned = true
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		<-waited
	}
	return finish()
}

func asyncResults(text string) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "RESULT") || strings.Contains(line, "fatal") || strings.Contains(line, "_test.go:") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// TestAsyncPreempt runs the scenarios on the host: marked, each must
// return and pass, from the baseline engine and from the SSA pipeline
// (NYANJIT_INTERNAL_OPTIMIZED=ssa forces it; programs with Min, Max or, on
// some targets, vector operations take it at TierOptimized); unmarked, the
// reproducer must hang (the control).
func TestAsyncPreempt(t *testing.T) {
	if asyncEnv("SCENARIO") != "" {
		t.Skip("parent only")
	}
	if v := runtime.Version(); v != "go1.27" && !strings.HasPrefix(v, "go1.27.") {
		t.Skip("async-safe scopes are ignored on " + v)
	}
	type run struct {
		name string
		env  []string
		hang bool // the control: must not return
		// harden: a Harden variant, refused on riscv64 and loong64.
		harden bool
	}
	const ssa = "NYANJIT_INTERNAL_OPTIMIZED=ssa"
	runs := []run{
		{"gmp1/baseline", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1"}, false, false},
		{"gmp1/optimized", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized"}, false, false},
		{"gmp1/sealed", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_SEALED=1"}, false, false},
		{"gmp1/sealed-optimized", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_SEALED=1", "ASYNC_TIER=optimized"}, false, false},
		{"gmp1/cabi", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_CABI=1"}, false, false},
		{"gmp1/harden", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_HARDEN=1"}, false, true},
		{"gc2/baseline", []string{"ASYNC_SCENARIO=gc2", "ASYNC_MARK=1"}, false, false},
		{"gc2/optimized", []string{"ASYNC_SCENARIO=gc2", "ASYNC_MARK=1", "ASYNC_TIER=optimized"}, false, false},
		{"gmp1/unmarked", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=0"}, true, false},
		{"gc2/unmarked", []string{"ASYNC_SCENARIO=gc2", "ASYNC_MARK=0", "ASYNC_TIER=optimized"}, true, false},
		{"gmp1/ssa", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized", ssa}, false, false},
		{"gmp1/ssa-sealed", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_SEALED=1", ssa}, false, false},
		{"gmp1/ssa-cabi", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_CABI=1", ssa}, false, false},
		{"gmp1/ssa-harden", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_HARDEN=1", ssa}, false, true},
		{"gc2/ssa", []string{"ASYNC_SCENARIO=gc2", "ASYNC_MARK=1", "ASYNC_TIER=optimized", ssa}, false, false},
		{"gmp1/ssa-unmarked", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=0", "ASYNC_TIER=optimized", ssa}, true, false},
		{"gc2/ssa-unmarked", []string{"ASYNC_SCENARIO=gc2", "ASYNC_MARK=0", "ASYNC_TIER=optimized", ssa}, true, false},
		// The SSA pipeline's natural route at TierOptimized; on ppc64le
		// a function with Min, Max or vector operations stays
		// unpreemptible.
		{"gmp1/minmax", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_KERNEL=minmax"}, runtime.GOARCH == "ppc64le", false},
		{"gmp1/vector", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_KERNEL=vector"}, runtime.GOARCH == "ppc64le", false},
		{"gmp1/minmax-unmarked", []string{"ASYNC_SCENARIO=gmp1", "ASYNC_MARK=0", "ASYNC_TIER=optimized", "ASYNC_KERNEL=minmax"}, true, false},
	}
	if !testing.Short() {
		// ppc64le's SSA pipeline keeps a function with vector operations
		// unpreemptible: its stress runs are scalar.
		novec := ""
		if runtime.GOARCH == "ppc64le" {
			novec = "ASYNC_NOVEC=1"
		}
		runs = append(runs,
			run{"regs/baseline", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_EXPECT_PREEMPT=1"}, false, false},
			run{"regs/optimized", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_EXPECT_PREEMPT=1"}, false, false},
			run{"regs/cabi", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_CABI=1", "ASYNC_EXPECT_PREEMPT=1"}, false, false},
			run{"regs/harden", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_HARDEN=1"}, false, true},
			run{"regs/unmarked", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=0", "ASYNC_N=3000000"}, false, false},
			run{"regs/ssa", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_EXPECT_PREEMPT=1", novec, ssa}, false, false},
			run{"regs/ssa-cabi", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_CABI=1", "ASYNC_EXPECT_PREEMPT=1", novec, ssa}, false, false},
			run{"regs/ssa-harden", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=1", "ASYNC_TIER=optimized", "ASYNC_HARDEN=1", novec, ssa}, false, true},
			run{"regs/ssa-unmarked", []string{"ASYNC_SCENARIO=regs", "ASYNC_MARK=0", "ASYNC_TIER=optimized", "ASYNC_N=3000000", novec, ssa}, false, false},
			run{"stackaddr/baseline", []string{"ASYNC_SCENARIO=stackaddr", "ASYNC_MARK=1"}, false, false},
			run{"stackaddr/optimized", []string{"ASYNC_SCENARIO=stackaddr", "ASYNC_MARK=1", "ASYNC_TIER=optimized"}, false, false},
			run{"stackaddr/ssa", []string{"ASYNC_SCENARIO=stackaddr", "ASYNC_MARK=1", "ASYNC_TIER=optimized", ssa}, false, false},
			run{"frames/small", []string{"ASYNC_SCENARIO=frames", "ASYNC_MARK=1"}, false, false},
			run{"frames/large", []string{"ASYNC_SCENARIO=frames", "ASYNC_MARK=1", "ASYNC_AREA=large"}, false, false},
			run{"frames/large-optimized", []string{"ASYNC_SCENARIO=frames", "ASYNC_MARK=1", "ASYNC_AREA=large", "ASYNC_TIER=optimized"}, false, false},
			run{"frames/small-ssa", []string{"ASYNC_SCENARIO=frames", "ASYNC_MARK=1", "ASYNC_TIER=optimized", ssa}, false, false},
			run{"frames/large-ssa", []string{"ASYNC_SCENARIO=frames", "ASYNC_MARK=1", "ASYNC_AREA=large", "ASYNC_TIER=optimized", ssa}, false, false},
		)
	}
	// Under emulation the call itself also runs slower; the control's
	// two seconds after the call starts stay meaningful there, where the
	// marked reproducer returns within about 60 ms.
	setup, limit, control := 2*time.Minute, time.Minute, 2*time.Second
	if asyncEmulated() {
		setup, limit = 10*time.Minute, 10*time.Minute
	}
	for _, r := range runs {
		t.Run(r.name, func(t *testing.T) {
			if r.harden && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") {
				t.Skip("hardened control flow is refused on " + runtime.GOARCH)
			}
			var env []string
			for _, e := range r.env {
				if e != "" {
					env = append(env, e)
				}
			}
			if asyncEmulated() {
				// Shorter runs of the stress scenarios.
				switch {
				case strings.HasPrefix(r.name, "regs/"):
					env = append(env[:len(env):len(env)], "ASYNC_N=3000000")
				case strings.HasPrefix(r.name, "stackaddr/"):
					env = append(env[:len(env):len(env)], "ASYNC_N=5000000", "ASYNC_ROUNDS=5")
				}
			}
			wait := limit
			if r.hang {
				wait = control
			}
			o := asyncRun(t, setup, wait, env...)
			if s := asyncResults(o.out); s != "" {
				t.Log(s)
			}
			switch {
			case !o.called && !o.returned:
				t.Fatalf("no call within %v of the start\n%s", setup, o.out)
			case !o.called && o.err == nil && strings.Contains(o.out, "--- SKIP"):
				t.Skip("child skipped")
			case !o.called:
				t.Fatalf("child failed before its call: %v\n%s", o.err, o.out)
			case r.hang && o.returned:
				t.Fatalf("returned, want a hang (control): %v\n%s", o.err, o.out)
			case r.hang:
				t.Logf("hung for %v after the call, as expected", control)
			case !o.returned:
				t.Fatalf("hung: no return within %v of the call", wait)
			case o.err != nil:
				t.Fatalf("child failed: %v\n%s", o.err, o.out)
			}
		})
	}
}
