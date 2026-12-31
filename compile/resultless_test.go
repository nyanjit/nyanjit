package compile_test

import (
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// resultlessShape builds a function that stores through its pointer
// parameter and returns: without a result when void (Results with no
// words, Return of no value), else returning a constant 0, as a C front end
// returns from a void function without that form. returns is its number of
// returns.
type resultlessShape struct {
	name    string
	returns int
	build   func(b *n.Builder, void bool)
}

var resultlessShapes = []resultlessShape{
	{"straight", 1, func(b *n.Builder, void bool) {
		if void {
			b.Results()
		}
		p := b.ParamNative()
		b.Store64(p, b.Add(b.Load64(p), b.Const(3)))
		resultlessReturn(b, void)
	}},
	{"scoped", 1, func(b *n.Builder, void bool) {
		if void {
			b.Results()
		}
		p := b.ParamNative()
		b.Enter()
		v := b.Var(b.Load64(p))
		b.Set(v, b.Add(b.Get(v), b.Const(3)))
		b.Store64(p, b.Get(v))
		b.Leave()
		resultlessReturn(b, void)
	}},
	{"branch", 2, func(b *n.Builder, void bool) {
		if void {
			b.Results()
		}
		p := b.ParamNative()
		x := b.Load64(p)
		done := b.NewLabel()
		b.Branch(b.IsZero(x), done)
		b.Store64(p, b.Add(x, b.Const(1)))
		resultlessReturn(b, void)
		b.Bind(done)
		b.Store64(p, b.Const(7))
		resultlessReturn(b, void)
	}},
}

func resultlessReturn(b *n.Builder, void bool) {
	if void {
		b.Return()
	} else {
		b.Return(b.Const(0))
	}
}

// resultlessPath is one way a function becomes code: Lower on the
// engine, a Stream (NewBuilderFor), or the SSA pipeline at TierOptimized
// through either.
type resultlessPath struct {
	name   string
	tier   compile.Tier
	stream bool
	ssa    bool
}

var resultlessPaths = []resultlessPath{
	{name: "baseline", tier: compile.TierBaseline},
	{name: "baseline-stream", tier: compile.TierBaseline, stream: true},
	{name: "optimized", tier: compile.TierOptimized},
	{name: "optimized-stream", tier: compile.TierOptimized, stream: true},
	{name: "ssa", tier: compile.TierOptimized, ssa: true},
	{name: "ssa-stream", tier: compile.TierOptimized, stream: true, ssa: true},
}

// resultlessUnit lowers shape for arch along path with f.
func resultlessUnit(t *testing.T, arch string, path resultlessPath, f compile.Func, shape resultlessShape, void bool) *compile.Unit {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: path.tier})
	if err != nil {
		t.Fatal(err)
	}
	var u *compile.Unit
	if path.stream {
		b := n.NewBuilderFor(target, f)
		shape.build(b, void)
		u, err = b.Lower()
	} else {
		b := n.NewBuilder()
		shape.build(b, void)
		p, ferr := b.Finish()
		if ferr != nil {
			t.Fatal(ferr)
		}
		u, err = compile.Lower(target, p, f)
	}
	if err != nil {
		t.Fatalf("void %v: %v", void, err)
	}
	return u
}

// listingInstructions counts the instructions of a native listing: one
// per line, and the SSA pipeline's prologue and epilogue lines list
// several separated by "; ".
func listingInstructions(listing string) int {
	count := 0
	for _, line := range strings.Split(listing, "\n") {
		if strings.TrimSpace(line) != "" {
			count += 1 + strings.Count(line, "; ")
		}
	}
	return count
}

// TestResultlessListings lowers functions without a result for the six
// native targets along every path and checks that their code is that of
// the function returning a constant 0 without the result register's
// write: at least one instruction fewer per return. Their reports list no
// result register.
func TestResultlessListings(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		for _, path := range resultlessPaths {
			for _, shape := range resultlessShapes {
				t.Run(fmt.Sprintf("%s/%s/%s", arch, path.name, shape.name), func(t *testing.T) {
					if path.ssa {
						compile.WithSSAPipeline(t)
					}
					void := resultlessUnit(t, arch, path, f, shape, true)
					zero := resultlessUnit(t, arch, path, f, shape, false)
					lv, err := void.Listing()
					if err != nil {
						t.Fatal(err)
					}
					l0, err := zero.Listing()
					if err != nil {
						t.Fatal(err)
					}
					if got, want := listingInstructions(lv), listingInstructions(l0); got > want-shape.returns {
						t.Errorf("%d instructions without a result, %d returning 0 in %d returns:\n%s\nreturning 0:\n%s", got, want, shape.returns, lv, l0)
					}
					r := void.Report()
					if len(r.ResultRegisters()) != 0 || len(r.ResultLocations()) != 0 {
						t.Errorf("report lists result registers %v, locations %v", r.ResultRegisters(), r.ResultLocations())
					}
					if sig := r.Signature(); sig.Results == nil || len(sig.Results) != 0 {
						t.Errorf("report Signature Results %v, want listed and empty", sig.Results)
					}
					if len(zero.Report().ResultRegisters()) != 1 {
						t.Errorf("returning 0: report lists result registers %v", zero.Report().ResultRegisters())
					}
				})
			}
		}
	}
}

