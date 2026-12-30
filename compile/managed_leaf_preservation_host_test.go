//go:build linux || (darwin && arm64)

package compile_test

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/abicheck"
)

// pressurePreserved lists C-preserved registers that register pressure
// can allocate in a Go ABI entry; at least half of them are allocated, as
// the allocator chooses. 386 allocates none of them.
var pressurePreserved = map[string][]string{
	"amd64":   {"RBX", "R12", "R13", "R15"},
	"arm64":   {"X19", "X20", "X21", "X22", "X23", "X24", "X25", "X26", "X27"},
	"ppc64le": {"R14", "R15", "R16", "R17", "R18", "R19", "R20", "R21", "R22", "R23", "R24", "R25", "R26", "R27", "R28", "R31"},
	"riscv64": {"X18", "X19", "X20", "X21", "X22", "X23", "X24", "X25", "X26"},
	"loong64": {"R24", "R25", "R26", "R27", "R28", "R31"},
}

func TestManagedLeafPreservesAllocatedRegisters(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		t.Run(fmt.Sprintf("tier%d", tier), func(t *testing.T) {
			managedTier = tier
			defer func() { managedTier = compile.TierOptimized }()
			testManagedLeafPreservesAllocatedRegisters(t)
		})
	}
}

func testManagedLeafPreservesAllocatedRegisters(t *testing.T) {
	b := n.NewBuilder()
	x := b.Param()
	const count = 30
	vars := make([]n.Var, count)
	for k := range vars {
		vars[k] = b.Var(b.Add(x, b.Const(uint64(k))))
	}
	loop, done := b.NewLabel(), b.NewLabel()
	b.Jump(loop)
	b.Bind(loop)
	values := make([]n.Value, count)
	for k := range vars {
		values[k] = b.Get(vars[k])
	}
	for k := range vars {
		b.Set(vars[k], b.Add(b.Mul(values[k], b.Const(3)), values[(k+1)%count]))
	}
	b.Jump(done)
	b.Bind(done)
	sum := b.Get(vars[0])
	for _, v := range vars[1:] {
		sum = b.Add(sum, b.Get(v))
	}
	b.Return(sum)
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	fn := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true}
	// Go entry reports the registers used by the same allocation without C
	// preservation hiding their writes from the report.
	report, err := lowerReport(p, managedSpec(), fn)
	if err != nil {
		t.Fatal(err)
	}
	listed := pressurePreserved[runtime.GOARCH]
	allocated := 0
	for _, name := range listed {
		if slices.Contains(report.ClobberedRegisters(), name) {
			allocated++
		}
	}
	if 2*allocated < len(listed) {
		t.Fatalf("pressure allocated %d of %v: %v", allocated, listed, report.ClobberedRegisters())
	}
	fn.ABI = abi.C
	native := fn
	native.Context = compile.ContextNative
	workspace := native
	workspace.Stack = compile.StackPolicy{Practice: abi.StackNoUse}
	for name, cfn := range map[string]compile.Func{"managed": fn, "native": native, "workspace": workspace} {
		t.Run(name, func(t *testing.T) {
			tmpl, err := lowerTemplate(p, managedSpec(), cfn)
			if runtime.GOARCH == "386" && cfn.Context == compile.ContextGoManaged && errors.Is(err, compile.ErrBackendLimit) {
				t.Skip("the managed frame exceeds the 386 stack limit:", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			args := execution.Words(uint64(11))
			want := uintptr(4 * (count*11 + count*(count-1)/2))
			if cfn.Context == compile.ContextGoManaged && compile.SplitPrologues {
				// The split slow path runs before the C saves and needs
				// the spill area reserved by the managed trampoline.
				if _, err := abicheck.CheckPreserved(tmpl, args...); !errors.Is(err, abicheck.ErrUnsupported) {
					t.Fatalf("raw checker accepted a splittable entry: %v", err)
				}
				if goregister.Supported() {
					checkManagedLeafResult(t, tmpl, args, want)
				}
				return
			}
			res, err := abicheck.CheckPreserved(tmpl, args...)
			if cfn.Context == compile.ContextGoManaged && !goregister.Supported() {
				if !errors.Is(err, abicheck.ErrUnsupported) {
					t.Fatalf("managed entry without goregister: got %v, want ErrUnsupported", err)
				}
				t.Skip("Go-managed entries need goregister")
			}
			if r := tmpl.Report(); runtime.GOARCH == "386" && r.StackBytes()+r.CallStackBytes() > 240 {
				// A 386 NOSPLIT caller cannot host this frame.
				if !errors.Is(err, abicheck.ErrUnsupported) {
					t.Fatalf("%d-byte frame: got %v, want ErrUnsupported", r.StackBytes(), err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if res.Return != want {
				t.Fatalf("got %d want %d", res.Return, want)
			}
			if len(res.Clobbered) != 0 {
				t.Fatalf("callee-preserved register, g or SP changed: %v", res.Clobbered)
			}
		})
	}
}

func checkManagedLeafResult(t *testing.T, tmpl *execution.Template, args []uintptr, want uintptr) {
	t.Helper()
	code, err := tmpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	got, err := code.Call(args...)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %d want %d", got, want)
	}
}
