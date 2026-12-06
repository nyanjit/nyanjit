//go:build nyanjit_go_write_barrier && !nyanjit_no_goregister && linux && (amd64 || arm64) && go1.27 && !go1.28

package compile_test

import (
	"errors"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// storePointerProgram is f(address, pointer): StorePointer, then return the
// address; with area > 0 the function also has a stack area of that many
// bytes, whose address it stores to the pointer's slot first.
func storePointerProgram(area int) *ir.Program {
	p := &ir.Program{Arity: 2, Result: 0, Instructions: []ir.Instruction{
		{Op: ir.OpParam}, {Op: ir.OpParam}, {Op: ir.OpStorePointer, A: 0, B: 1},
	}}
	if area > 0 {
		p.StackAreas = []ir.StackArea{{Bytes: area, Align: 8}}
		p.Instructions = append(p.Instructions, ir.Instruction{Op: ir.OpStackAddress, Bits: 64}, ir.Instruction{Op: ir.OpStore64, A: 1, B: 3})
	}
	return p
}

var storePointerFunc = compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}}

func lowerStorePointer(t *testing.T, arch string, tier compile.Tier, p *ir.Program, f compile.Func) (*compile.Unit, error) {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier, Architecture: arch})
	if err != nil {
		t.Fatal(err)
	}
	return compile.Lower(target, p, f)
}

// storePointerPipelines runs check once with the baseline engine (both
// tiers lower with it) and once with every TierOptimized function sent
// through the SSA pipeline.
func storePointerPipelines(t *testing.T, check func(t *testing.T, tiers []compile.Tier)) {
	t.Run("engine", func(t *testing.T) { check(t, []compile.Tier{compile.TierBaseline, compile.TierOptimized}) })
	t.Run("ssa", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		check(t, []compile.Tier{compile.TierOptimized})
	})
}

// TestStorePointerFastPath checks the listing of the barrier's fast path on
// both targets, tiers and pipelines: the flag's address, a 32-bit load of it, a branch
// on it and the plain store, and the slow path out of line after the
// return: the call, the two slots and the jump back to the store.
func TestStorePointerFastPath(t *testing.T) {
	type form struct{ fast, slow []string }
	forms := map[string]form{
		"arm64": {
			fast: []string{
				`movz X16, #<nyanjit\.runtime\.writeBarrier>\[0:16\]`,
				`movk X16, #<nyanjit\.runtime\.writeBarrier>\[16:32\], lsl #16`,
				`movk X16, #<nyanjit\.runtime\.writeBarrier>\[32:48\], lsl #32`,
				`movk X16, #<nyanjit\.runtime\.writeBarrier>\[48:64\], lsl #48`,
				`ldr W16, \[X16(?:, #0)?\]`,
				`cbnz W16, 0x(\w+)`,
				`str X1, \[X0(?:, #0)?\]`,
			},
			slow: []string{
				`movz X16, #<nyanjit\.runtime\.gcWriteBarrier2>\[0:16\]`,
				`movk X16, .*`, `movk X16, .*`, `movk X16, .*`,
				`blr X16`,
				`str X1, \[X25(?:, #0)?\]`,
				`ldr X17, \[X0(?:, #0)?\]`,
				`str X17, \[X25, #8\]`,
				`b 0x(\w+)`,
			},
		},
		"amd64": {
			fast: []string{
				`movabs R11, <nyanjit\.runtime\.writeBarrier>`,
				`mov R11D, dword ptr \[R11\]`,
				`cmp R11D, 0`,
				`jnz 0x(\w+)`,
				`mov qword ptr \[RAX\], RBX`,
			},
			slow: []string{
				`movabs R11, <nyanjit\.runtime\.gcWriteBarrier2>`,
				`call R11`,
				`mov qword ptr \[R11\], RBX`,
				`mov (?:R10|RCX), qword ptr \[RAX\]`,
				`mov qword ptr \[R11 \+ 8\], (?:R10|RCX)`,
				`jmp 0x(\w+)`,
			},
		},
	}
	storePointerPipelines(t, func(t *testing.T, tiers []compile.Tier) {
		for arch, want := range forms {
			for _, tier := range tiers {
				u, err := lowerStorePointer(t, arch, tier, storePointerProgram(0), storePointerFunc)
				if err != nil {
					t.Fatalf("%s tier %v: %v", arch, tier, err)
				}
				listing, err := u.ListingSymbolic()
				if err != nil {
					t.Fatal(err)
				}
				lines := strings.Split(strings.TrimSpace(listing), "\n")
				match := func(at int, patterns []string) (int, []string) {
					var captured []string
					for k, pattern := range patterns {
						if at+k >= len(lines) {
							t.Fatalf("%s: listing ends before %q:\n%s", arch, pattern, listing)
						}
						line := strings.TrimSpace(lines[at+k])
						m := regexp.MustCompile(`^[0-9a-f]+\s+` + pattern + `$`).FindStringSubmatch(line)
						if m == nil {
							t.Fatalf("%s tier %v: line %d is %q, want %q:\n%s", arch, tier, at+k, line, pattern, listing)
						}
						captured = append(captured, m[1:]...)
					}
					return at + len(patterns), captured
				}
				start := -1
				for k, line := range lines {
					if strings.Contains(line, "<nyanjit.runtime.writeBarrier>") {
						start = k
						break
					}
				}
				if start < 0 {
					t.Fatalf("%s: no flag load:\n%s", arch, listing)
				}
				pc := func(text string) uint64 {
					n, err := strconv.ParseUint(text, 16, 64)
					if err != nil {
						t.Fatal(err)
					}
					return n
				}
				end, branch := match(start, want.fast)
				store := pc(strings.Fields(lines[end-1])[0])
				slow := -1
				for k, line := range lines {
					if pc(strings.Fields(line)[0]) == pc(branch[0]) {
						slow = k
					}
				}
				if slow < end {
					t.Fatalf("%s: the slow path at %s is not after the fast path:\n%s", arch, branch[0], listing)
				}
				_, back := match(slow, want.slow)
				if pc(back[0]) != store {
					t.Fatalf("%s: the slow path returns to %s, not to the store at %x:\n%s", arch, back[0], store, listing)
				}
			}
		}
	})
}

