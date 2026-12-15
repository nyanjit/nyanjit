//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// checkpointFunc is the Func of every function the checkpoint tests compile:
// a C entry of ContextForeign with a platform stack.
var checkpointFunc = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}

// checkpointTiers are the tiers the execution tests lower at.
var checkpointTiers = []compile.Tier{compile.TierBaseline, compile.TierOptimized}

// cpEnv holds the memory a checkpoint test's functions share: the key word,
// which holds a nonzero random secret, a counter and three records, all on
// the heap.
type cpEnv struct {
	words *[16]uintptr
}

func newCPEnv() cpEnv {
	e := cpEnv{words: onHeap(new([16]uintptr))}
	for e.words[0] == 0 {
		e.words[0] = uintptr(rand.Uint64())
	}
	return e
}

func (e cpEnv) addr(word int) uintptr { return uintptr(unsafe.Pointer(&e.words[word])) }

// key loads the secret, as a program does.
func (e cpEnv) key(b *n.Builder) n.Value {
	return loadNative(b, b.ConstNative(uint64(e.addr(0))))
}

// counter is word 1; records start at words 2, 5 and 8.
func (e cpEnv) counter() uintptr     { return e.addr(1) }
func (e cpEnv) record(k int) uintptr { return e.addr(2 + 3*k) }

// increment adds one to the counter in memory and returns its old value.
func (e cpEnv) increment(b *n.Builder) n.Value {
	c := b.ConstNative(uint64(e.counter()))
	old := loadNative(b, c)
	storeNative(b, c, b.Add(old, b.ConstNative(1)))
	return old
}

func cpCall(t *testing.T, c *execution.Code, args ...uintptr) uintptr {
	t.Helper()
	lo, _, err := c.CallPair(args...)
	if err != nil {
		t.Fatal(err)
	}
	return lo
}

// cpResumer is a C function (record, value) that resumes record with value.
func (e cpEnv) resumer(t *testing.T, tier compile.Tier) uintptr {
	return bfEntry(t, bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
		record, value := b.ParamNative(), b.ParamNative()
		b.Resume(record, value, e.key(b))
	}))
}

// TestCheckpointLongjmp is setjmp/longjmp: f checkpoints, then on the first
// return calls g, a separately compiled C function that resumes the record
// with a value; f returns the Checkpoint's result plus the counter, which
// both returns incremented. A value of 0 arrives as 0.
func TestCheckpointLongjmp(t *testing.T) {
	requireForeign(t)
	hardened := checkpointFunc
	hardened.Harden = true
	for _, tier := range checkpointTiers {
		for _, fn := range []compile.Func{checkpointFunc, hardened} {
			if fn.Harden && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") {
				continue // no speculation barrier to harden control flow with
			}
			e := newCPEnv()
			g := e.resumer(t, tier)
			f := bfCode(t, tier, fn, func(b *n.Builder) {
				value := b.ParamNative()
				r := b.Checkpoint(b.ConstNative(uint64(e.record(0))), e.key(b))
				old := e.increment(b)
				again := b.NewLabel()
				b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
				b.CallC(b.ConstNative(uint64(g)), b.ConstNative(uint64(e.record(0))), value)
				b.Return(b.ConstNative(999))
				b.Bind(again)
				b.Return(b.Add(r, loadNative(b, b.ConstNative(uint64(e.counter())))))
			})
			for _, value := range []uintptr{7, 0, ^uintptr(0)} {
				e.words[1] = 0
				if got, want := cpCall(t, f, value), value+2; got != want {
					t.Errorf("tier %d harden %t value %#x: got %#x, want %#x", tier, fn.Harden, value, got, want)
				}
			}
			runtime.KeepAlive(e.words)
		}
	}
}

// cpValues builds count values of x, cpValue(x, k) each.
func cpValues(b *n.Builder, x n.Value, count int) []n.Value {
	vs := make([]n.Value, count)
	for k := range vs {
		vs[k] = b.Xor(b.Mul(x, b.ConstNative(uint64(2*k+3))), b.ConstNative(uint64(k)<<11))
	}
	return vs
}

func cpValue(x uintptr, k int) uintptr { return x*uintptr(2*k+3) ^ uintptr(k)<<11 }

// cpFloats builds a binary64 of each value's low 16 bits plus k.
func cpFloats(b *n.Builder, vs []n.Value) []n.Value {
	fs := make([]n.Value, len(vs))
	for k, v := range vs {
		low := b.Add(b.And(v, b.ConstNative(0xffff)), b.ConstNative(uint64(k)))
		fs[k] = b.FFromUnsigned(b.CastUnsigned(low, 64), 64)
	}
	return fs
}

