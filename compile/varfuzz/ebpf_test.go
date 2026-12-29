package varfuzz

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestEBPFInterpreterCopy keeps varfuzz's copy of the eBPF test interpreter
// identical to backend/target/ebpf/vm_test.go.
func TestEBPFInterpreterCopy(t *testing.T) {
	original, err := os.ReadFile("../../backend/target/ebpf/vm_test.go")
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile("ebpf_vm_copy_test.go")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(string(original), "package ebpf", "// Code copied from backend/target/ebpf/vm_test.go; TestEBPFInterpreterCopy\n// keeps it identical. DO NOT EDIT.\n\npackage varfuzz", 1)
	if string(copied) != want {
		t.Fatal("compile/varfuzz/ebpf_vm_copy_test.go differs from backend/target/ebpf/vm_test.go: copy it again")
	}
}

// ebpfLink lowers the entry and the call leaves for eBPF and links them into
// one image, the entry first. With a Stream unit of the entry, it also
// checks that the Stream's code is Lower's.
func ebpfLink(t *testing.T, target compile.Target, f compile.Func, entry *ir.SealedProgram, stream *compile.Unit, leaves bool) ([]byte, string, error) {
	t.Helper()
	programs := []*ir.SealedProgram{entry}
	names := []string{"entry"}
	if leaves {
		for arity := 1; arity <= 3; arity++ {
			p, err := nativeLeafProgram(arity)
			if err != nil {
				t.Fatal(err)
			}
			programs, names = append(programs, p), append(names, fmt.Sprintf("leaf%d", arity))
		}
	}
	var functions []targetebpf.LinkFunction
	listing := ""
	for i, p := range programs {
		u, err := compile.Lower(target, p, f)
		if err != nil {
			return nil, "", err
		}
		code, relocs := ebpfUnitCode(t, u)
		if i == 0 {
			listing, _ = u.Listing()
			if stream != nil {
				got, gotRelocs := ebpfUnitCode(t, stream)
				if !bytes.Equal(got, code) || !slices.Equal(gotRelocs, relocs) {
					s, _ := stream.Listing()
					t.Fatalf("the Stream's code differs from Lower's:\n%s\nwant:\n%s", s, listing)
				}
			}
		}
		functions = append(functions, targetebpf.LinkFunction{Name: names[i], Code: code, Relocations: relocs, StackBytes: u.Report().StackBytes()})
	}
	// Link adds the softfloat functions that floating point calls.
	linked, err := targetebpf.Link(functions, nil)
	if err != nil {
		t.Fatal(err)
	}
	return linked.Code, listing, nil
}

// ebpfUnitCode returns u's code, with placeholder values for the lddw
// symbols that a link patches, and its relocations; direct calls keep their
// zero imm until the link.
func ebpfUnitCode(t *testing.T, u *compile.Unit) ([]byte, []machine.Relocation) {
	t.Helper()
	tpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	placeholders := map[string]uint64{}
	for _, r := range tpl.Relocations() {
		placeholders[r.Symbol] = 1
	}
	code, err := tpl.Bytes(placeholders)
	if err != nil {
		t.Fatal(err)
	}
	return code, tpl.Relocations()
}

