//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64) && !nyanjit_go_write_barrier && !nyanjit_no_split_prologue && !nyanjit_no_goregister && !nyanjit_alloc_check

package scenariofuzz

// The build constraint leaves out the tags that change generated code: the
// 386 child is built without tags.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irconform"
	"github.com/nyanjit/nyanjit/ir"
)

// crossBuildChildEnv makes TestCrossBuild write its digest to the named
// file instead of comparing (the 386 child).
const crossBuildChildEnv = "NYANJIT_CROSSBUILD_OUT"

// crossBuildArchitectures are the targets every sampled program lowers for.
var crossBuildArchitectures = []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"}

// crossBuildProgram is one program of the cross-build digest and the
// context it lowers in.
type crossBuildProgram struct {
	name    string
	p       *ir.SealedProgram
	context compile.Context
}

// hostDependent reports programs whose content depends on the building
// process by design: host-tied views (HostPointerBits), system call
// numbers, and Go function addresses (OpCallGo of a compiled-in address).
func hostDependent(p *ir.SealedProgram) bool {
	if p.HostPointerBits() != 0 {
		return true
	}
	for _, ins := range p.Instructions() {
		if ins.Op == ir.OpSyscall || ins.Op == ir.OpCallGo {
			return true
		}
	}
	return false
}

// crossBuildPrograms builds the irconform corpus and scenario programs of
// every shape, leaving out host-dependent ones (hostDependent). Scenario
// programs take host-independent parameter widths (scenarioWidths gives
// the first parameter the host's pointer width).
func crossBuildPrograms(t *testing.T) []crossBuildProgram {
	var out []crossBuildProgram
	for _, c := range irconform.Cases() {
		p, err := c.Build()
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if len(c.Signature.Params) != 0 || len(c.Signature.Results) != 0 {
			q := p.Clone()
			q.Signature = c.Signature.Clone()
			if p, err = ir.SealOwned(q); err != nil {
				t.Fatal(err)
			}
		}
		if hostDependent(p) {
			continue
		}
		pr := crossBuildProgram{name: "conf/" + c.Name, p: p}
		for _, ins := range p.Instructions() {
			if ins.Op == ir.OpCallC {
				pr.context = compile.ContextForeign
			}
		}
		if ctl := p.Control(); ctl != nil {
			for _, s := range ctl.Steps {
				if !s.IsLabel && s.Term == ir.TermTailCall {
					pr.context = compile.ContextForeign
				}
			}
		}
		out = append(out, pr)
	}
	widths := func(arity int, mixed bool) []uint8 {
		w := scenarioWidths(arity, mixed)
		w[0] = 64
		return w
	}
	for seed := int64(0); seed < 4; seed++ {
		for _, shape := range []int{6, 7, 8, 15, 16, 17, 18, 19, 20, 21} {
			for _, arity := range []int{6, 8} {
				env := scenarioEnv{targets: [2]uint64{0x1000, 0x2000}, widths: [2][]uint8{widths(6, false), widths(arity, shape == 7 && seed%2 == 0)}}
				if shape == 16 {
					env.widths[0] = env.widths[1]
				}
				if shape == 7 && seed%2 == 1 {
					env.floats[1] = fArg(2) | fArg(4)
				}
				p, _, err := scenarioProgram(shape, seed, 120, env)
				if err != nil {
					t.Fatal(err)
				}
				if hostDependent(p) {
					continue
				}
				context := compile.ContextForeign
				if shape == 18 {
					context = compile.ContextNative
				}
				out = append(out, crossBuildProgram{name: fmt.Sprintf("scenario/%d/%d/%d", shape, seed, arity), p: p, context: context})
			}
		}
	}
	return out
}

// crossBuildDigest is one line per program, the hash of its JSON, and for
// one program in four (by name), one line per target and tier with the
// hash of its symbolic listing or its error.
func crossBuildDigest(t *testing.T, programs []crossBuildProgram) []string {
	var lines []string
	for _, pr := range programs {
		data, err := json.Marshal(pr.p.Clone())
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(data)
		lines = append(lines, fmt.Sprintf("%s JSON %x", pr.name, h[:12]))
	}
	for _, arch := range crossBuildArchitectures {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, pr := range programs {
				sample := fnv.New32a()
				sample.Write([]byte(pr.name))
				if sample.Sum32()%4 != 0 {
					continue
				}
				f := compile.Func{ABI: abi.C, Context: pr.context, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
				key := fmt.Sprintf("%s|%s|%d", pr.name, arch, tier)
				unit, err := compile.Lower(target, pr.p, f)
				var listing string
				if err == nil {
					listing, err = unit.ListingSymbolic()
				}
				if err != nil {
					lines = append(lines, fmt.Sprintf("%s ERR %s", key, strings.SplitN(err.Error(), "\n", 2)[0]))
					continue
				}
				h := sha256.Sum256([]byte(listing))
				lines = append(lines, fmt.Sprintf("%s OK %x", key, h[:12]))
			}
		}
	}
	return lines
}