// cpCombine folds vs and the sum of fs into one native value.
func cpCombine(b *n.Builder, vs, fs []n.Value) n.Value {
	s := b.ConstNative(0)
	for _, v := range vs {
		s = b.Add(b.ShiftLeft(s, 1), v)
	}
	if len(fs) != 0 {
		sum := fs[0]
		for _, f := range fs[1:] {
			sum = b.FAdd(sum, f)
		}
		s = b.Add(s, b.CastNative(b.FToUnsigned(sum, 64)))
	}
	return s
}

func cpCombined(x uintptr, count, floats int) uintptr {
	s := uintptr(0)
	sum := 0.0
	for k := range count {
		s = s<<1 + cpValue(x, k)
		if k < floats {
			sum += float64(cpValue(x, k)&0xffff + uintptr(k))
		}
	}
	if floats != 0 {
		s += uintptr(sum)
	}
	return s
}

// chain returns a C function (record, value) that calls depth functions
// deep, each of which keeps values, general and floating-point, in
// callee-saved registers across its call, before the last resumes record
// with value: the resumed return finds every register clobbered.
func (e cpEnv) chain(t *testing.T, tier compile.Tier, depth int) uintptr {
	const count, floats = 16, 10
	next := e.resumer(t, tier)
	for level := range depth {
		callee := next
		next = bfEntry(t, bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			record, value := b.ParamNative(), b.ParamNative()
			vs := cpValues(b, b.Add(value, b.ConstNative(uint64(level+11))), count)
			fs := cpFloats(b, vs[:floats])
			r := b.CallC(b.ConstNative(uint64(callee)), record, value)
			b.Return(b.Add(cpCombine(b, vs, fs), b.CastUnsigned(r, ir.NativeWidth)))
		}))
	}
	return next
}

// cpOthers builds count values of x that cpValues does not.
func cpOthers(b *n.Builder, x n.Value, count int) []n.Value {
	vs := make([]n.Value, count)
	for k := range vs {
		vs[k] = b.Add(b.Mul(x, b.ConstNative(uint64(5*k+7))), b.ConstNative(uint64(k)))
	}
	return vs
}

func cpOthersCombined(x uintptr, count int) uintptr {
	s := uintptr(0)
	for k := range count {
		s = s<<1 + x*uintptr(5*k+7) + uintptr(k)
	}
	return s
}

// TestCheckpointValuesSurvive computes more values than the target has
// registers, general and floating-point, before a Checkpoint, with a Var set
// before it. After it, both returns use them all, and then as many other
// values, which spill; the first return then resumes through a chain that
// clobbers every register. The second return must find the first values
// where the first left them: no register, and no slot another value took
// after their last use.
func TestCheckpointValuesSurvive(t *testing.T) {
	requireForeign(t)
	const count, floats = 40, 24
	for _, tier := range checkpointTiers {
		e := newCPEnv()
		chain := e.chain(t, tier, 2)
		f := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			x := b.ParamNative()
			vs := cpValues(b, x, count)
			fs := cpFloats(b, vs[:floats])
			v := b.Var(b.Xor(x, b.ConstNative(0x5a5a)))
			r := b.Checkpoint(b.ConstNative(uint64(e.record(0))), e.key(b))
			old := e.increment(b)
			first := cpCombine(b, vs, fs)
			second := cpCombine(b, cpOthers(b, x, count), nil)
			again := b.NewLabel()
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			b.CallC(b.ConstNative(uint64(chain)), b.ConstNative(uint64(e.record(0))), b.ConstNative(5))
			b.Return(b.ConstNative(999))
			b.Bind(again)
			b.Return(b.Add(b.Add(b.Add(first, second), r), b.Get(v)))
		})
		for _, x := range []uintptr{3, 0x1234567, uintptr(rand.Uint64())} {
			e.words[1] = 0
			want := cpCombined(x, count, floats) + cpOthersCombined(x, count) + 5 + (x ^ 0x5a5a)
			if got := cpCall(t, f, x); got != want {
				t.Errorf("tier %d x %#x: got %#x, want %#x", tier, x, got, want)
			}
		}
		runtime.KeepAlive(e.words)
	}
}

