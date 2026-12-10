package execution

import (
	"strconv"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// The allocation-free entry of Code.Call. The argument words go to an
// ArgumentWords on the caller's frame, which the integer trampolines (or,
// for a foreign entry, the C call thunk) read into registers before entering
// the code and never retain: the trampolines' declarations are
// go:noescape, so a trampoline must never read its args after its CALL,
// when a callback may have moved this goroutine's stack and with it the
// array. Entries the trampolines cannot enter (float-passing ones, two
// result words, 386 Go-ABI packing) take callWords instead.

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

// enterFixed enters c, whose fixed plan has words, with the first n of
// words, and returns the result word unextended. Code.Call takes it for
// such entries: it holds no pooled block and, unlike callWords, keeps its
// defers open-coded.
func (c *Code) enterFixed(words *ArgumentWords, n int) (uintptr, error) {
	if !c.beginCall() {
		return 0, ErrClosed
	}
	defer c.endCall()
	if n != int(c.fixed.words) {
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
