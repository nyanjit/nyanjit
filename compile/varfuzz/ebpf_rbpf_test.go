package varfuzz

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// rbpfVM is the rbpf runner of testdata/rbpfvm, built with cargo, which
// runs linked programs with r1 pointing at their memory.
type rbpfVM struct {
	cmd *exec.Cmd
	in  *bufio.Writer
	out *bufio.Reader
}

// startRBPF builds and starts the runner, or skips t without cargo or the
// crate in cargo's offline cache.
func startRBPF(t *testing.T) *rbpfVM {
	t.Helper()
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("no cargo")
	}
	dir := t.TempDir()
	build := exec.Command(cargo, "build", "--offline", "--release", "--quiet",
		"--manifest-path", filepath.Join("testdata", "rbpfvm", "Cargo.toml"), "--target-dir", dir)
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build the rbpf runner offline: %v\n%s", err, out)
	}
	cmd := exec.Command(filepath.Join(dir, "release", "nyanjit-rbpfvm"))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	vm := &rbpfVM{cmd: cmd, in: bufio.NewWriter(stdin), out: bufio.NewReader(stdout)}
	t.Cleanup(func() {
		stdin.Close()
		cmd.Wait()
	})
	return vm
}

// run executes p with memory and returns its result and the memory after,
// or rbpf's error.
func (vm *rbpfVM) run(p *targetebpf.Program, memory []byte) (uint64, []byte, error) {
	w := func(v uint32) { binary.Write(vm.in, binary.LittleEndian, v) }
	w(uint32(len(p.Code)))
	vm.in.Write(p.Code)
	w(uint32(len(p.Functions)))
	for _, f := range p.Functions {
		w(uint32(f.Start))
		binary.Write(vm.in, binary.LittleEndian, uint16(f.StackBytes))
	}
	w(uint32(len(memory)))
	vm.in.Write(memory)
	if err := vm.in.Flush(); err != nil {
		return 0, nil, err
	}
	status, err := vm.out.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	if status != 0 {
		var n uint32
		if err := binary.Read(vm.out, binary.LittleEndian, &n); err != nil {
			return 0, nil, err
		}
		message := make([]byte, n)
		if _, err := io.ReadFull(vm.out, message); err != nil {
			return 0, nil, err
		}
		return 0, nil, fmt.Errorf("rbpf: %s", message)
	}
	var result uint64
	if err := binary.Read(vm.out, binary.LittleEndian, &result); err != nil {
		return 0, nil, err
	}
	after := make([]byte, len(memory))
	if _, err := io.ReadFull(vm.out, after); err != nil {
		return 0, nil, err
	}
	return result, after, nil
}

// TestEBPFRBPF runs random programs, lowered for eBPF at both tiers under
// a 64 KiB region, on rbpf, an eBPF VM NyanJIT shares no code with, and
// compares with the Program interpreter and the test interpreter. rbpf
// passes only r1, the memory, so an entry without IR parameters loads the
// program's three operands from the region and calls it; the program's
// calls go to the varfuzz leaves, and its floating point to the softfloat
// functions Link adds. rbpf 0.4.3 has no atomics and no cpu v4 forms, so
// the code is cpu v3, and one 512-byte stack for a whole call chain, so a
// program whose frames along its calls add up to more is skipped (whether
// a chain fits is the consumer's question; Link reports the frames).
func TestEBPFRBPF(t *testing.T) {
	vm := startRBPF(t)
	count := 300
	if testing.Short() {
		count = 40
	}
	if v, err := strconv.Atoi(os.Getenv("NYANJIT_VAR_SWEEP")); err == nil && v > 0 {
		count = v
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: tier, RegionBits: 16})
		if err != nil {
			t.Fatal(err)
		}
		listing := ""
		lower := func(name string, p ir.Input) targetebpf.LinkFunction {
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if name == "body" {
				listing, _ = u.Listing()
			}
			code, relocs := ebpfUnitCode(t, u)
			return targetebpf.LinkFunction{Name: name, Code: code, Relocations: relocs, StackBytes: u.Report().StackBytes()}
		}
		mb := n.NewBuilder()
		args := []n.Value{mb.Load64(mb.Const(0)), mb.Load64(mb.Const(8)), mb.Load64(mb.Const(16))}
		mb.Return(mb.CallC(mb.Symbol("body"), args...))
		mainProgram, err := mb.Finish()
		if err != nil {
			t.Fatal(err)
		}
		entry := lower("main", mainProgram)
		var leaves []targetebpf.LinkFunction
		for arity := 1; arity <= 3; arity++ {
			p, err := nativeLeafProgram(arity)
			if err != nil {
				t.Fatal(err)
			}
			leaves = append(leaves, lower(fmt.Sprintf("leaf%d", arity), p))
		}
		for _, shape := range []struct{ fp, calls bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
			accepted, deep, failures := 0, 0, 0
			for index := int64(0); accepted < count; index++ {
				p := generateBytes(sweepBytes(uint64(index)), index, shape.fp, shape.calls)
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
				body, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				functions := []targetebpf.LinkFunction{entry, lower("body", body)}
				if shape.calls {
					functions = append(functions, leaves...)
				}
				program, err := targetebpf.Link(functions, nil)
				if err != nil {
					t.Fatal(err)
				}
				// rbpf keeps one 512-byte stack for the whole call chain,
				// as the kernel does: main, body and the deepest callee
				// (a leaf or a softfloat function) must fit in it together.
				chain, callee := 0, 0
				for _, fn := range program.Functions {
					switch fn.Name {
					case "main", "body":
						chain += fn.StackBytes
					default:
						callee = max(callee, fn.StackBytes)
					}
				}
				if chain+callee > 512 {
					deep++
					continue
				}
				memory := make([]byte, 1<<16+8)
				for i, v := range params {
					binary.LittleEndian.PutUint64(memory[8*i:], v)
				}
				got, _, err := vm.run(program, memory)
				local, localErr := runVM(program.Code, 0, [5]uint64{vmRegionBase}, append([]byte(nil), memory...), 1<<22)
				if err != nil || got != want || localErr != nil || local != want {
					failures++
					if failures <= 5 {
						t.Errorf("tier %v fp %v calls %v seed%d: rbpf %#x (%v), interpreter %#x (%v), want %#x\n%s", tier, shape.fp, shape.calls, index, got, err, local, localErr, want, src)
						if failures == 1 {
							t.Logf("body:\n%s", listing)
						}
					}
				}
			}
			t.Logf("rbpf: tier %v, fp %v, calls %v: %d programs, %d beyond rbpf's 512-byte call stack, %d failures", tier, shape.fp, shape.calls, accepted, deep, failures)
		}
	}
}