// TestCheckpointVarsInLoop reads Vars set before a Checkpoint in a loop
// after it, where a function without one would pin them to registers; the
// first return resumes through a chain that clobbers every register.
func TestCheckpointVarsInLoop(t *testing.T) {
	requireForeign(t)
	for _, tier := range checkpointTiers {
		e := newCPEnv()
		chain := e.chain(t, tier, 2)
		f := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			x := b.ParamNative()
			var cs []n.Var
			for k := range 4 {
				cs = append(cs, b.Var(b.Mul(x, b.ConstNative(uint64(2*k+3)))))
			}
			r := b.Checkpoint(b.ConstNative(uint64(e.record(0))), e.key(b))
			old := e.increment(b)
			i, sum := b.Var(b.ConstNative(0)), b.Var(b.ConstNative(0))
			loop, done, again := b.NewLabel(), b.NewLabel(), b.NewLabel()
			b.Jump(loop)
			b.Bind(loop)
			b.Branch(b.CompareImmediate(b.Get(i), ir.BranchEqual, 8), done)
			term := b.Add(b.Get(cs[0]), b.Mul(b.Get(cs[1]), b.Get(i)))
			b.Set(sum, b.Add(b.Get(sum), b.Add(term, b.Xor(b.Get(cs[2]), b.Get(cs[3])))))
			b.Set(i, b.Add(b.Get(i), b.ConstNative(1)))
			b.Jump(loop)
			b.Bind(done)
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			b.CallC(b.ConstNative(uint64(chain)), b.ConstNative(uint64(e.record(0))), b.ConstNative(5))
			b.Return(b.ConstNative(999))
			b.Bind(again)
			b.Return(b.Add(b.Get(sum), r))
		})
		for _, x := range []uintptr{3, uintptr(rand.Uint64())} {
			e.words[1] = 0
			want := uintptr(5)
			for i := range uintptr(8) {
				want += x*3 + x*5*i + (x*7 ^ x*9)
			}
			if got := cpCall(t, f, x); got != want {
				t.Errorf("tier %d x %#x: got %#x, want %#x", tier, x, got, want)
			}
		}
		runtime.KeepAlive(e.words)
	}
}

// TestCheckpointVarHome sets a Var to a value before a Checkpoint and to
// another after it, then uses the first value after a second Checkpoint
// that stores the Var: the first value's copy must not be the Var's home,
// which the second Set overwrote before the second return.
func TestCheckpointVarHome(t *testing.T) {
	requireForeign(t)
	for _, tier := range checkpointTiers {
		e := newCPEnv()
		chain := e.chain(t, tier, 1)
		f := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			x := b.ParamNative()
			v := b.Var(b.ConstNative(0))
			w := b.Mul(x, b.ConstNative(13))
			b.Set(v, w)
			r := b.Checkpoint(b.ConstNative(uint64(e.record(0))), e.key(b))
			old := e.increment(b)
			b.Set(v, b.Mul(x, b.ConstNative(17)))
			// A second Checkpoint, never resumed, stores the Var to its
			// home before w's use.
			b.Checkpoint(b.ConstNative(uint64(e.record(1))), e.key(b))
			sum := b.Add(b.Add(w, b.Get(v)), r)
			again := b.NewLabel()
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			b.CallC(b.ConstNative(uint64(chain)), b.ConstNative(uint64(e.record(0))), b.ConstNative(5))
			b.Return(b.ConstNative(999))
			b.Bind(again)
			b.Return(sum)
		})
		for _, x := range []uintptr{3, uintptr(rand.Uint64())} {
			e.words[1] = 0
			if got, want := cpCall(t, f, x), x*13+x*17+5; got != want {
				t.Errorf("tier %d x %#x: got %#x, want %#x", tier, x, got, want)
			}
		}
		runtime.KeepAlive(e.words)
	}
}

