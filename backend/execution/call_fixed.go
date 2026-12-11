package execution

import (
	"strconv"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// The allocation-free entry of Code.Call and Code.Call1 … Call4. The
// argument words go to an ArgumentWords on the caller's frame, which the
// integer trampolines (or, for a foreign entry, the C call thunk) read into
// registers before entering the code and never retain: the trampolines'
// declarations are go:noescape, so a trampoline must never read its args
// after its CALL, when a callback may have moved this goroutine's stack and
// with it the array. Entries the trampolines cannot enter (float-passing
// ones, two result words, 386 Go-ABI packing) take callWords instead.

// fixedPlan is what enterFixed needs to know about an entry,
// computed once when its Code is made.
type fixedPlan struct {
	words int8 // argument words; -1: take Call's path
}

// fixedPlanOf returns the plan of an entry with options and float plan
// floats.
func fixedPlanOf(options CodeOptions, floats *floatPlan) fixedPlan {
	if floats != nil || options.resultWords() != 1 ||
		strconv.IntSize == 32 && options.ABI == abi.Go {
		return fixedPlan{words: -1}
	}
	return fixedPlan{words: int8(options.argumentWords())}
}

// Call1 is Call of exactly one argument word. Call1 … Call4 take the words
// as parameters instead of Call's variadic slice, so a call allocates
// nothing; otherwise they are Call: the same entries, errors (ErrClosed
// after Close, ErrArity when the entry does not take exactly that many
// native argument words, ErrResultWidth for a two-word result, Scratch's
// error), result extension, workspace per call, Close and Finalizers
// behaviour, and panics from Go callbacks unwinding through them.
//
// Like Call they are uintptrescapes: an argument written as
// uintptr(unsafe.Pointer(p)) in the call expression keeps p's memory in the
// heap and alive until the call returns. That holds only for the direct
// call, not for a method value or an interface. They do not retain a Words
// result: pass Words(values...)... to Call, or keep the Words slice alive
// across the call with runtime.KeepAlive. On 32-bit hosts a 64-bit
// parameter takes two words, low first.
//
//go:uintptrescapes
func (c *Code) Call1(a0 uintptr) (uintptr, error) { return c.callFixed(1, a0, 0, 0, 0) }

// Call2 is Call1 for two argument words.
//
//go:uintptrescapes
func (c *Code) Call2(a0, a1 uintptr) (uintptr, error) { return c.callFixed(2, a0, a1, 0, 0) }

// Call3 is Call1 for three argument words.
//
//go:uintptrescapes
func (c *Code) Call3(a0, a1, a2 uintptr) (uintptr, error) { return c.callFixed(3, a0, a1, a2, 0) }

// Call4 is Call1 for four argument words.
//
//go:uintptrescapes
func (c *Code) Call4(a0, a1, a2, a3 uintptr) (uintptr, error) {
	return c.callFixed(4, a0, a1, a2, a3)
}

// callFixed is Call of the first n of a0 … a3.
func (c *Code) callFixed(n int, a0, a1, a2, a3 uintptr) (uintptr, error) {
	if c == nil || c.entry == 0 {
		return 0, ErrClosed
	}
	if c.fixed.words < 0 {
		args := [4]uintptr{a0, a1, a2, a3}
		lo, _, err := c.call(false, args[:n])
		return lo, err
	}
	var words ArgumentWords
	words[0], words[1], words[2], words[3] = a0, a1, a2, a3
	lo, err := c.enterFixed(&words, n, int(c.fixed.words), false)
	lo, _ = c.result.apply(lo, 0)
	return lo, err
}

// enterFixed enters c, whose fixed plan takes want argument words, with the
// first n of words, and returns the result word unextended (ErrArity when n
// is not want). Code.Call and Call1 … Call4 take it for such entries: it
// holds no pooled block and, unlike callWords, keeps its defers open-coded. leased reports that the caller holds a Callee's
// admission of c; otherwise the call takes its own. The workspace stays per
// call either way, since one Callee may cover concurrent and nested calls.
// This is one function with a conditional defer: a separate admitted body
// costs 1-3 ns on every Code call, as one more call level.
func (c *Code) enterFixed(words *ArgumentWords, n, want int, leased bool) (uintptr, error) {
	if !leased {
		if !c.beginCall() {
			return 0, ErrClosed
		}
		defer c.endCall()
	}
	if n != want {
		return 0, ErrArity
	}
	var workspace uintptr
	if c.options.WorkspaceBytes != 0 {
		mem, err := Scratch(c.options.WorkspaceBytes)
		if err != nil {
			return 0, err
		}
		defer FreeScratch(mem)
		workspace = uintptr(unsafe.Pointer(&mem[0]))
	}
	var lo uintptr
	if c.options.Foreign {
		lo, _ = callForeign(c.entry, words[:n])
		return lo, nil
	}
	if c.options.GoManaged {
		lo, _ = callManagedEntry(false, c.options.ABI, c.entry, words, workspace, n)
	} else {
		lo, _ = callWithABIArity(c.options.ABI, c.entry, words, workspace, n)
	}
	return lo, nil
}
