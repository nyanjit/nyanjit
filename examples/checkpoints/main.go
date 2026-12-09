// Command checkpoints escapes from deep recursion in generated code with
// Checkpoint and Resume, nyanjit's setjmp and longjmp.
//
// b.Checkpoint(record, key) saves where the function is into a resume record
// and returns 0. A later b.Resume(record, value, key), anywhere below it on
// the same stack, unwinds every frame in between at once and makes the
// Checkpoint return a second time, now with value. (CheckpointStart fills a
// record for a function that has not started yet, for makecontext-style
// coroutines; it is not used here.)
//
// The record is three native words: the resume PC, the stack pointer and a
// check word, the first two scrambled with the key. Resume recomputes the
// check and traps (SIGTRAP or SIGILL) on a mismatch, so a record that a bug
// or an attacker overwrote stops the process instead of jumping. The key
// must be an operand the program supplies, never a constant: here a load of
// a per-process secret from crypto/rand. A Checkpoint and its Resumes use
// the same key.
//
// The caller's contract (README, "Checkpoints"): the checkpointing frame
// must still be live when a Resume reaches it; a resume stays on one thread
// and crosses only generated C frames, never Go frames, a Code.Call
// gateway, a cgo or signal frame; Vars changed after the Checkpoint are
// unspecified after the second return; and Resume delivers its value as it
// is (C's longjmp turns 0 into 1; here the escape values are never 0).
// Checkpoints lower in C-ABI functions of ContextForeign or ContextExternal
// with a platform stack, on all six targets.
//
// What to look at: try keeps its record in its own stack frame, like a
// jmp_buf local, checkpoints, and calls walk, which recurses once per
// element to sum 1000/x. A zero element cannot be divided by, so walk
// resumes the record from deep in the recursion: try's Checkpoint returns
// the element's position, and every walk frame is gone without returning.
package main

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// shared holds the key, a per-process secret, and try's result.
var shared struct{ key, sum uintptr }

const wordBytes = strconv.IntSize / 8

func address(p *uintptr) uint64 { return uint64(uintptr(unsafe.Pointer(p))) }

// loadKey loads the secret, as the program does each time it needs the key.
func loadKey(b *nyanjit.Builder) nyanjit.Value {
	return b.CastNative(b.LoadBits(b.ConstNative(address(&shared.key)), strconv.IntSize))
}

var foreign = compile.Func{ABI: abi.C, Context: compile.ContextForeign,
	Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}

func compileC(build func(b *nyanjit.Builder)) (*execution.Code, error) {
	b := nyanjit.NewBuilder()
	build(b)
	program, err := b.Finish()
	if err != nil {
		return nil, err
	}
	return nyanjit.Compile(program, compile.TargetSpec{}, foreign)
}

// walk is the C function walk(self, record, xs, i, n): the sum of 1000/xs[k]
// for k from i to n, through one recursive call per element. At a zero
// element it resumes record with the element's position, k+1.
func walk(b *nyanjit.Builder) {
	self, record, xs, i, n := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
	end, zero := b.NewLabel(), b.NewLabel()
	b.Branch(b.Compare(i, ir.BranchEqual, n), end)
	x := b.CastNative(b.LoadBits(b.Add(xs, b.Mul(i, b.ConstNative(wordBytes))), strconv.IntSize))
	next := b.Add(i, b.ConstNative(1))
	b.Branch(b.IsZero(x), zero)
	rest := b.CastNative(b.CallC(self, self, record, xs, next, n))
	b.Return(b.Add(b.Div(b.ConstNative(1000), x), rest))
	b.Bind(zero)
	b.Resume(record, next, loadKey(b)) // try's Checkpoint returns k+1
	b.Bind(end)
	b.Return(b.ConstNative(0))
}

// try is the C function try(xs, n): 0 with the sum in shared.sum, or the
// position of the first zero element.
func try(walk uintptr) func(b *nyanjit.Builder) {
	return func(b *nyanjit.Builder) {
		xs, n := b.ParamNative(), b.ParamNative()
		record := nyanjit.StackData[[3]uintptr](b).Addr() // like a jmp_buf local
		escaped := b.Checkpoint(record, loadKey(b))
		failed := b.NewLabel()
		b.Branch(b.IsZero(escaped).Not(), failed)
		fn := b.ConstNative(uint64(walk))
		sum := b.CallC(fn, fn, record, xs, b.ConstNative(0), n)
		b.StoreBits(b.ConstNative(address(&shared.sum)), b.CastUnsigned(sum, strconv.IntSize))
		b.Return(b.ConstNative(0))
		b.Bind(failed)
		b.Return(escaped)
	}
}

func run(w io.Writer) error {
	var secret [8]byte
	rand.Read(secret[:])
	shared.key = uintptr(binary.LittleEndian.Uint64(secret[:]))
	walker, err := compileC(walk)
	if err != nil {
		return err
	}
	defer walker.Close()
	entry, err := walker.EntryAddress()
	if err != nil {
		return err
	}
	tryer, err := compileC(try(entry))
	if err != nil {
		return err
	}
	defer tryer.Close()
	for _, xs := range [][]uintptr{{4, 8, 5, 2, 1, 10}, {4, 8, 5, 0, 1, 10}, {0}} {
		status, err := tryer.Call(uintptr(unsafe.Pointer(&xs[0])), uintptr(len(xs)))
		if err != nil {
			return err
		}
		if status == 0 {
			fmt.Fprintf(w, "%v: sum of 1000/x = %d\n", xs, shared.sum)
		} else {
			fmt.Fprintf(w, "%v: escaped from recursion depth %d: element %d is zero\n", xs, status, status-1)
		}
	}
	return nil
}

func main() {
	if err := run(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