// TestCheckpointCalleeSaved keeps many values, general and floating-point,
// live across a caller's call of f, so that they sit in callee-saved
// registers. f checkpoints and calls a chain of functions that keep their
// own values in callee-saved registers across their calls, the last of
// which resumes f's record; f then returns, and the caller's values must be
// intact.
func TestCheckpointCalleeSaved(t *testing.T) {
	requireForeign(t)
	const count, floats = 16, 10
	for _, tier := range checkpointTiers {
		e := newCPEnv()
		chain := e.chain(t, tier, 3)
		f := bfEntry(t, bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			r := b.Checkpoint(b.ConstNative(uint64(e.record(0))), e.key(b))
			old := e.increment(b)
			again := b.NewLabel()
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			b.CallC(b.ConstNative(uint64(chain)), b.ConstNative(uint64(e.record(0))), b.ConstNative(9))
			b.Return(b.ConstNative(999))
			b.Bind(again)
			b.Return(r)
		}))
		caller := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			x := b.ParamNative()
			vs := cpValues(b, x, count)
			fs := cpFloats(b, vs[:floats])
			r := b.CallC(b.ConstNative(uint64(f)))
			b.Return(b.Add(cpCombine(b, vs, fs), b.CastUnsigned(r, ir.NativeWidth)))
		})
		for _, x := range []uintptr{5, uintptr(rand.Uint64())} {
			e.words[1] = 0
			if got, want := cpCall(t, caller, x), cpCombined(x, count, floats)+9; got != want {
				t.Errorf("tier %d x %#x: got %#x, want %#x", tier, x, got, want)
			}
		}
		runtime.KeepAlive(e.words)
	}
}

// TestCheckpointMultiple resumes each of three Checkpoints of one function.
func TestCheckpointMultiple(t *testing.T) {
	requireForeign(t)
	for _, tier := range checkpointTiers {
		e := newCPEnv()
		g := e.resumer(t, tier)
		f := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			x := b.ParamNative()
			var rs []n.Value
			for k := range 3 {
				r := b.Checkpoint(b.ConstNative(uint64(e.record(k))), e.key(b))
				rs = append(rs, r)
				// Word 13+k counts the returns of Checkpoint k.
				c := b.ConstNative(uint64(e.addr(13 + k)))
				old := loadNative(b, c)
				storeNative(b, c, b.Add(old, b.ConstNative(1)))
				again := b.NewLabel()
				b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
				b.CallC(b.ConstNative(uint64(g)), b.ConstNative(uint64(e.record(k))), b.Add(x, b.ConstNative(uint64(11*(k+1)))))
				b.Return(b.ConstNative(999))
				b.Bind(again)
			}
			b.Return(b.Add(b.Mul(rs[0], b.ConstNative(10000)), b.Add(b.Mul(rs[1], b.ConstNative(100)), rs[2])))
		})
		e.words[13], e.words[14], e.words[15] = 0, 0, 0
		const x = 1
		if got, want := cpCall(t, f, x), uintptr(12*10000+23*100+34); got != want {
			t.Errorf("tier %d: got %d, want %d", tier, got, want)
		}
		runtime.KeepAlive(e.words)
	}
}

// cpStack returns the top of a fresh stack for an OpCheckpointStart entry.
func cpStack(t *testing.T) uintptr {
	t.Helper()
	mem, err := execution.Scratch(1 << 16)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { execution.FreeScratch(mem) })
	return uintptr(unsafe.Pointer(unsafe.SliceData(mem))) + uintptr(len(mem))
}

// TestCheckpointStartPingPong runs two contexts that pass control back and
// forth: m fills record A with a Checkpoint and record B with a
// CheckpointStart of e on a fresh stack, and each resumes the other's
// record, counting through memory, until m returns.
func TestCheckpointStartPingPong(t *testing.T) {
	requireForeign(t)
	for _, tier := range checkpointTiers {
		env := newCPEnv()
		recA, recB := env.record(0), env.record(1)
		entry := bfEntry(t, bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			b.ParamNative()
			loop := b.NewLabel()
			b.Jump(loop)
			b.Bind(loop)
			env.increment(b)
			rr := b.Checkpoint(b.ConstNative(uint64(recB)), env.key(b))
			b.Branch(b.CompareImmediate(rr, ir.BranchNotEqual, 0), loop)
			b.Resume(b.ConstNative(uint64(recA)), loadNative(b, b.ConstNative(uint64(env.counter()))), env.key(b))
		}))
		top := cpStack(t)
		m := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			stack := b.ParamNative()
			r := b.Checkpoint(b.ConstNative(uint64(recA)), env.key(b))
			count := loadNative(b, b.ConstNative(uint64(env.counter())))
			later, done := b.NewLabel(), b.NewLabel()
			b.Branch(b.CompareImmediate(count, ir.BranchNotEqual, 0), later)
			storeNative(b, b.ConstNative(uint64(env.counter())), b.ConstNative(1))
			b.CheckpointStart(b.ConstNative(uint64(recB)), stack, b.ConstNative(uint64(entry)), env.key(b))
			b.Resume(b.ConstNative(uint64(recB)), b.ConstNative(1), env.key(b))
			b.Bind(later)
			b.Branch(b.CompareImmediate(count, ir.BranchGreaterEqual, 10), done)
			next := b.Add(count, b.ConstNative(1))
			storeNative(b, b.ConstNative(uint64(env.counter())), next)
			b.Resume(b.ConstNative(uint64(recB)), next, env.key(b))
			b.Bind(done)
			b.Return(b.Add(b.Mul(count, b.ConstNative(100)), r))
		})
		env.words[1] = 0
		if got, want := cpCall(t, m, top), uintptr(1010); got != want {
			t.Errorf("tier %d: got %d, want %d", tier, got, want)
		}
		runtime.KeepAlive(env.words)
	}
}