// ebpfExit is an eBPF listing's exit, with the instruction before it.
var ebpfExit = regexp.MustCompile(`(?m)^.*\n\s*[0-9a-f]+\s+exit$`)

// TestEBPFResultless checks that an eBPF function without a result sets
// R0 to 0 before every exit, which the kernel's verifier requires, along
// each eBPF path, and runs it: its stores happen and R0 is 0.
func TestEBPFResultless(t *testing.T) {
	f := ebpfFuncOptions()
	for _, path := range resultlessPaths {
		for _, shape := range resultlessShapes {
			t.Run(path.name+"/"+shape.name, func(t *testing.T) {
				if path.ssa {
					compile.WithSSAPipeline(t)
				}
				u := resultlessUnit(t, "ebpf", path, f, shape, true)
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				exits := ebpfExit.FindAllString(l, -1)
				if len(exits) != shape.returns {
					t.Fatalf("%d exits for %d returns:\n%s", len(exits), shape.returns, l)
				}
				for _, exit := range exits {
					if !strings.Contains(strings.SplitN(exit, "\n", 2)[0], "r0 = 0") {
						t.Errorf("an exit without r0 = 0 before it:\n%s", l)
					}
				}
				if len(u.Report().ResultRegisters()) != 0 {
					t.Errorf("report lists result registers %v", u.Report().ResultRegisters())
				}
				code := ebpfLink(t, []ebpfFunc{{name: "entry"}}, []*compile.Unit{u})
				for _, initial := range []uint64{0, 5} {
					memory := binary.LittleEndian.AppendUint64(nil, initial)
					r0, err := runVM(code, 0, [5]uint64{}, memory, 1<<16)
					if err != nil {
						t.Fatalf("%d: %v", initial, err)
					}
					want := initial + 3
					if shape.name == "branch" {
						want = map[bool]uint64{true: 7, false: initial + 1}[initial == 0]
					}
					if got := binary.LittleEndian.Uint64(memory); got != want || r0 != 0 {
						t.Errorf("%d: stored %d, R0 %#x; want %d and 0", initial, got, r0, want)
					}
				}
			})
		}
	}
}

// TestWasmResultless checks that a WebAssembly function without a result
// has a function type without results and runs in node: its stores happen
// and the call returns nothing.
func TestWasmResultless(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target := wasmTarget(t, tier)
		var functions []wasmFunc
		for _, shape := range resultlessShapes {
			b := n.NewBuilder()
			shape.build(b, true)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			functions = append(functions, wasmFunc{shape.name, p})
		}
		module, lowered := wasmModule(t, target, wasmFuncOptions(), 1, functions...)
		var groups []wasmGroup
		for k, shape := range resultlessShapes {
			sig := lowered[shape.name].function.Signature
			if sig.Results == nil || len(sig.Results) != 0 || len(sig.Params) != 1 {
				t.Fatalf("tier %v, %s: function type %+v, want one parameter and no results", tier, shape.name, sig)
			}
			for _, initial := range []uint64{0, 5} {
				groups = append(groups, wasmGroup{Module: 0,
					Writes: []wasmWrite{{At: uint32(64 * k), Data: binary.LittleEndian.AppendUint64(nil, initial)}},
					Calls:  []wasmCall{wasmCallOf(shape.name, sig, uint64(64*k))},
					Reads:  []wasmSpan{{At: uint32(64 * k), Len: 8}},
				})
			}
		}
		replies := wasmRun(t, [][]byte{module}, groups)
		for g, reply := range replies {
			shape, initial := resultlessShapes[g/2], []uint64{0, 5}[g%2]
			if reply.Error != "" || len(reply.Calls) != 1 || reply.Calls[0].Error != "" {
				t.Fatalf("tier %v, %s, %d: %+v\n%s", tier, shape.name, initial, reply, lowered[shape.name].listing)
			}
			if len(reply.Calls[0].Results) != 0 {
				t.Errorf("tier %v, %s, %d: the call returned %v", tier, shape.name, initial, reply.Calls[0].Results)
			}
			want := initial + 3
			if shape.name == "branch" {
				want = map[bool]uint64{true: 7, false: initial + 1}[initial == 0]
			}
			if got := binary.LittleEndian.Uint64(reply.Reads[0]); got != want {
				t.Errorf("tier %v, %s, %d: stored %d, want %d", tier, shape.name, initial, got, want)
			}
		}
	}
}