// TestEBPFIntegerSweep lowers random integer programs, with and without
// calls, for eBPF at both tiers, runs them in the test interpreter and
// compares with the Program interpreter. Each program is also lowered
// through a Stream, whose code must be Lower's. TierOptimized takes the
// baseline engine where it can; TestEBPFIntegerSweepSSA covers the SSA
// pipeline. EBPF_SWEEP_TIERS=optimized limits the sweep to that tier. Each
// tier runs the programs again with a 64 KiB region (TargetSpec.RegionBits):
// the base is a hidden first argument, which calls to the leaves pass on and
// calls to softfloat functions do not; and again with the "v4" and
// "atomics" CPU extensions.
func TestEBPFIntegerSweep(t *testing.T) {
	count := 400
	if testing.Short() {
		count = 60
	}
	if s := os.Getenv("NYANJIT_VAR_SWEEP"); s != "" {
		v, e := strconv.Atoi(s)
		if e != nil || v < 1 {
			t.Fatal("invalid NYANJIT_VAR_SWEEP")
		}
		count = v
	}
	tiers := []compile.Tier{compile.TierBaseline, compile.TierOptimized}
	if os.Getenv("EBPF_SWEEP_TIERS") == "optimized" {
		tiers = tiers[1:]
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
	names := map[compile.Tier]string{compile.TierBaseline: "baseline", compile.TierOptimized: "optimized"}
	type sweep struct {
		tier       compile.Tier
		region     uint8
		extensions []string
	}
	var sweeps []sweep
	for _, tier := range tiers {
		sweeps = append(sweeps, sweep{tier, 0, nil}, sweep{tier, 16, nil}, sweep{tier, 0, []string{"v4", "atomics"}})
	}
	for _, sw := range sweeps {
		tier := sw.tier
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: tier, RegionBits: sw.region, CPU: abi.CPUProfile{Extensions: sw.extensions}})
		if err != nil {
			t.Fatal(err)
		}
		name := names[tier]
		if sw.region != 0 {
			name += " region"
		}
		if sw.extensions != nil {
			name += " " + strings.Join(sw.extensions, "+")
		}
		for _, shape := range []struct{ fp, calls bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
			fp, calls := shape.fp, shape.calls
			accepted, limits, failures := 0, 0, 0
			for index := int64(0); accepted < count; index++ {
				p := generateBytes(sweepBytes(uint64(index)), index, fp, calls)
				params := [3]uint64{uint64(index) * 0x8123456789abcdef, uint64(uint32(index)), uint64(index) ^ 0x88776655}
				want, bad := Interpret(p, params)
				if bad != "" {
					continue
				}
				accepted++
				b, src, why := Emit(p, &Targets{symbolic: true})
				if why != "" {
					t.Fatalf("emit %s", why)
				}
				prog, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				sb, _, _ := emitWith(p, &Targets{symbolic: true}, n.NewBuilderFor(target, f))
				stream, streamErr := sb.Lower()
				code, listing, err := ebpfLink(t, target, f, prog, stream, calls)
				if err != nil {
					if errors.Is(err, compile.ErrBackendLimit) {
						if !errors.Is(streamErr, compile.ErrBackendLimit) {
							t.Fatalf("%s fp %v calls %v seed%d: Lower %v, Stream %v", name, fp, calls, index, err, streamErr)
						}
						limits++
						continue
					}
					t.Fatalf("%s fp %v calls %v seed%d lower: %v\n%s", name, fp, calls, index, err, src)
				}
				if streamErr != nil {
					t.Fatalf("%s fp %v calls %v seed%d Stream: %v\n%s", name, fp, calls, index, streamErr, src)
				}
				args, memory := [5]uint64{params[0], params[1], params[2]}, []byte(nil)
				if sw.region != 0 {
					// r1 is the region's base, the parameters follow.
					args, memory = [5]uint64{0, params[0], params[1], params[2]}, make([]byte, 1<<16+8)
				}
				got, err := runVM(code, 0, args, memory, 1<<22)
				if err != nil || got != want {
					failures++
					if failures <= 5 {
						t.Errorf("%s fp %v calls %v seed%d: got %#x want %#x err %v\n%s\n%s", name, fp, calls, index, got, want, err, src, listing)
					}
				}
			}
			t.Logf("eBPF programs (%s, fp %v, calls %v) %d, over limits %d, failures %d", name, fp, calls, accepted, limits, failures)
			if failures > 0 {
				t.Fatalf("%d of %d failed", failures, accepted)
			}
		}
	}
}

// TestEBPFIntegerSweepSSA runs TestEBPFIntegerSweep at TierOptimized with
// every program taking the SSA pipeline (NYANJIT_INTERNAL_OPTIMIZED=ssa,
// read when the package initializes, so in a child process).
func TestEBPFIntegerSweepSSA(t *testing.T) {
	if os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa" {
		t.Skip("the child runs TestEBPFIntegerSweep")
	}
	args := []string{"-test.run", "^TestEBPFIntegerSweep$", "-test.v"}
	if testing.Short() {
		args = append(args, "-test.short")
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "NYANJIT_INTERNAL_OPTIMIZED=ssa", "EBPF_SWEEP_TIERS=optimized")
	out, err := cmd.CombinedOutput()
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "eBPF programs") {
			t.Log(strings.TrimSpace(line))
		}
	}
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
