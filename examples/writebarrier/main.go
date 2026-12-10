// Command writebarrier reverses a Go linked list in generated code while the
// garbage collector runs, storing every pointer with Go's write barrier.
//
// Go's collector marks the heap concurrently with the program. To keep it
// from freeing an object the program still reaches, compiled Go code calls
// a write barrier on every pointer store while the collector marks: the
// barrier records the old pointer being overwritten and the new one. Code
// that moves Go pointers between heap objects without it can hide an object
// from the collector, which then frees it while it is still on the list.
//
// Builder.StorePointer(address, pointer) (IR OpStorePointer) is that store:
// it loads the runtime's write-barrier flag, and while the collector marks it
// calls the runtime's barrier before storing. Store64 and the other stores
// emit no barrier. The list reversal here is the classic case: each step
// overwrites node.next, whose old value, the rest of the list, then lives
// only in a register until the next step stores it.
//
// What to look at: the Go side drops every reference to the nodes except the
// list head, attaches a cleanup to each node, and keeps the collector busy
// (GOGC=1, a goroutine calling runtime.GC in a loop, and garbage). After
// every reversal it walks the list and checks each node. No cleanup may run
// while the list holds the nodes; once the list is dropped, they all run.
// With -plain the same program stores with Store64: the walk then soon
// finds a node that the collector freed while it was on the list, or the
// runtime itself aborts ("marked free object").
//
// The lowering needs the build tag (go run -tags nyanjit_go_write_barrier),
// linux/amd64 or linux/arm64, and a Go release whose barrier protocol nyanjit
// has verified (Go 1.26 and 1.27). Elsewhere compile.Lower returns an error wrapping
// compile.ErrUnsupported, which this program prints before it exits.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

type node struct {
	next  *node // first, at offset 0
	value int
	check int // ^value, to catch a node that was freed and reused
}

// reverse compiles func(head uintptr) uintptr, which reverses the list at
// *head (a **node) and returns its length. Its pointer stores use the write
// barrier, or with plain, Store64.
func reverse(plain bool) (func(head uintptr) uintptr, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return nil, fmt.Errorf("%w: write barriers are lowered on linux/amd64 and linux/arm64 only, not %s/%s", compile.ErrUnsupported, runtime.GOOS, runtime.GOARCH)
	}
	b := nyanjit.NewBuilder()
	head := b.ParamNative()
	prev, cur, count := b.Var(b.Const(0)), b.Var(b.Load64(head)), b.Var(b.ConstNative(0))
	store := b.StorePointer
	if plain {
		store = b.Store64
	}
	loop, done := b.NewLabel(), b.NewLabel()
	b.Bind(loop)
	n := b.Get(cur)
	b.Branch(b.IsZero(n), done)
	next := b.Load64(b.CastNative(n))
	store(b.CastNative(n), b.Get(prev)) // n.next = prev
	b.Set(prev, n)
	b.Set(cur, next)
	b.Set(count, b.Add(b.Get(count), b.ConstNative(1)))
	b.Jump(loop)
	b.Bind(done)
	store(head, b.Get(prev)) // *head = prev
	b.Return(b.Get(count))
	program, err := b.Finish()
	if err != nil {
		return nil, err
	}
	// A Go-ABI function registered with the Go runtime, called like a Go
	// function. Its own values are plain integers to the collector
	// (AssumePointerFree); the barrier is what keeps the heap consistent.
	code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{
		ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}})
	if err != nil {
		return nil, err
	}
	var fn func(uintptr) uintptr
	if err := code.Func(&fn); err != nil {
		return nil, err
	}
	return fn, nil
}

// list holds the only references to the nodes.
var list struct{ head *node }

// garbage keeps the allocator busy, so that freed nodes are reused.
var garbage [][]byte

func churn() {
	if len(garbage) == 4096 {
		garbage = garbage[:0]
	}
	garbage = append(garbage, make([]byte, 256))
}

func run(w io.Writer, nodes, rounds int, plain bool) error {
	fn, err := reverse(plain)
	if err != nil {
		return err
	}
	var cleaned atomic.Int64
	for k := nodes - 1; k >= 0; k-- {
		n := &node{next: list.head, value: k, check: ^k}
		runtime.AddCleanup(n, func(c *atomic.Int64) { c.Add(1) }, &cleaned)
		list.head = n
	}
	defer debug.SetGCPercent(debug.SetGCPercent(1))
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	cycles := stats.NumGC
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				runtime.GC()
			}
		}
	}()
	defer func() { close(stop); wg.Wait() }()
	for round := range rounds {
		if got := fn(uintptr(unsafe.Pointer(&list.head))); got != uintptr(nodes) {
			return fmt.Errorf("round %d: reversed %d nodes, want %d", round, got, nodes)
		}
		// Odd rounds leave the list in reverse order.
		want, step := nodes-1, -1
		if round%2 == 1 {
			want, step = 0, 1
		}
		for n := list.head; n != nil; n, want = n.next, want+step {
			if n.value != want || n.check != ^want {
				return fmt.Errorf("round %d: node holds %d/%d, want %d: it was freed", round, n.value, ^n.check, want)
			}
			if n.value%64 == 0 {
				churn()
			}
		}
	}
	runtime.ReadMemStats(&stats)
	fmt.Fprintf(w, "reversed %d nodes %d times during %d GC cycles: every node intact, %d cleanups ran\n",
		nodes, rounds, stats.NumGC-cycles, cleaned.Load())
	if c := cleaned.Load(); c != 0 {
		return fmt.Errorf("%d nodes were collected while on the list", c)
	}
	list.head = nil
	for deadline := time.Now().Add(10 * time.Second); cleaned.Load() < int64(nodes) && time.Now().Before(deadline); {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	fmt.Fprintf(w, "after dropping the list: %d of %d cleanups ran\n", cleaned.Load(), nodes)
	return nil
}

func main() {
	nodes := flag.Int("nodes", 20000, "list length")
	rounds := flag.Int("rounds", 200, "reversals")
	plain := flag.Bool("plain", false, "store with Store64, without the barrier (expect freed nodes or a runtime abort)")
	flag.Parse()
	err := run(os.Stdout, *nodes, *rounds, *plain)
	if errors.Is(err, compile.ErrUnsupported) {
		fmt.Println("write barriers are unavailable in this build:", err)
		return
	}
	if err != nil {
		log.Fatal(err)
	}
}