// TestCheckpointStartResumesOriginal starts an entry on a fresh stack that
// resumes the record of the Checkpoint that started it.
func TestCheckpointStartResumesOriginal(t *testing.T) {
	requireForeign(t)
	for _, tier := range checkpointTiers {
		env := newCPEnv()
		recA, recB := env.record(0), env.record(1)
		entry := bfEntry(t, bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			v := b.ParamNative()
			b.Resume(b.ConstNative(uint64(recA)), b.Add(v, b.ConstNative(1)), env.key(b))
		}))
		top := cpStack(t)
		m := bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			stack := b.ParamNative()
			r := b.Checkpoint(b.ConstNative(uint64(recA)), env.key(b))
			old := env.increment(b)
			again := b.NewLabel()
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			b.CheckpointStart(b.ConstNative(uint64(recB)), stack, b.ConstNative(uint64(entry)), env.key(b))
			b.Resume(b.ConstNative(uint64(recB)), b.ConstNative(42), env.key(b))
			b.Bind(again)
			b.Return(r)
		})
		env.words[1] = 0
		if got := cpCall(t, m, top); got != 43 {
			t.Errorf("tier %d: got %d, want 43", tier, got)
		}
		runtime.KeepAlive(env.words)
	}
}

const checkpointTrapEnv = "NYANJIT_CHECKPOINT_TRAP"

// TestCheckpointTraps resumes a corrupted record and a record with the
// wrong key in a child process, which must die of the target's trap.
func TestCheckpointTraps(t *testing.T) {
	requireForeign(t)
	if mode := os.Getenv(checkpointTrapEnv); mode != "" {
		env := newCPEnv()
		g := e2Resumer(t, env, mode == "key")
		f := bfCode(t, compile.TierBaseline, checkpointFunc, func(b *n.Builder) {
			r := b.Checkpoint(b.ConstNative(uint64(env.record(0))), env.key(b))
			old := env.increment(b)
			again := b.NewLabel()
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			if mode == "corrupt" {
				// Flip a bit of the scrambled PC.
				w := b.ConstNative(uint64(env.record(0)))
				storeNative(b, w, b.Xor(loadNative(b, w), b.ConstNative(1<<9)))
			}
			b.CallC(b.ConstNative(uint64(g)), b.ConstNative(uint64(env.record(0))), b.ConstNative(3))
			b.Return(b.ConstNative(999))
			b.Bind(again)
			b.Return(r)
		})
		got := cpCall(t, f)
		runtime.KeepAlive(env.words)
		t.Fatalf("%s: resumed, returning %d", mode, got)
	}
	want := map[string]string{"arm64": "SIGTRAP", "riscv64": "SIGTRAP", "loong64": "SIGTRAP", "ppc64le": "SIGTRAP", "amd64": "SIGILL", "386": "SIGILL"}[runtime.GOARCH]
	for _, mode := range []string{"corrupt", "key"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCheckpointTraps$", "-test.count=1")
		cmd.Env = append(os.Environ(), checkpointTrapEnv+"="+mode)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("%s: child succeeded:\n%s", mode, out)
		}
		if !strings.Contains(string(out), want) {
			t.Errorf("%s: child failed without %s: %v\n%s", mode, want, err, out)
		}
	}
}

// e2Resumer is env's resumer at TierBaseline, with the key's complement when
// wrongKey is set.
func e2Resumer(t *testing.T, env cpEnv, wrongKey bool) uintptr {
	return bfEntry(t, bfCode(t, compile.TierBaseline, checkpointFunc, func(b *n.Builder) {
		record, value := b.ParamNative(), b.ParamNative()
		key := env.key(b)
		if wrongKey {
			key = b.Xor(key, b.ConstNative(^uint64(0)))
		}
		b.Resume(record, value, key)
	}))
}