// TestWasmResultlessTailCall checks that a tail call of a WebAssembly
// function without a result, to a callee that returns a value, lowers as a
// call whose result is dropped before the return (Wasm's return_call needs
// the callee's results to be the caller's), directly and through the
// table, and runs in node: the callee's stores happen and the caller
// returns nothing.
func TestWasmResultlessTailCall(t *testing.T) {
	spec := abi.CPUProfile{Extensions: []string{"tail-call"}}
	// bump(p) adds 10 at p and returns 99.
	callee := n.NewBuilder()
	p := callee.ParamNative()
	callee.Store64(p, callee.Add(callee.Load64(p), callee.Const(10)))
	callee.Return(callee.Const(99))
	bump, err := callee.Finish()
	if err != nil {
		t.Fatal(err)
	}
	// voidtail(p) stores 7 at p when it holds 0, and otherwise tail calls
	// bump(p).
	caller := func(indirect bool) func(b *n.Builder, void bool) {
		return func(b *n.Builder, void bool) {
			if void {
				b.Results()
			}
			p := b.ParamNative()
			x := b.Load64(p)
			other := b.NewLabel()
			b.Branch(b.IsZero(x), other)
			target := b.Symbol("bump")
			if indirect {
				target = b.CastNative(b.CastUnsigned(target, 64))
			}
			b.TailCallC(target, p)
			b.Bind(other)
			b.Store64(p, b.Const(7))
			resultlessReturn(b, void)
		}
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", Tier: tier, CPU: spec})
		if err != nil {
			t.Fatal(err)
		}
		functions := []wasmFunc{{"bump", bump}}
		for _, indirect := range []bool{false, true} {
			b := n.NewBuilder()
			caller(indirect)(b, true)
			program, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			functions = append(functions, wasmFunc{map[bool]string{false: "direct", true: "indirect"}[indirect], program})
		}
		module, lowered := wasmModule(t, target, wasmFuncOptions(), 1, functions...)
		var groups []wasmGroup
		for _, name := range []string{"direct", "indirect"} {
			l := lowered[name].listing
			call := map[string]string{"direct": "call $bump", "indirect": "call_indirect"}[name]
			if strings.Contains(l, "return_call") || !regexp.MustCompile(regexp.QuoteMeta(call)+`[^\n]*\n\s*drop\n(\s*global\.set \$__stack_pointer\n)?\s*return\n`).MatchString(l) {
				t.Errorf("tier %v, %s: no %s, drop and return, or a return_call:\n%s", tier, name, call, l)
			}
			sig := lowered[name].function.Signature
			if sig.Results == nil || len(sig.Results) != 0 {
				t.Fatalf("tier %v, %s: function type %+v, want no results", tier, name, sig)
			}
			for _, initial := range []uint64{0, 5} {
				groups = append(groups, wasmGroup{
					Writes: []wasmWrite{{At: 64, Data: binary.LittleEndian.AppendUint64(nil, initial)}},
					Calls:  []wasmCall{wasmCallOf(name, sig, 64)},
					Reads:  []wasmSpan{{At: 64, Len: 8}},
				})
			}
		}
		replies := wasmRun(t, [][]byte{module}, groups)
		for g, reply := range replies {
			name, initial := []string{"direct", "indirect"}[g/2], []uint64{0, 5}[g%2]
			if reply.Error != "" || len(reply.Calls) != 1 || reply.Calls[0].Error != "" {
				t.Fatalf("tier %v, %s, %d: %+v\n%s", tier, name, initial, reply, lowered[name].listing)
			}
			if len(reply.Calls[0].Results) != 0 {
				t.Errorf("tier %v, %s, %d: the call returned %v", tier, name, initial, reply.Calls[0].Results)
			}
			want := map[bool]uint64{true: 7, false: initial + 10}[initial == 0]
			if got := binary.LittleEndian.Uint64(reply.Reads[0]); got != want {
				t.Errorf("tier %v, %s, %d: stored %d, want %d", tier, name, initial, got, want)
			}
		}
	}
}
