//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

const stackGuardEnv = "NYANJIT_STACK_GUARD"

// Guard-test layout, from low addresses up: a victim of 64 KiB, mapped
// shared from a file the parent reads afterwards, a 4 KiB PROT_NONE guard,
// and the stack a CheckpointStart entry runs on, smaller than its frame.
const (
	guardVictim = 64 << 10
	guardPage   = 4 << 10
)

// bigFrameEntry is a C entry of one argument with a frame of about words
// words: it fills the lowest and the highest word of a stack area that
// size, then resumes record with the sum of what it reads back. An entry
// that moved SP without touching the frame first would write the lowest
// word wherever SP landed. It resumes with its argument plus 3.
func bigFrameEntry(env cpEnv, record uintptr, words int) func(*n.Builder) {
	return func(b *n.Builder) {
		v := b.ParamNative()
		var area n.Data
		switch words {
		case 1024:
			area = n.StackData[[1024]uint64](b)
		case 2000:
			area = n.StackData[[2000]uint64](b)
		default:
			area = n.StackData[[4000]uint64](b)
		}
		low, high := area.At("[0]"), area.At(fmt.Sprintf("[%d]", words-1))
		low.Store(b.Const(1))
		high.Store(b.Const(2))
		sum := b.Add(v, b.CastNative(b.Add(low.Load(), high.Load())))
		b.Resume(b.ConstNative(uint64(record)), sum, env.key(b))
	}
}

// guardStarter lowers m(stackTop): a Checkpoint of record A, whose first
// return starts entry on the stack below stackTop with 40 and resumes it;
// the second returns the entry's value.
func guardStarter(t *testing.T, tier compile.Tier, env cpEnv, entry uintptr) func(uintptr) uintptr {
	m := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
		stack := b.ParamNative()
		r := b.Checkpoint(b.ConstNative(uint64(env.record(0))), env.key(b))
		old := env.increment(b)
		again := b.NewLabel()
		b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
		b.CheckpointStart(b.ConstNative(uint64(env.record(1))), stack, b.ConstNative(uint64(entry)), env.key(b))
		b.Resume(b.ConstNative(uint64(env.record(1))), b.ConstNative(40), env.key(b))
		b.Bind(again)
		b.Return(r)
	})
	return func(top uintptr) uintptr {
		env.words[1] = 0
		got := cpCall(t, m, top)
		runtime.KeepAlive(env.words)
		return got
	}
}

// guardCases are the frames' sizes in 8-byte words, about 8 KiB and
// about 32 KiB (16 KiB on 386, whose spill words are 4 bytes; near the
// largest a function's 4,096 spill words allow), and the stacks they run
// on, which put the guard at different depths of the frame.
var guardCases = map[string]struct{ words, stack int }{
	"8k/4k":      {1024, 4 << 10},
	"large/8k":   {4000, 8 << 10},
	"large/half": {4000, 16000},
}

func init() {
	if runtime.GOARCH == "386" {
		guardCases["large/8k"] = struct{ words, stack int }{2000, 8 << 10}
		guardCases["large/half"] = struct{ words, stack int }{2000, 8000}
	}
}

