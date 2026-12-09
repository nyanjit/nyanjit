//go:build nyanjit_go_write_barrier && !nyanjit_no_goregister && linux && (amd64 || arm64) && go1.27 && !go1.28

package compile_test

import (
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
// store) or its slow path (from its first save to its jump back).
func TestAsyncSafeWriteBarrier(t *testing.T) {
	line := regexp.MustCompile(`^\s*([0-9a-f]+)\s+(.*)$`)
	for _, arch := range []string{"arm64", "amd64"} {
		for _, sealed := range []bool{false, true} {
			u := asyncUnit(t, compile.TargetSpec{Architecture: arch}, asyncManaged(abi.Go), "pointers", true, sealed)
			ranges, _, err := compile.AsyncSafeRanges(u)
			if err != nil || len(ranges) == 0 {
				t.Fatalf("%s: ranges %v, %v", arch, ranges, err)
			}
			listing := asyncListing(t, u)
			safe := func(pc int) bool {
				for _, r := range ranges {
					if pc >= r.Start && pc < r.End {
						return true
					}
				}
				return false
			}
			window, stub := false, false
			stores := regexp.MustCompile(`^(str|mov qword ptr)`)
			checked := 0
			for _, text := range strings.Split(listing, "\n") {
				m := line.FindStringSubmatch(text)
				if m == nil {
					continue
				}
				pc, _ := strconv.ParseInt(m[1], 16, 64)
				if strings.Contains(m[2], "<nyanjit.runtime.writeBarrier>") {
					window = true
				}
				if strings.Contains(m[2], "gcWriteBarrier2") {
					stub = true
				}
				if (window || stub) && safe(int(pc)) {
					t.Errorf("%s: write-barrier PC %#x is async-safe: %s\n%v\n%s", arch, pc, m[2], ranges, listing)
				}
				if window || stub {
					checked++
				}
				if window && stores.MatchString(m[2]) {
					window = false
				}
			}
			if checked < 4 || !stub {
				t.Errorf("%s: write barrier not found\n%s", arch, listing)
			}
		}
	}
}
