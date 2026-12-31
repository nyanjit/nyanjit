package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/cryptotest"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// deadInitialVars is the number of Vars deadInitialBuild sets on every
// path before reading them.
const deadInitialVars = 12

// deadInitialBuild builds f(x, m), whose Vars all start from one constant
// zero, as a Wasm front end declares locals: deadInitialVars of them are set
// on both arms of a branch before any read; maybe is set on one arm only, so
// the other reads its zero; acc is read before it is set in a loop of m
// iterations (pinned Vars in a loop without calls). It returns acc ^ maybe,
// where acc sums the Vars once per iteration.
func deadInitialBuild(b *n.Builder) {
	x, m := b.Param(), b.Param()
	zero := b.Const(0)
	vs := make([]n.Var, deadInitialVars)
	for k := range vs {
		vs[k] = b.Var(zero)
	}
	maybe, acc := b.Var(zero), b.Var(zero)
	i := b.Var(m)
	other, join := b.NewLabel(), b.NewLabel()
	b.Branch(b.IsZero(x), other)
	for k, v := range vs {
		b.Set(v, b.Add(x, b.Const(uint64(k+1))))
	}
	b.Set(maybe, b.Const(7))
	b.Jump(join)
	b.Bind(other)
	for k, v := range vs {
		b.Set(v, b.Const(uint64(3*k+1)))
	}
	b.Jump(join)
	b.Bind(join)
	top, body, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Jump(top)
	b.Bind(top)
	b.Branch(b.Compare(b.Get(i), ir.BranchNotEqual, b.Const(0)), body)
	b.Jump(done)
	b.Bind(body)
	s := b.Get(acc)
	for _, v := range vs {
		s = b.Add(s, b.Get(v))
	}
	b.Set(acc, s)
	b.Set(i, b.Sub(b.Get(i), b.Const(1)))
	b.Jump(top)
	b.Bind(done)
	b.Return(b.Xor(b.Get(acc), b.Get(maybe)))
}

// deadInitialModel is deadInitialBuild in Go.
func deadInitialModel(x, m uint64) uint64 {
	sum, maybe := uint64(0), uint64(0)
	for k := range uint64(deadInitialVars) {
		if x != 0 {
			sum += x + k + 1
		} else {
			sum += 3*k + 1
		}
	}
	if x != 0 {
		maybe = 7
	}
	return m*sum ^ maybe
}

// deadInitialListing lowers deadInitialBuild for arm64 as a C function, with
// or without Func.SkipDeadVarInitializers and Func.Harden, and returns its
// listing.
func deadInitialListing(t *testing.T, skip, harden bool) string {
	t.Helper()
	return deadInitialLower(t, deadInitialBuild, skip, harden)
}

