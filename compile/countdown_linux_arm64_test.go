package compile_test

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// Advance at most count characters in a NUL-terminated UTF-8 string.
// ASCII takes the direct path. Other bytes either terminate the scan or
// start a loop that skips continuation bytes before the shared decrement.
func TestARM64GuardedCountdown(t *testing.T) {
	b := n.NewBuilder()
	start, count := b.Param(), b.Param()
	ptr, left := b.Var(start), b.Var(count)
	head, slow, more, dec, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	load := func() n.Value { return b.Load8(b.Get(ptr)) }
	advance := func() { b.Set(ptr, b.Add(b.Get(ptr), b.Const(1))) }
	b.Bind(head)
	b.Branch(b.CompareImmediate(b.Get(left), ir.BranchLessEqual, 0), done)
	ch := b.Sub(load(), b.Const(1))
	b.Branch(b.CompareImmediate(ch, ir.BranchAboveEqual, 127), slow)
	advance()
	b.Jump(dec)
	b.Bind(slow)
	b.Branch(b.CompareImmediate(b.Load8(b.Get(ptr)), ir.BranchEqual, 0), done)
	b.Bind(more)
	advance()
	tag := b.And(b.Load8(b.Get(ptr)), b.Const(192))
	b.Branch(b.CompareImmediate(tag, ir.BranchEqual, 128), more)
	b.Bind(dec)
	b.Set(left, b.Sub(b.Get(left), b.Const(1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Get(ptr))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	spec := compile.TargetSpec{Tier: compile.TierOptimized, LoopAlignment: 32}
	f := countdownFunc()
	asm, err := lowerListing(p, spec, f)
	if err != nil {
		t.Fatal(err)
	}
	loadPC := strings.Index(asm, "ldrb ")
	guard, latch, back := strings.Index(asm, "b.le "), strings.Index(asm, "subs X"), strings.Index(asm, "b.ne ")
	if guard < 0 || loadPC <= guard || latch <= loadPC || back <= latch || strings.Contains(asm[guard:latch], "b 0x") || !strings.Contains(asm[back:], "ldrb ") {
		t.Fatalf("want signed guard, fallthrough to subs/b.ne and out-of-line byte scan:\n%s", asm)
	}
	// Only the body is a loop header. A backward jump from the slow
	// path to the shared decrement must not align the decrement too.
	if padLines(asm[loadPC:latch]) != 0 {
		t.Fatalf("padding in the straight path before the decrement:\n%s", asm)
	}
	requireForeign(t)
	code, err := n.Compile(p, spec, f)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	data := onHeap([]byte("a\u00e9\u3042\U0001f63aZ\x00!\x00"))
	base := uintptr(unsafe.Pointer(&data[0]))
	for _, tc := range []struct {
		count int64
		want  uintptr
	}{{-1 << 63, 0}, {-1, 0}, {0, 0}, {1, 1}, {2, 3}, {3, 6}, {4, 10}, {5, 11}, {6, 11}, {1 << 32, 11}} {
		got, err := code.Call(base, uintptr(tc.count))
		if err != nil || got-base != tc.want {
			t.Errorf("count=%d: offset=%d, err=%v, want %d", tc.count, got-base, err, tc.want)
		}
	}
	runtime.KeepAlive(data)
}

// The guard tests y, but the latch decrements x. The scan must continue
// past x == 0 until it reaches the sentinel in the slow arm.
func TestARM64GuardedCountdownOtherRegister(t *testing.T) {
	requireForeign(t)
	b := n.NewBuilder()
	start, count, ylim := b.Param(), b.Param(), b.Param()
	ptr, x, y := b.Var(start), b.Var(count), b.Var(ylim)
	head, slow, dec, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Bind(head)
	b.Branch(b.CompareImmediate(b.Get(y), ir.BranchLessEqual, 0), done)
	ch := b.Load8(b.Get(ptr))
	b.Branch(b.CompareImmediate(ch, ir.BranchAboveEqual, 128), slow)
	b.Set(ptr, b.Add(b.Get(ptr), b.Const(1)))
	b.Jump(dec)
	b.Bind(slow)
	b.Branch(b.CompareImmediate(b.Load8(b.Get(ptr)), ir.BranchEqual, 200), done)
	b.Set(ptr, b.Add(b.Get(ptr), b.Const(1)))
	b.Bind(dec)
	b.Set(x, b.Sub(b.Get(x), b.Const(1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Add(b.Sub(b.Get(ptr), start), b.ShiftLeft(b.Get(x), 32)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	data := onHeap([]byte{1, 2, 3, 150, 4, 5, 6, 7, 8, 9, 10, 200})
	checkCountdownTiers(t, p, compile.TargetSpec{Tier: compile.TierOptimized}, 0xfffffff80000000b, uintptr(unsafe.Pointer(&data[0])), 3, 1)
	runtime.KeepAlive(data)
}

func TestARM64GuardedCountdownSequence(t *testing.T) {
	requireForeign(t)
	for _, loops := range []int{2, 3} {
		t.Run(strconv.Itoa(loops), func(t *testing.T) {
			b := n.NewBuilder()
			start, count := b.Param(), b.Param()
			ptr, left := b.Var(start), b.Var(count)
			for i := range loops {
				if i != 0 {
					b.Set(left, count)
				}
				head, slow, dec, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
				b.Bind(head)
				b.Branch(b.CompareImmediate(b.Get(left), ir.BranchLessEqual, 0), done)
				b.Branch(b.CompareImmediate(b.Load8(b.Get(ptr)), ir.BranchAboveEqual, 128), slow)
				b.Set(ptr, b.Add(b.Get(ptr), b.Const(1)))
				b.Jump(dec)
				b.Bind(slow)
				b.Branch(b.CompareImmediate(b.Load8(b.Get(ptr)), ir.BranchEqual, 255), done)
				b.Set(ptr, b.Add(b.Get(ptr), b.Const(2)))
				b.Bind(dec)
				b.Set(left, b.Sub(b.Get(left), b.Const(1)))
				b.Jump(head)
				b.Bind(done)
			}
			b.Return(b.Sub(b.Get(ptr), start))
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			spec := compile.TargetSpec{Tier: compile.TierOptimized, LoopAlignment: 32}
			asm, err := lowerListing(p, spec, countdownFunc())
			if err != nil {
				t.Fatal(err)
			}
			parts := strings.Split(asm, "b.le ")
			if len(parts) != loops+1 {
				t.Fatalf("want %d guarded loops:\n%s", loops, asm)
			}
			for i, part := range parts[1:] {
				// Each loop has a hot latch and may duplicate it on the slow path.
				pairs := 0
				lines := strings.Split(part, "\n")
				for j, line := range lines {
					if strings.Contains(line, "subs X") && j+1 < len(lines) && strings.Contains(lines[j+1], "b.ne ") {
						pairs++
					}
				}
				if pairs < 1 || pairs > 2 || pairs != strings.Count(part, "subs X") || pairs != strings.Count(part, "b.ne ") {
					t.Fatalf("loop %d: want subs/b.ne on each latch:\n%s", i, asm)
				}
			}
			// Each scan consumes one short byte and one two-byte sequence.
			data := onHeap([]byte{1, 128, 0, 2, 129, 0, 3, 130, 0, 255})
			checkCountdownTiers(t, p, spec, uintptr(3*loops), uintptr(unsafe.Pointer(&data[0])), 2)
			runtime.KeepAlive(data)
		})
	}
}

func countdownFunc() compile.Func {
	return compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
}

func checkCountdownTiers(t *testing.T, p *ir.SealedProgram, spec compile.TargetSpec, want uintptr, args ...uintptr) {
	t.Helper()
	for _, target := range []compile.TargetSpec{{Tier: compile.TierBaseline}, spec} {
		c, err := n.Compile(p, target, countdownFunc())
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Call(args...)
		c.Close()
		if err != nil || got != want {
			t.Errorf("tier %v: got %#x, err=%v, want %#x", target.Tier, got, err, want)
		}
	}
}

func TestARM64GuardedCountdownEarlyLatch(t *testing.T) {
	b := n.NewBuilder()
	start, count := b.Param(), b.Param()
	ptr, left := b.Var(start), b.Var(count)
	head, slow, dec, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	advance := func() { b.Set(ptr, b.Add(b.Get(ptr), b.Const(1))) }
	b.Bind(head)
	b.Branch(b.CompareImmediate(b.Get(left), ir.BranchLessEqual, 0), done)
	ch := b.Sub(b.Load8(b.Get(ptr)), b.Const(1))
	b.Branch(b.CompareImmediate(ch, ir.BranchAboveEqual, 127), slow)
	advance()
	b.Jump(dec)
	b.Bind(slow)
	advance()
	b.Branch(b.CompareImmediate(b.Load8(b.Get(ptr)), ir.BranchBelow, 64), dec)
	advance()
	b.Bind(dec)
	b.Set(left, b.Sub(b.Get(left), b.Const(1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Get(ptr))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	asm, err := lowerListing(p, compile.TargetSpec{Tier: compile.TierOptimized}, countdownFunc())
	if err != nil {
		t.Fatal(err)
	}
	load, hot := strings.Index(asm, "ldrb "), strings.Index(asm, "subs X")
	cold := strings.LastIndex(asm, "subs X")
	if load < 0 || hot <= load || cold <= hot || padLines(asm[load:hot]) != 0 {
		t.Fatalf("want two latches and no hot-path padding:\n%s", asm)
	}
	pc := strings.Fields(asm[:cold])
	target := strings.TrimLeft(pc[len(pc)-1], "0")
	if !strings.Contains(asm[hot:cold], "b.lo 0x"+target+"\n") {
		t.Fatalf("early branch must target the slow decrement:\n%s", asm)
	}
}
