// Package goregister registers pointer-free generated functions with the
// Go runtime. The current implementation supports Go 1.26.x and 1.27.x on
// Linux/386, amd64, arm64, riscv64, loong64, and ppc64le with separate mirrors of each
// runtime layout. The nyanjit_no_goregister build tag disables registration and
// lookup without referencing private runtime linknames.
package goregister

import "errors"

var (
	ErrUnsupported       = errors.New("goregister: unsupported Go runtime or platform")
	ErrInvalidFrame      = errors.New("goregister: invalid generated frame")
	ErrRegistrationLimit = errors.New("goregister: process registration budget exhausted")
)

// MaxRegisteredFunctions caps permanent runtime modules and executable mappings.
// Reuse prepared templates and bound Code objects instead of binding per request.
const MaxRegisteredFunctions = 4096

// SPPoint gives the stack pointer delta effective starting at PC, measured
// from the function entry in bytes. PCs and deltas describe finalized code.
type SPPoint struct {
	PC    int
	Delta int
}

// Frame describes one pointer-free generated function. The runtime receives
// empty argument and local pointer maps. FrameBytes is the largest stack
// pointer delta. SP must begin at PC zero and give each change in stack
// pointer depth.
type Frame struct {
	// Name is the function name shown in Go stack traces. An empty name uses
	// "goregister.generated".
	Name string
	// Offset is the function's first byte in the registered code. The frames
	// of one Register call cover the code in order, each at least 16 bytes.
	Offset     int
	CodeBytes  int
	FrameBytes int
	ArgBytes   int       // input and result stack bytes for a 386 Go ABI entry
	SP         []SPPoint // PCs relative to Offset
	// PointerFree asserts that no stack-resident Go address is live in this
	// frame. Heap targets must stay live across every callback; raw uintptr
	// values do not supply GC roots. Stack addresses must never enter it.
	PointerFree bool
	// Splittable asserts that the function begins with Go's split prologue: at
	// SP delta zero it checks its frame against g.stackguard0, and on failure
	// spills its register arguments to the caller's spill area, calls
	// runtime.morestack_noctxt, reloads them and restarts at its entry. Its
	// FrameBytes may then reach 1 MiB instead of the nosplit limit.
	Splittable bool
	// AsyncSafe lists the PC ranges at which the Go runtime may preempt the
	// function asynchronously: interrupt it with a signal, run other
	// goroutines and the collector, which scans this frame and the saved
	// registers conservatively, and resume it. The ranges are sorted,
	// disjoint, non-empty, at PC-quantum boundaries and inside CodeBytes.
	// At each of their PCs the SP delta given by SP must be exact, the
	// return address must be where the Go unwinder looks (0(SP) with a
	// frame open on link-register targets, the link register without one),
	// nothing may be live below SP, no register the runtime's asyncPreempt
	// does not restore may hold a live value (arm64 R27, riscv64 X31,
	// loong64 R30, ppc64le R0, CTR and VSX registers, x87 state), the g
	// register must hold g, and no sequence that a collection must not
	// split, such as a write barrier, may be in progress. Register returns
	// ErrInvalidFrame for malformed ranges, and ErrUnsupported for ranges
	// on a Go release whose preemption protocol is not verified (Go 1.26
	// and 1.27 are). Without ranges, the default, the function is registered as
	// assembly with every PC unsafe, and the runtime never preempts it
	// asynchronously.
	AsyncSafe []PCRange
}

// PCRange is the half-open range [Start, End) of PCs, relative to a
// Frame's Offset.
type PCRange struct {
	Start, End int
}