// TestStorePointerRefused checks the contexts and targets where Lower
// refuses OpStorePointer.
func TestStorePointerRefused(t *testing.T) {
	platform := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}
	cases := []struct {
		name string
		arch string
		f    compile.Func
		want error
	}{
		{"C ABI", "arm64", compile.Func{ABI: abi.C, Stack: platform}, compile.ErrUnsupported},
		{"ContextForeign", "amd64", compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: platform}, compile.ErrUnsupported},
		{"ContextExternal", "arm64", compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: platform}, compile.ErrUnsupported},
		{"ContextExternal Go", "amd64", compile.Func{ABI: abi.Go, Context: compile.ContextExternal, Stack: platform}, compile.ErrUnsupported},
		{"C ABI managed", "arm64", compile.Func{ABI: abi.C, Context: compile.ContextGoManaged, Stack: platform, AssumePointerFree: true}, compile.ErrUnsupported},
		{"riscv64", "riscv64", storePointerFunc, compile.ErrUnsupported},
		{"386", "386", storePointerFunc, compile.ErrUnsupported},
		{"ppc64le", "ppc64le", storePointerFunc, compile.ErrUnsupported},
		{"loong64", "loong64", storePointerFunc, compile.ErrUnsupported},
		{"no stack", "arm64", compile.Func{ABI: abi.Go}, compile.ErrStackRequired},
	}
	storePointerPipelines(t, func(t *testing.T, tiers []compile.Tier) {
		for _, c := range cases {
			for _, tier := range tiers {
				p := storePointerProgram(0)
				if c.arch == "386" {
					p.Instructions[0].Bits = 32
				}
				_, err := lowerStorePointer(t, c.arch, tier, p, c.f)
				if !errors.Is(err, c.want) {
					t.Errorf("%s tier %v: got %v, want %v", c.name, tier, err, c.want)
				}
			}
		}
	})
}

// TestStorePointerFrameCap checks the frame limit of a function with an
// OpStorePointer: 464 bytes on arm64, 576 on amd64 (StackBytes plus
// CallStackBytes), below the 640 the same function would get without one.
func TestStorePointerFrameCap(t *testing.T) {
	storePointerPipelines(t, func(t *testing.T, tiers []compile.Tier) {
		for arch, limit := range map[string]int{"arm64": 464, "amd64": 576} {
			for _, tier := range tiers {
				fits, over := 0, 0
				for area := 8; area <= 640; area += 8 {
					u, err := lowerStorePointer(t, arch, tier, storePointerProgram(area), storePointerFunc)
					if err == nil {
						r := u.Report()
						if bytes := r.StackBytes() + r.CallStackBytes(); bytes > limit {
							t.Fatalf("%s: %d-byte area: frame %d over %d", arch, area, bytes, limit)
						}
						fits++
						continue
					}
					var limitErr *compile.LimitError
					if !errors.As(err, &limitErr) || limitErr.Kind != compile.LimitFrameBytes || limitErr.Limit != limit || limitErr.Needed <= limit {
						if errors.Is(err, compile.ErrStackRequired) {
							continue // over BytesAvailable
						}
						t.Fatalf("%s: %d-byte area: %v", arch, area, err)
					}
					over++
				}
				if fits == 0 || over == 0 {
					t.Fatalf("%s tier %v: %d areas fit, %d over the cap", arch, tier, fits, over)
				}
			}
		}
	})
}

// TestStorePointerEmitter checks OpStorePointer in a compile.Emitter
// fragment, which the SSA pipeline lowers: listed for both targets with the
// slow path after the exit, and emitted for the host.
func TestStorePointerEmitter(t *testing.T) {
	fragment := &ir.Program{Arity: 0, Result: 3, Instructions: []ir.Instruction{
		{Op: ir.OpConst, Imm: 0x1000}, {Op: ir.OpConst, Imm: 0}, {Op: ir.OpStorePointer, A: 0, B: 1}, {Op: ir.OpConst, Imm: 7},
	}}
	for _, arch := range []string{"arm64", "amd64"} {
		e := compile.NewEmitter()
		if err := e.AppendProgram(fragment); err != nil {
			t.Fatal(err)
		}
		if err := e.Exit(); err != nil {
			t.Fatal(err)
		}
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		listing, err := e.EmitAssembly(target, storePointerFunc)
		if err != nil || !strings.Contains(listing, "nyanjit.runtime.gcWriteBarrier2") {
			t.Fatalf("%s: %v\n%s", arch, err, listing)
		}
		if arch == runtime.GOARCH {
			if _, _, err := e.Emit(target, storePointerFunc); err != nil {
				t.Fatalf("%s: Emit: %v", arch, err)
			}
		}
	}
	e := compile.NewEmitter()
	if err := e.AppendProgram(fragment); err != nil {
		t.Fatal(err)
	}
	if err := e.Exit(); err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "riscv64"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.EmitAssembly(target, storePointerFunc); !errors.Is(err, compile.ErrUnsupported) {
		t.Fatalf("riscv64: %v", err)
	}
}
