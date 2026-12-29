package compile_test

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// The memory layout of wasmDiff's modules: the buffer a case may address,
// and the reserved area for NyanJIT's data and the shadow stack.
const (
	wasmDiffPages    = 4
	wasmDiffBuffer   = 0x1000
	wasmDiffSize     = 0x2000
	wasmReservedAt   = 0x20000
	wasmReservedSize = 0x20000
)

// wasmDiffCase is a function of wasmDiff and its calls, which run in order
// in one instance, as irinterp runs them on one buffer.
type wasmDiffCase struct {
	name    string
	program ir.Input
	// calls are each call's arguments. With memory, each call gets the
	// buffer's address first: its offset in linear memory, and a Go
	// slice's address for irinterp, at host pointers.
	calls  [][]uint64
	memory bool
	// opaque marks a buffer that holds addresses (table indices or stack
	// addresses), which differ from irinterp's: only the results compare.
	opaque bool
	// listing, when set, checks the listing.
	listing func(t *testing.T, listing string)
}

// wasmDiffConfig is what a wasmDiff module has besides its cases: the
// target, the Func options, and callees, functions of the module that the
// cases call and irinterp runs as their calls' targets.
type wasmDiffConfig struct {
	spec    compile.TargetSpec
	f       *compile.Func
	callees []wasmFunc
}

// wasmDiff lowers every case and callee into one module with a reserved
// area, runs each case's calls in node in a fresh instance, and compares
// the results and the buffer with irinterp's. A case without memory runs
// irinterp at 32-bit pointers, Wasm's; one with memory at host pointers,
// which irinterp needs for memory, so its results must not depend on the
// pointer width.
func wasmDiff(t *testing.T, config wasmDiffConfig, cases []wasmDiffCase) map[string]wasmLowered {
	t.Helper()
	spec := config.spec
	spec.Architecture = "wasm"
	target, err := compile.NewTarget(spec)
	if err != nil {
		t.Fatal(err)
	}
	f := wasmFuncOptions()
	if config.f != nil {
		f = *config.f
	}
	m := &wasm.Module{Pages: wasmDiffPages, ReservedAt: wasmReservedAt, ReservedBytes: wasmReservedSize}
	lowered := map[string]wasmLowered{}
	programs := map[uint64]ir.Input{}
	symbols := map[string]uint64{}
	for k, c := range config.callees {
		l, err := wasmLower(target, f, c)
		if err != nil {
			t.Fatalf("callee %s: %v", c.name, err)
		}
		if _, err := m.Add(l.function); err != nil {
			t.Fatalf("callee %s: %v\n%s", c.name, err, l.listing)
		}
		lowered[c.name] = l
		symbols[c.name] = uint64(0x7000 + 0x10*k)
		programs[symbols[c.name]] = c.program
	}
	var kept []wasmDiffCase
	for _, c := range cases {
		l, err := wasmLower(target, f, wasmFunc{c.name, c.program})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if _, err := m.Add(l.function); err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, l.listing)
			continue
		}
		if c.listing != nil {
			t.Run(c.name+"/listing", func(t *testing.T) { c.listing(t, l.listing) })
		}
		lowered[c.name] = l
		kept = append(kept, c)
	}
	module, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(7, 8))
	initial := make([]byte, wasmDiffSize)
	for i := range initial {
		initial[i] = byte(r.Uint32())
	}
	var groups []wasmGroup
	for _, c := range kept {
		g := wasmGroup{}
		if c.memory {
			g.Writes = []wasmWrite{{At: wasmDiffBuffer, Data: initial}}
			g.Reads = []wasmSpan{{At: wasmDiffBuffer, Len: wasmDiffSize}}
		}
		sig := lowered[c.name].function.Signature
		for _, args := range c.calls {
			if c.memory {
				args = append([]uint64{wasmDiffBuffer}, args...)
			}
			g.Calls = append(g.Calls, wasmCallOf(c.name, sig, args...))
		}
		groups = append(groups, g)
	}
	replies := wasmRun(t, [][]byte{module}, groups)
	for i, c := range kept {
		reply := replies[i]
		if reply.Error != "" {
			t.Errorf("%s: %s\n%s", c.name, reply.Error, lowered[c.name].listing)
			continue
		}
		buffer := append([]byte(nil), initial...)
		options := &irinterp.Options{Symbols: symbols}
		if !c.memory {
			options.PointerBits = 32
		}
		options.Call = func(call irinterp.Call) (uint64, error) {
			p, ok := programs[call.Target]
			if !ok {
				return 0, fmt.Errorf("a call of %#x, no callee", call.Target)
			}
			want, err := irinterp.Run(p, call.Args, options)
			return want.Lo, err
		}
		for k, args := range c.calls {
			if c.memory {
				args = append([]uint64{uint64(uintptr(unsafe.Pointer(&buffer[0])))}, args...)
			}
			want, err := irinterp.Run(c.program, args, options)
			if err != nil {
				t.Fatalf("%s: irinterp: %v", c.name, err)
			}
			got, err := reply.Calls[k].value(0)
			if err != nil || !want.Matches(got, 0) {
				t.Errorf("%s call %d %#x: got %#x (%v), want %v\n%s", c.name, k, args, got, err, want, lowered[c.name].listing)
				break
			}
		}
		if c.memory && !c.opaque && !bytes.Equal(reply.Reads[0], buffer) {
			for j := range buffer {
				if reply.Reads[0][j] != buffer[j] {
					t.Errorf("%s: memory differs first at %d: %#x, want %#x\n%s", c.name, j, reply.Reads[0][j], buffer[j], lowered[c.name].listing)
					break
				}
			}
		}
	}
	return lowered
}

// wasmArgs are calls of arity arguments from xs, a few per case.
func wasmArgs(arity int, xs ...uint64) [][]uint64 {
	var out [][]uint64
	for i, x := range xs {
		args := []uint64{x}
		for k := 1; k < arity; k++ {
			args = append(args, xs[(i+k)%len(xs)]^uint64(k)*0x9e3779b97f4a7c15)
		}
		out = append(out, args)
	}
	return out
}
