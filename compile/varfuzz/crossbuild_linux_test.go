//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64) && !nyanjit_go_write_barrier && !nyanjit_no_split_prologue && !nyanjit_no_goregister && !nyanjit_alloc_check

package varfuzz

// The build constraint leaves out the tags that change generated code: the
// 386 child is built without tags. compile/scenariofuzz's TestCrossBuild
// does the same for the irconform corpus and scenario programs.

import (
	"bufio"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// crossBuildChildEnv makes TestCrossBuild write its digest to the named
// file instead of comparing (the 386 child).
const crossBuildChildEnv = "NYANJIT_CROSSBUILD_OUT"

// crossBuildDigest builds the sweep's leaf programs (calls bind host
// addresses), integer and floating-point, and gives one line per program
// with the hash of its JSON and, for every fourth, one line per target and
// tier with the hash of its symbolic listing or its error.
func crossBuildDigest(t *testing.T) []string {
	var lines []string
	for index := uint64(0); index < 48; index++ {
		for _, fp := range []bool{false, true} {
			name := fmt.Sprintf("var/%d/fp=%t", index, fp)
			b, _, emErr := Emit(generateBytes(sweepBytes(index), int64(index), fp, false), &Targets{})
			if emErr != "" {
				lines = append(lines, name+" EMIT "+emErr)
				continue
			}
			p, err := b.Finish()
			if err != nil {
				lines = append(lines, name+" BUILD "+err.Error())
				continue
			}
			data, err := json.Marshal(p.Clone())
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.Sum256(data)
			lines = append(lines, fmt.Sprintf("%s JSON %x", name, h[:12]))
			if index%4 != 0 {
				continue
			}
			for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					key := fmt.Sprintf("%s|%s|%d", name, arch, tier)
					unit, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}})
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
	}
	return lines
}

// TestCrossBuild checks that the sweep's leaf programs built in a 64-bit
// process and in a 386 one are equal, as JSON and as symbolic listings on
// six targets at both tiers (see compile/scenariofuzz's TestCrossBuild). A
// 64-bit host builds this package for GOARCH=386 and runs it, under
// qemu-i386 (with QEMU_LD_PREFIX, a 386 sysroot) where it cannot run 386
// code itself; without a Go toolchain or a way to run the child the test
// skips.
func TestCrossBuild(t *testing.T) {
	if out := os.Getenv(crossBuildChildEnv); out != "" {
		if err := os.WriteFile(out, []byte(strings.Join(crossBuildDigest(t), "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if runtime.GOARCH == "386" || testing.Short() {
		t.Skip("the 64-bit parent builds and runs the 386 child")
	}
	got := crossBuildChild(t)
	want := crossBuildDigest(t)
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
