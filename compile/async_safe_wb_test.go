//go:build nyanjit_go_write_barrier && !nyanjit_no_goregister && linux && (amd64 || arm64) && go1.27 && !go1.28

package compile_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

func init() {
	// pointers: barriered stores in the marked loop.
	asyncKernels["pointers"] = func(b *nyanjit.Builder, scope func()) {
		slots, n := b.ParamNative(), b.Param()
		i := b.Var(b.Const(0))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		at := b.Add(slots, b.CastNative(b.ShiftLeft(b.And(b.Get(i), b.Const(63)), 3)))
		b.StorePointer(at, b.Load64(b.Add(slots, b.ConstNative(8*64))))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(i))
	}
}

// TestAsyncSafeWriteBarrier checks, from the listing, that no async-safe
// range covers a write barrier's fast path (from the flag's address to the
// store) or its slow path, which follows the last return, in the engine's
// code and in the SSA pipeline's.
func TestAsyncSafeWriteBarrier(t *testing.T) {
	line := regexp.MustCompile(`^\s*([0-9a-f]+)\s+(.*)$`)
	// The flag's load through its own address, and the writes of that
	// address before it.
	flagLoad := regexp.MustCompile(`^(ldr W16, \[X16(, #0)?\]|mov R11D, dword ptr \[R11\])`)
	flagAddress := regexp.MustCompile(`^(movz X16|movk X16|movabs R11|mov R11,)`)
	stores := regexp.MustCompile(`^(str|mov qword ptr)`)
	for _, arch := range []string{"arm64", "amd64"} {
		for _, ssa := range []bool{false, true} {
			for _, sealed := range []bool{false, true} {
				spec := compile.TargetSpec{Architecture: arch}
				restore := func() {}
				if ssa {
					spec.Tier = compile.TierOptimized
					restore = compile.ForceSSA()
				}
				u := asyncUnit(t, spec, asyncManaged(abi.Go), "pointers", true, sealed)
				restore()
				name := fmt.Sprintf("%s/%s/sealed=%v", arch, compile.UnitPipeline(u), sealed)
				if ssa != (compile.UnitPipeline(u) == "ssa") {
					t.Fatalf("%s: wrong pipeline", name)
				}
				ranges, _, err := compile.AsyncSafeRanges(u)
				if err != nil || len(ranges) == 0 {
					t.Fatalf("%s: ranges %v, %v", name, ranges, err)
				}
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				safe := func(pc int) bool {
					for _, r := range ranges {
						if pc >= r.Start && pc < r.End {
							return true
						}
					}
					return false
				}
				type insn struct {
					pc   int
					text string
				}
				var code []insn
				lastReturn := -1
				for _, text := range strings.Split(listing, "\n") {
					m := line.FindStringSubmatch(text)
					if m == nil {
						continue
					}
					pc, _ := strconv.ParseInt(m[1], 16, 64)
					code = append(code, insn{int(pc), strings.TrimSpace(m[2])})
					if m[2] == "ret" {
						lastReturn = len(code) - 1
					}
				}
				windows := 0
				for k, x := range code {
					if !flagLoad.MatchString(x.text) {
						continue
					}
					windows++
					start := k
					for start > 0 && flagAddress.MatchString(code[start-1].text) {
						start--
					}
					for j := start; j < len(code); j++ {
						if safe(code[j].pc) {
							t.Errorf("%s: write-barrier PC %#x is async-safe: %s\n%v\n%s", name, code[j].pc, code[j].text, ranges, listing)
						}
						if j > k && stores.MatchString(code[j].text) {
							break
						}
					}
				}
				if windows == 0 || lastReturn < 0 || lastReturn == len(code)-1 {
					t.Fatalf("%s: write barrier not found\n%s", name, listing)
				}
				// The slow paths (and the split slow path) follow the last
				// return.
				for _, x := range code[lastReturn:] {
					if safe(x.pc) {
						t.Errorf("%s: out-of-line PC %#x is async-safe: %s\n%v\n%s", name, x.pc, x.text, ranges, listing)
					}
				}
			}
		}
	}
}