// TestStackProbeGuard runs entries with frames of about 8 KiB and 32 KiB
// (16 KiB on 386) on CheckpointStart stacks of 4 KiB, 8 KiB and half the
// frame above a 4 KiB PROT_NONE guard,
// in a child process at both tiers: their stack probes must fault inside
// the guard, so that the child dies of SIGSEGV with the fault address in
// the guard (except under QEMU for ppc64le, which reports another
// address), and the victim mapping below the guard keeps its contents. As
// a control, the same entries run in this process on a stack large enough
// for them and resume with 40+1+2.
func TestStackProbeGuard(t *testing.T) {
	requireForeign(t)
	if mode := os.Getenv(stackGuardEnv); mode != "" {
		stackGuardChild(t, mode)
		return
	}
	for _, tier := range checkpointTiers {
		for name, c := range guardCases {
			env := newCPEnv()
			entry := bfEntry(t, bfCode(t, tier, checkpointFunc, bigFrameEntry(env, env.record(0), c.words)))
			top := cpStackOf(t, 2<<20)
			if got := guardStarter(t, tier, env, entry)(top); got != 43 {
				t.Errorf("tier %d %s on a large stack: got %d, want 43", tier, name, got)
			}

			victim, err := os.CreateTemp(t.TempDir(), "victim")
			if err != nil {
				t.Fatal(err)
			}
			canary := bytes.Repeat([]byte{0xa5, 0x5a, 0xc3, 0x3c}, guardVictim/4)
			if _, err := victim.Write(canary); err != nil {
				t.Fatal(err)
			}
			mode := fmt.Sprintf("%d %s", tier, name)
			cmd := exec.Command(os.Args[0], "-test.run=^TestStackProbeGuard$", "-test.count=1", "-test.v")
			cmd.Env = append(os.Environ(), stackGuardEnv+"="+mode, "GOTRACEBACK=single")
			cmd.ExtraFiles = []*os.File{victim}
			out, err := cmd.CombinedOutput()
			victim.Close()
			if err == nil {
				t.Errorf("%s: child succeeded:\n%s", mode, out)
				continue
			}
			text := string(out)
			if !strings.Contains(text, "SIGSEGV") {
				t.Errorf("%s: child failed without SIGSEGV: %v\n%s", mode, err, text)
			}
			if got, err := os.ReadFile(victim.Name()); err != nil || !bytes.Equal(got, canary) {
				t.Errorf("%s: the victim below the guard changed (%v)", mode, err)
			}
			guard := regexp.MustCompile(`GUARD 0x([0-9a-f]+) 0x([0-9a-f]+)`).FindStringSubmatch(text)
			fault := regexp.MustCompile(`addr=0x([0-9a-f]+)`).FindStringSubmatch(text)
			if guard == nil || fault == nil {
				t.Errorf("%s: no guard or fault address:\n%s", mode, text)
				continue
			}
			lo, _ := strconv.ParseUint(guard[1], 16, 64)
			hi, _ := strconv.ParseUint(guard[2], 16, 64)
			addr, _ := strconv.ParseUint(fault[1], 16, 64)
			if runtime.GOARCH == "ppc64le" && addr < 0x1000 {
				// QEMU's ppc64le reports the fault without its address.
				t.Logf("%s: fault reported at %#x, guard [%#x, %#x)", mode, addr, lo, hi)
				continue
			}
			t.Logf("%s: fault at %#x, guard [%#x, %#x)", mode, addr, lo, hi)
			if addr < lo || addr >= hi {
				t.Errorf("%s: fault at %#x, outside the guard [%#x, %#x):\n%s", mode, addr, lo, hi, text)
			}
		}
	}
}

// stackGuardChild maps the layout, with the victim from file descriptor 3,
// and runs mode's entry on its stack, which must not return.
func stackGuardChild(t *testing.T, mode string) {
	var tier compile.Tier
	var name string
	if _, err := fmt.Sscanf(mode, "%d %s", &tier, &name); err != nil {
		t.Fatal(err)
	}
	stack := guardCases[name].stack
	region, err := syscall.Mmap(-1, 0, guardVictim+guardPage+stack, syscall.PROT_NONE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		t.Fatal(err)
	}
	base := uintptr(unsafe.Pointer(unsafe.SliceData(region)))
	if err := mmapFixedShared(base, guardVictim, 3); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mprotect(region[guardVictim+guardPage:], syscall.PROT_READ|syscall.PROT_WRITE); err != nil {
		t.Fatal(err)
	}
	env := newCPEnv()
	entry := bfEntry(t, bfCode(t, tier, checkpointFunc, bigFrameEntry(env, env.record(0), guardCases[name].words)))
	start := guardStarter(t, tier, env, entry)
	fmt.Fprintf(os.Stderr, "GUARD %#x %#x\n", base+guardVictim, base+guardVictim+guardPage)
	got := start(base + uintptr(len(region)))
	t.Fatalf("%s: returned %d", mode, got)
}

// cpStackOf returns the top of a fresh stack of size bytes.
func cpStackOf(t *testing.T, size int) uintptr {
	t.Helper()
	mem, err := syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Munmap(mem) })
	return uintptr(unsafe.Pointer(unsafe.SliceData(mem))) + uintptr(len(mem))
}