// deadInitialLower lowers build for arm64 as deadInitialListing does.
func deadInitialLower(t *testing.T, build func(*n.Builder), skip, harden bool) string {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, SkipDeadVarInitializers: skip, Harden: harden}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		t.Fatal(err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// deadInitialZeros counts the zeros listing l materializes or stores from
// XZR before its first branch.
func deadInitialZeros(l string) int {
	zero := regexp.MustCompile(`^\s*[0-9a-f]+  (movz [XW]\d+, #0x0|str XZR, \[)`)
	pair := regexp.MustCompile(`^\s*[0-9a-f]+  stp XZR, XZR, \[`)
	branch := regexp.MustCompile(`^\s*[0-9a-f]+  (b\.|b |cbn?z |tbn?z |ret)`)
	zeros := 0
	for _, s := range strings.Split(l, "\n") {
		if branch.MatchString(s) {
			break
		}
		if zero.MatchString(s) {
			zeros++
		} else if pair.MatchString(s) {
			zeros += 2
		}
	}
	return zeros
}

// TestBaselineDeadInitialListing checks on arm64 that with
// SkipDeadVarInitializers the zeros of Vars set on every path before a read
// are neither moved into their pinned registers nor stored to their homes
// before the first branch, while the Vars that may read their zero keep it,
// and that by default every Var's zero is written there.
func TestBaselineDeadInitialListing(t *testing.T) {
	l := deadInitialListing(t, true, false)
	// maybe and acc, and at most one shared transit zero.
	if zeros := deadInitialZeros(l); zeros > 3 {
		t.Errorf("skipping: %d zeros before the first branch, want at most 3 (maybe, acc):\n%s", zeros, l)
	}
	// By default each of the deadInitialVars+2 Vars gets its zero: a pinned
	// one in its register, another through the transit register to its
	// home.
	l = deadInitialListing(t, false, false)
	if zeros := deadInitialZeros(l); zeros < deadInitialVars+2 {
		t.Errorf("default: %d zeros before the first branch, want at least %d:\n%s", zeros, deadInitialVars+2, l)
	}
	// Replay the same blinding keys. A different key can change how many
	// instructions arm64 needs to materialize either share.
	cryptotest.SetGlobalRandom(t, 1)
	hard := deadInitialListing(t, false, true)
	cryptotest.SetGlobalRandom(t, 1)
	if hardSkip := deadInitialListing(t, true, true); hard != hardSkip {
		t.Errorf("hardened listing changed with SkipDeadVarInitializers:\n%s\n%s", hard, hardSkip)
	}
}

// deadInitialWideVars is the number of Vars deadInitialWideBuild declares:
// more than arm64 pins, so most live in homes.
const deadInitialWideVars = 40

// deadInitialWideBuild builds f(x): deadInitialWideVars Vars start from one
// zero and are set on both arms of a branch before any read; it returns
// their sum.
func deadInitialWideBuild(b *n.Builder) {
	x := b.Param()
	zero := b.Const(0)
	vs := make([]n.Var, deadInitialWideVars)
	for k := range vs {
		vs[k] = b.Var(zero)
	}
	other, join := b.NewLabel(), b.NewLabel()
	b.Branch(b.IsZero(x), other)
	for k, v := range vs {
		b.Set(v, b.Add(x, b.Const(uint64(k+1))))
	}
	b.Jump(join)
	b.Bind(other)
	for k, v := range vs {
		b.Set(v, b.Const(uint64(3*k+1)))
	}
	b.Jump(join)
	b.Bind(join)
	s := b.Const(0)
	for _, v := range vs {
		s = b.Add(s, b.Get(v))
	}
	b.Return(s)
}

// deadInitialWrites counts the zeros listing l writes to Vars before its
// first branch: moves of zero into registers other than the transit
// registers X16 and X17 (pinned Vars), and stores of XZR or of a register
// that holds zero (homes).
func deadInitialWrites(l string) int {
	branch := regexp.MustCompile(`^\s*[0-9a-f]+  (b\.|b |cbn?z |tbn?z |ret)`)
	zero := regexp.MustCompile(`^\s*[0-9a-f]+  movz X(\d+), #0x0$`)
	store := regexp.MustCompile(`^\s*[0-9a-f]+  (str|stur) X(\d+|ZR), \[`)
	pair := regexp.MustCompile(`^\s*[0-9a-f]+  stp X(\d+|ZR), X(\d+|ZR), \[`)
	write := regexp.MustCompile(`^\s*[0-9a-f]+  [a-z]+ X(\d+),`)
	zeros, writes := map[string]bool{"ZR": true}, 0
	for _, s := range strings.Split(l, "\n") {
		if branch.MatchString(s) {
			break
		}
		switch {
		case zero.MatchString(s):
			r := zero.FindStringSubmatch(s)[1]
			zeros[r] = true
			if r != "16" && r != "17" {
				writes++
			}
		case store.MatchString(s):
			if zeros[store.FindStringSubmatch(s)[2]] {
				writes++
			}
		case pair.MatchString(s):
			m := pair.FindStringSubmatch(s)
			for _, r := range m[1:] {
				if zeros[r] {
					writes++
				}
			}
		case write.MatchString(s):
			delete(zeros, write.FindStringSubmatch(s)[1])
		}
	}
	return writes
}

// TestBaselineDeadInitialDefault checks on arm64 that by default every home
// that deadInitialWideBuild's Vars use holds its zero from before the first
// branch on, though nothing reads it, that the Vars without a home (those
// the join receives in registers) build none, and that with
// SkipDeadVarInitializers no zero is written.
func TestBaselineDeadInitialDefault(t *testing.T) {
	l := deadInitialLower(t, deadInitialWideBuild, false, false)
	homes := deadInitialHomes(l)
	zeroed := deadInitialZeroedHomes(l)
	for off := range homes {
		if !zeroed[off] {
			t.Errorf("default: home [SP, #%d] holds no zero before the first branch:\n%s", off, l)
		}
	}
	if len(homes) == 0 || len(homes) >= deadInitialWideVars {
		t.Errorf("default: %d homes, want some but fewer than the %d Vars:\n%s", len(homes), deadInitialWideVars, l)
	}
	if w := deadInitialWrites(l); w < len(homes) {
		t.Errorf("default: %d zeros written before the first branch, want %d:\n%s", w, len(homes), l)
	}
	l = deadInitialLower(t, deadInitialWideBuild, true, false)
	if w := deadInitialWrites(l); w != 0 {
		t.Errorf("skipping: %d zeros written before the first branch, want 0:\n%s", w, l)
	}
}

// deadInitialHomes returns the stack offsets that listing l accesses after
// its first branch, other than those its prologue saves registers to.
func deadInitialHomes(l string) map[int]bool {
	branch := regexp.MustCompile(`^\s*[0-9a-f]+  (b\.|b |cbn?z |tbn?z |ret)`)
	access := regexp.MustCompile(`^\s*[0-9a-f]+  (?:str|ldr) X(\d+), \[SP, #(\d+)\]$`)
	saved, homes := map[int]bool{}, map[int]bool{}
	body := false
	for _, s := range strings.Split(l, "\n") {
		body = body || branch.MatchString(s)
		m := access.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		off, _ := strconv.Atoi(m[2])
		if r, _ := strconv.Atoi(m[1]); !body && r >= 19 {
			saved[off] = true
		} else if body && !saved[off] {
			homes[off] = true
		}
	}
	return homes
}

// deadInitialZeroedHomes returns the stack offsets that listing l stores a
// zero (or XZR) to before its first branch.
func deadInitialZeroedHomes(l string) map[int]bool {
	branch := regexp.MustCompile(`^\s*[0-9a-f]+  (b\.|b |cbn?z |tbn?z |ret)`)
	zero := regexp.MustCompile(`^\s*[0-9a-f]+  movz X(\d+), #0x0$`)
	store := regexp.MustCompile(`^\s*[0-9a-f]+  str X(\d+|ZR), \[SP, #(\d+)\]$`)
	write := regexp.MustCompile(`^\s*[0-9a-f]+  [a-z]+ X(\d+),`)
	zeros, out := map[string]bool{"ZR": true}, map[int]bool{}
	for _, s := range strings.Split(l, "\n") {
		if branch.MatchString(s) {
			break
		}
		switch {
		case zero.MatchString(s):
			zeros[zero.FindStringSubmatch(s)[1]] = true
		case store.MatchString(s):
			m := store.FindStringSubmatch(s)
			if zeros[m[1]] {
				off, _ := strconv.Atoi(m[2])
				out[off] = true
			}
		case write.MatchString(s):
			delete(zeros, write.FindStringSubmatch(s)[1])
		}
	}
	return out
}
