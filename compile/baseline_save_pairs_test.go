package compile_test

import (
	"strconv"
	"strings"
	"testing"
)

// TestBaselineSavePairsListing checks on arm64 that the prologue saves
// X19-X28 in STP pairs while the pair's slots are within STP's reach, then
// one STR each, and that every epilogue restores the same registers from
// the same offsets with LDP and LDR.
func TestBaselineSavePairsListing(t *testing.T) {
	type access struct {
		regs []int
		off  int
	}
	// parse reads an X19-X28 store (or load) to or from the stack.
	parse := func(f []string, store bool) (access, bool) {
		single, pair := "ldr", "ldp"
		if store {
			single, pair = "str", "stp"
		}
		if len(f) < 4 || f[1] != single && f[1] != pair {
			return access{}, false
		}
		n := 1
		if f[1] == pair {
			n = 2
		}
		if len(f) != 4+n || f[2+n] != "[SP," {
			return access{}, false
		}
		var a access
		for _, x := range f[2 : 2+n] {
			r, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(x, "X"), ","))
			if err != nil || !strings.HasPrefix(x, "X") || r < 19 || r > 28 {
				return access{}, false
			}
			a.regs = append(a.regs, r)
		}
		off, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(f[len(f)-1], "#"), "]"))
		if err != nil {
			return access{}, false
		}
		a.off = off
		return a, true
	}
	pairs := 0
	for _, live := range []int{1, 2, 3, 8, 9, 10, 11, 40, 60, 62, 63, 64, 65, 66, 67, 70, 80} {
		l := callJoinListing(t, earlyReturnBuild(0x1000, live))
		lines := strings.Split(l, "\n")
		var saves []access
		var restores [][]access
		// The prologue's saves are the first run of stores; the body also
		// stores these registers when it spills their values.
		first := 0
		for first < len(lines) {
			if _, ok := parse(strings.Fields(lines[first]), true); ok {
				break
			}
			first++
		}
		for ; first < len(lines); first++ {
			a, ok := parse(strings.Fields(lines[first]), true)
			if !ok {
				break
			}
			saves = append(saves, a)
		}
		for i := first; i < len(lines); i++ {
			if _, ok := parse(strings.Fields(lines[i]), false); !ok {
				continue
			}
			// A run of restores ending at ret, or a run of reloads in the body.
			var run []access
			j := i
			for ; j < len(lines); j++ {
				a, ok := parse(strings.Fields(lines[j]), false)
				if !ok {
					break
				}
				run = append(run, a)
			}
			// The epilogue leaves the frame after the restores: Go's layout
			// (LDUR X29) or the AAPCS64 frame record (LDP X29, X30).
			if j+2 < len(lines) && (strings.Contains(lines[j], "ldur X29") || strings.Contains(lines[j], "ldp X29, X30")) {
				restores = append(restores, run)
			}
			i = j - 1
		}
		if len(saves) == 0 || len(restores) == 0 {
			t.Errorf("%d live: %d saves, %d epilogues:\n%s", live, len(saves), len(restores), l)
			continue
		}
		for k, a := range saves {
			if len(a.regs) == 2 {
				pairs++
				if a.off > 504 {
					t.Errorf("%d live: STP at %d, beyond 504:\n%s", live, a.off, l)
				}
			}
			if k > 0 && len(a.regs) == 1 && len(saves[k-1].regs) == 1 && saves[k-1].off <= 504 {
				t.Errorf("%d live: two single saves from %d within reach:\n%s", live, saves[k-1].off, l)
			}
			if k > 0 {
				prev := saves[k-1]
				if a.off != prev.off+8*len(prev.regs) {
					t.Errorf("%d live: save at %d after %d:\n%s", live, a.off, prev.off, l)
				}
			}
		}
		for _, run := range restores {
			if len(run) != len(saves) {
				t.Errorf("%d live: %d restores for %d saves:\n%s", live, len(run), len(saves), l)
				continue
			}
			for k := range run {
				if run[k].off != saves[k].off || len(run[k].regs) != len(saves[k].regs) || run[k].regs[0] != saves[k].regs[0] || run[k].regs[len(run[k].regs)-1] != saves[k].regs[len(saves[k].regs)-1] {
					t.Errorf("%d live: restore %v, save %v:\n%s", live, run[k], saves[k], l)
				}
			}
		}
	}
	if pairs == 0 {
		t.Error("no STP pairs")
	}
}