// TestCrossBuild checks that programs built in a 64-bit process and in a
// 386 one are the same programs: equal JSON, and equal symbolic listings
// on six targets at both tiers for a sample. Native widths make that
// possible; a Builder that bakes in the host's width, or a lowering that
// reads the host's (strconv.IntSize) instead of the target's, fails it. A
// 64-bit host builds this package for GOARCH=386 and runs it, under
// qemu-i386 (with QEMU_LD_PREFIX, a 386 sysroot) where it cannot run 386
// code itself; without a Go toolchain or a way to run the child the test
// skips. compile/varfuzz's TestCrossBuild does the same for the Var sweep.
func TestCrossBuild(t *testing.T) {
	if out := os.Getenv(crossBuildChildEnv); out != "" {
		lines := crossBuildDigest(t, crossBuildPrograms(t))
		if err := os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if strconv.IntSize != 64 || testing.Short() {
		t.Skip("the 64-bit parent builds and runs the 386 child")
	}
	got := crossBuildChild(t)
	want := crossBuildDigest(t, crossBuildPrograms(t))
	if len(got) != len(want) {
		t.Fatalf("the 386 child wrote %d lines, this process %d", len(got), len(want))
	}
	bad := 0
	for i := range want {
		if got[i] != want[i] {
			if bad++; bad <= 20 {
				t.Errorf("built on 386:   %s\nbuilt on %s: %s", got[i], runtime.GOARCH, want[i])
			}
		}
	}
	if bad != 0 {
		t.Fatalf("%d of %d lines differ", bad, len(want))
	}
	t.Logf("%d lines equal", len(want))
}

// crossBuildChild builds this package's tests for 386, runs TestCrossBuild
// there and returns the digest it wrote, or skips the test when it cannot.
func crossBuildChild(t *testing.T) []string {
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goTool); err != nil {
		if goTool, err = exec.LookPath("go"); err != nil {
			t.Skip("no Go toolchain to build the 386 child")
		}
	}
	var runner []string
	if runtime.GOARCH != "amd64" {
		qemu, err := exec.LookPath("qemu-i386")
		if err != nil {
			t.Skip("no qemu-i386 to run the 386 child")
		}
		runner = []string{qemu}
	}
	timeout := 15 * time.Minute
	if d, ok := t.Deadline(); ok {
		timeout = time.Until(d) - 30*time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "crossbuild386.test")
	build := exec.CommandContext(ctx, goTool, "test", "-c", "-o", binary, ".")
	build.Env = append(os.Environ(), "GOARCH=386", "CGO_ENABLED=0", "GOFLAGS=-buildvcs=false")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the 386 child: %v\n%s", err, out)
	}
	f, err := elf.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		data := make([]byte, p.Filesz)
		if _, err := p.ReadAt(data, 0); err != nil {
			t.Fatal(err)
		}
		root := "/"
		if prefix := os.Getenv("QEMU_LD_PREFIX"); prefix != "" && runner != nil {
			root = prefix
		}
		interp := strings.TrimRight(string(data), "\x00")
		if _, err := os.Stat(filepath.Join(root, interp)); err != nil {
			f.Close()
			t.Skipf("no 386 loader %s under %s (set QEMU_LD_PREFIX to a 386 sysroot)", interp, root)
		}
	}
	f.Close()
	digest := filepath.Join(dir, "digest.txt")
	args := append(runner, binary, "-test.run=^TestCrossBuild$", "-test.count=1")
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = append(os.Environ(), crossBuildChildEnv+"="+digest)
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if runner == nil && !errors.As(err, &exit) {
			t.Skipf("this host does not run 386 code: %v", err)
		}
		t.Fatalf("the 386 child: %v\n%s", err, out)
	}
	file, err := os.Open(digest)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var lines []string
	for s := bufio.NewScanner(file); s.Scan(); {
		lines = append(lines, s.Text())
	}
	return lines
}
