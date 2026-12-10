// Command preemption runs a call-free spin loop in generated code that the Go
// runtime can preempt, because the loop's scope is marked async-safe.
//
// The Go scheduler stops a running goroutine in one of two ways: at a
// function prologue's stack check, or asynchronously, with a signal that
// interrupts it at any instruction the function's metadata marks safe. A
// loop that makes no call reaches no prologue, so only the signal can stop
// it. Generated code is registered with every instruction unsafe, so by
// default a ContextGoManaged function that loops without calls keeps its
// thread until it returns: with GOMAXPROCS(1) no other goroutine runs, and
// a stop-the-world (runtime.GC, for example) waits for it forever.
//
// b.Enter(builder.AsyncSafe) opens a scope whose code the runtime may stop
// as it stops compiled Go code (IR ir.ScopeExit.AsyncSafe). There it may run
// other goroutines and the collector. It scans the frame and registers
// conservatively and never moves the stack there, so the function needs no
// pointer maps and stack addresses stay valid. Mark the scope around a long
// loop that makes no call; frame entry and exit, write-barrier fast paths and
// out-of-line paths stay unsafe.
//
// What to look at: under GOMAXPROCS(1) the generated loop spins until a flag
// changes, and only another goroutine sets the flag, after ticking for a
// while and running runtime.GC. The loop returns, so that goroutine ran and
// the collection stopped the world while the loop was spinning. With
// -control the program runs the same loop without the mark in a child
// process, which never returns and is killed after two seconds.
//
// Async-safe scopes take effect with Go 1.26 and 1.27 only: other releases ignore the
// mark and leave the loop unpreemptible, so the program then only explains
// that and exits. The other requirements are a ContextGoManaged function and
// one of the six Linux targets.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
)

// verifiedRelease reports whether Go release v is one whose asynchronous
// preemption protocol nyanjit has verified: Go 1.26 and 1.27.
func verifiedRelease(v string) bool {
	for _, family := range []string{"go1.26", "go1.27"} {
		if v == family || strings.HasPrefix(v, family+".") {
			return true
		}
	}
	return false
}

// unavailable says why this build cannot preempt generated code, or "".
func unavailable() string {
	if v := runtime.Version(); !verifiedRelease(v) {
		return "async-safe scopes take effect with Go 1.26 and 1.27 only; " + v + " ignores the mark, so the loop below would never yield"
	}
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64", "linux/arm64", "linux/386", "linux/riscv64", "linux/loong64", "linux/ppc64le":
		return ""
	}
	return "generated code runs on Linux targets only, not " + runtime.GOOS + "/" + runtime.GOARCH
}

// spin compiles func(flag uintptr) uint64, which counts until the word at
// flag is nonzero and returns the count. With marked, the loop is in an
// async-safe scope.
func spin(marked bool) (func(uintptr) uint64, error) {
	b := nyanjit.NewBuilder()
	flag := b.ParamNative()
	count := b.Var(b.Const(0))
	if marked {
		b.Enter(builder.AsyncSafe)
	} else {
		b.Enter()
	}
	loop, done := b.NewLabel(), b.NewLabel()
	b.Bind(loop)
	b.Branch(b.IsZero(b.Load32(flag)).Not(), done)
	b.Set(count, b.Add(b.Get(count), b.Const(1)))
	b.Jump(loop)
	b.Bind(done)
	b.Leave()
	b.Return(b.Get(count))
	program, err := b.Finish()
	if err != nil {
		return nil, err
	}
	code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{
		ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	if err != nil {
		return nil, err
	}
	var fn func(uintptr) uint64
	if err := code.Func(&fn); err != nil {
		return nil, err
	}
	return fn, nil
}

var stopFlag atomic.Int32

// run calls the loop under GOMAXPROCS(1) while another goroutine ticks for
// ticks milliseconds, runs runtime.GC and then sets the flag.
func run(w io.Writer, marked bool, ticks int) error {
	fn, err := spin(marked)
	if err != nil {
		return err
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	stopFlag.Store(0)
	var ticked atomic.Int32
	var gc atomic.Int64
	go func() {
		ticker := time.NewTicker(time.Millisecond)
		for range ticks {
			<-ticker.C
			ticked.Add(1)
		}
		ticker.Stop()
		start := time.Now()
		runtime.GC() // stops the world, the spinning goroutine included
		gc.Store(int64(time.Since(start)))
		stopFlag.Store(1)
	}()
	fmt.Fprintln(w, "calling the loop with GOMAXPROCS(1)")
	start := time.Now()
	count := fn(uintptr(unsafe.Pointer(&stopFlag)))
	fmt.Fprintf(w, "the loop returned after %d iterations in %v;\nmeanwhile the other goroutine ticked %d times and runtime.GC took %v\n",
		count, time.Since(start).Round(time.Millisecond), ticked.Load(), time.Duration(gc.Load()).Round(time.Microsecond))
	return nil
}

// childEnv runs the program as the -control child, with the unmarked loop.
const childEnv = "NYANJIT_PREEMPTION_CONTROL"

// control runs the unmarked loop in a child process (cmd, with the child's
// environment added) and kills it after limit.
func control(w io.Writer, cmd []string, limit time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	child := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	child.Env = append(os.Environ(), childEnv+"=1")
	out, err := child.CombinedOutput()
	if ctx.Err() == nil || !strings.Contains(string(out), "calling the loop") {
		return fmt.Errorf("the unmarked loop's child ended by itself (%v):\n%s", err, out)
	}
	fmt.Fprintf(w, "without AsyncSafe, the same loop had not returned after %v; the child was killed\n", limit)
	return nil
}

func main() {
	withControl := flag.Bool("control", false, "also run the loop without the async-safe mark, in a child process killed after 2s")
	flag.Parse()
	if why := unavailable(); why != "" {
		fmt.Println(why)
		return
	}
	if os.Getenv(childEnv) != "" {
		if err := run(os.Stdout, false, 10); err != nil { // does not return
			log.Fatal(err)
		}
		return
	}
	if err := run(os.Stdout, true, 10); err != nil {
		log.Fatal(err)
	}
	if *withControl {
		if err := control(os.Stdout, []string{os.Args[0]}, 2*time.Second); err != nil {
			log.Fatal(err)
		}
	}
}
