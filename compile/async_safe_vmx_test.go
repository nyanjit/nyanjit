package compile_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
	"golang.org/x/arch/ppc64/ppc64asm"
)

func init() {
	// vstress: six Vec(2, 64) Vars and six vector temporaries live across
	// scalar work in one block, and a vector load and store.
	asyncKernels["vstress"] = func(b *nyanjit.Builder, scope func()) {
		const vectors, ints = 6, 4
		vec := ir.Vec(2, 64)
		n := b.Param()
		area := nyanjit.StackData[[4]uint64](b)
		i := b.Var(b.Const(0))
		v := make([]nyanjit.Var, vectors)
		for k := range v {
			v[k] = b.Var(b.Splat(vec, b.Const(uint64(k+1)*0x0101010101010101)))
		}
		a := make([]nyanjit.Var, ints)
		for k := range a {
			a[k] = b.Var(b.Const(uint64(k + 1)))
		}
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		s := b.Splat(vec, b.Get(i))
		t := make([]nyanjit.Value, vectors)
		for k := range t {
			t[k] = b.Xor(b.Get(v[k]), s)
		}
		for k := range a {
			b.Set(a[k], b.Add(b.Get(a[k]), b.Xor(b.Get(a[(k+1)%ints]), b.ExtractLane(t[k], 0))))
		}
		m := b.VLoad(vec, area.Addr())
		for k := range v {
			x := b.Add(t[k], t[(k+1)%vectors])
			if k == 0 {
				x = b.Add(x, m)
			}
			b.Set(v[k], x)
		}
		b.VStore(area.Addr(), b.Xor(m, t[0]))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		x := b.Get(a[0])
		for _, w := range a[1:] {
			x = b.Xor(x, b.Get(w))
		}
		for _, w := range v {
			x = b.Xor(x, b.Xor(b.ExtractLane(b.Get(w), 0), b.ExtractLane(b.Get(w), 1)))
		}
		b.Return(x)
	}
	// vmix: the native ppc64le vector forms of every lane width in a
	// marked loop: splats, inserts, extracts, shifts, rotations, multiplies
	// and logic, with a Var of each width.
	asyncKernels["vmix"] = func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		i, x := b.Var(b.Const(0)), b.Var(b.Const(0))
		widths := []uint16{8, 16, 32, 64}
		v := make([]nyanjit.Var, len(widths))
		for k, w := range widths {
			v[k] = b.Var(b.Splat(ir.Vec(128/w, uint8(w)), b.CastUnsigned(b.Const(uint64(k+1)), uint8(w))))
		}
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		for k, w := range widths {
			t := ir.Vec(128/w, uint8(w))
			a := b.Get(v[k])
			iw := b.CastUnsigned(b.Get(i), uint8(w))
			s := b.Splat(t, iw)
			c := b.Xor(b.ShiftLeft(a, 1), b.ShiftRight(s, 2))
			c = b.Or(c, b.ShiftRightArithmetic(a, 3))
			c = b.And(b.RotateLeft(c, 5), b.Sub(a, s))
			if w >= 16 {
				c = b.Add(c, b.Mul(a, s))
			}
			c = b.InsertLane(c, 1, iw)
			b.Set(x, b.Add(b.Get(x), b.CastUnsigned(b.ExtractLane(c, 0), 64)))
			b.Set(v[k], c)
		}
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		r := b.Get(x)
		for k := range v {
			r = b.Xor(r, b.CastUnsigned(b.ExtractLane(b.Get(v[k]), 1), 64))
		}
		b.Return(r)
	}
	// countdown: a loop counting a Var down to zero, which
	// PreferCompactLoops makes a CTR loop on ppc64le.
	asyncKernels["countdown"] = func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		c, x := b.Var(n), b.Var(b.Const(1))
		scope()
		l := b.NewLabel()
		b.Bind(l)
		b.Set(x, b.Add(b.Mul(b.Get(x), b.Const(3)), b.Const(1)))
		b.Set(c, b.Sub(b.Get(c), b.Const(1)))
		b.Branch(b.Compare(b.Get(c), ir.BranchNotEqual, b.Const(0)), l)
		b.Leave()
		b.Return(b.Get(x))
	}
}

// ppc64Line is one instruction of a ppc64le listing.
type ppc64Line struct {
	pc       int
	mnemonic string
	operands []string
}

var ppc64ListingLine = regexp.MustCompile(`^\s*([0-9a-f]+): (\S+)\s*(.*?)\s*(#.*)?$`)

// ppc64Lines parses a ppc64le listing.
func ppc64Lines(listing string) []ppc64Line {
	var out []ppc64Line
	for _, line := range strings.Split(listing, "\n") {
		m := ppc64ListingLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		pc, err := strconv.ParseInt(m[1], 16, 64)
		if err != nil {
			continue
		}
		var ops []string
		for _, o := range strings.Split(m[3], ",") {
			if o = strings.TrimSpace(o); o != "" {
				ops = append(ops, o)
			}
		}
		out = append(out, ppc64Line{int(pc), m[2], ops})
	}
	return out
}

// ppc64TextState is the VMX register (bits 0-31) or CTR (bit 32) that
// operand o names in a listing, or 0.
func ppc64TextState(o string) uint64 {
	switch {
	case strings.HasPrefix(o, "vs"):
		if n, err := strconv.Atoi(o[2:]); err == nil && n >= 32 && n < 64 {
			return 1 << (n - 32)
		}
	case strings.HasPrefix(o, "v"):
		if n, err := strconv.Atoi(o[1:]); err == nil && n < 32 {
			return 1 << n
		}
	}
	return 0
}

// ppc64TextEffect is an independent reading of one listing line: the VMX
// registers and CTR it reads and writes, from the mnemonic and operand
// order (the first operand is the destination except for stores and moves
// to general registers).
func ppc64TextEffect(l ppc64Line) (reads, writes uint64) {
	const ctr = uint64(1) << 32
	m := l.mnemonic
	switch m {
	case "mtctr":
		return 0, ctr
	case "mfctr", "bctr", "bctrl":
		return ctr, 0
	case "bdnz", "bdz":
		return ctr, 0
	}
	store := strings.HasPrefix(m, "st") || strings.HasPrefix(m, "mfvsr")
	for k, o := range l.operands {
		s := ppc64TextState(o)
		if k == 0 && !store {
			writes |= s
		} else {
			reads |= s
		}
	}
	return reads, writes
}

// ppc64TextLive returns the VMX registers and CTR live before each line:
// a fixed-point backward data-flow over the listing's branches.
func ppc64TextLive(lines []ppc64Line) map[int]uint64 {
	index := map[int]int{}
	for i, l := range lines {
		index[l.pc] = i
	}
	live := make([]uint64, len(lines)+1)
	target := func(l ppc64Line) (int, bool) {
		if len(l.operands) == 0 {
			return 0, false
		}
		v, err := strconv.ParseInt(strings.TrimPrefix(l.operands[len(l.operands)-1], "0x"), 16, 64)
		if err != nil || !strings.HasPrefix(l.operands[len(l.operands)-1], "0x") {
			return 0, false
		}
		i, ok := index[int(v)]
		return i, ok
	}
	for changed := true; changed; {
		changed = false
		for i := len(lines) - 1; i >= 0; i-- {
			l := lines[i]
			out := live[i+1]
			switch {
			case l.mnemonic == "blr" || l.mnemonic == "bctr":
				out = 0
			case l.mnemonic == "b":
				if t, ok := target(l); ok {
					out = live[t]
				}
			case strings.HasPrefix(l.mnemonic, "b") && l.mnemonic != "bl" && l.mnemonic != "bctrl":
				if t, ok := target(l); ok {
					out |= live[t]
				}
			}
			r, w := ppc64TextEffect(l)
			in := r | out&^w
			if in != live[i] {
				live[i], changed = in, true
			}
		}
	}
	m := map[int]uint64{}
	for i, l := range lines {
		m[l.pc] = live[i]
	}
	return m
}

// checkPPC64Ranges checks ranges against the listing: no safe PC has a VMX
// register or CTR live (by the text data-flow), and each loop in the body
// (a backward branch to a PC at or after the first range) has a safe PC.
func checkPPC64Ranges(t *testing.T, name, listing string, ranges []goregister.PCRange) {
	t.Helper()
	lines := ppc64Lines(listing)
	live := ppc64TextLive(lines)
	for _, r := range ranges {
		for pc := r.Start; pc < r.End; pc += 4 {
			if s := live[pc]; s != 0 {
				t.Errorf("%s: safe PC %#x with VMX or CTR state %#x live\n%s", name, pc, s, listing)
				return
			}
		}
	}
	if len(ranges) == 0 {
		return
	}
	safe := func(from, to int) bool {
		for _, r := range ranges {
			if r.Start <= to && r.End > from {
				return true
			}
		}
		return false
	}
	for _, l := range lines {
		if !strings.HasPrefix(l.mnemonic, "b") || len(l.operands) == 0 {
			continue
		}
		v, err := strconv.ParseInt(strings.TrimPrefix(l.operands[len(l.operands)-1], "0x"), 16, 64)
		if err != nil || int(v) > l.pc || int(v) < ranges[0].Start {
			continue
		}
		if !safe(int(v), l.pc) {
			t.Errorf("%s: the loop [%#x,%#x] has no safe PC: %v\n%s", name, v, l.pc, ranges, listing)
		}
	}
}

// TestAsyncSafePPC64VMX lowers vector, Min/Max and CTR-loop kernels for
// ppc64le with VSX, marked and not, at both tiers and through the SSA
// pipeline: marked units get ranges, at no PC where a VMX register or CTR
// is live and with a safe PC in every loop; marked CTR loops keep their
// compare; unmarked code is unchanged by the mark rules.
func TestAsyncSafePPC64VMX(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	for _, cpu := range []string{"power8", "power10"} {
		for _, mode := range []string{"baseline", "optimized", "ssa"} {
			tier := compile.TierBaseline
			if mode != "baseline" {
				tier = compile.TierOptimized
			}
			for _, kernel := range []string{"vectors", "vstress", "vmix", "minmax", "countdown", "tight", "pressure"} {
				if kernel == "vstress" && strconv.IntSize != 64 {
					// Its stack area's view embeds this host's layout,
					// which ppc64le refuses from a 32-bit host.
					continue
				}
				for _, sealed := range []bool{false, true} {
					for _, compact := range []bool{false, true} {
						name := fmt.Sprintf("%s/%s/%s/sealed=%v/compact=%v", cpu, mode, kernel, sealed, compact)
						spec := compile.TargetSpec{Architecture: "ppc64le", Tier: tier, CPU: abi.CPUProfile{Level: cpu}, Vectors: compile.VectorsRequire("vsx")}
						f := asyncManaged(abi.Go)
						f.PreferCompactLoops = compact
						restore := func() {}
						if mode == "ssa" {
							restore = compile.ForceSSA()
						}
						plain := asyncUnit(t, spec, f, kernel, false, sealed)
						marked := asyncUnit(t, spec, f, kernel, true, sealed)
						restore()
						ranges, code, err := compile.AsyncSafeRanges(marked)
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						listing := asyncListing(t, marked)
						checkPPC64Decoder(t, name, code)
						if code != nil && len(ranges) == 0 {
							t.Errorf("%s: no async-safe ranges\n%s", name, listing)
						}
						checkPPC64Ranges(t, name, listing, ranges)
						if strings.Contains(listing, "bdnz") || strings.Contains(listing, "bdz ") {
							t.Errorf("%s: a CTR loop in a marked function\n%s", name, listing)
						}
						plainListing := asyncListing(t, plain)
						if compact && kernel == "countdown" && !strings.Contains(plainListing, "bdnz") {
							t.Logf("%s: the unmarked countdown is no CTR loop", name)
						}
						if !ppc64VMXUse.MatchString(listing) && !strings.Contains(plainListing, "bdnz") {
							if _, plainCode, _ := compile.AsyncSafeRanges(plain); code != nil && !bytes.Equal(code, plainCode) {
								t.Errorf("%s: the marked scalar code differs\n%s\n%s", name, plainListing, listing)
							}
						}
					}
				}
			}
		}
	}
}

// checkPPC64Decoder checks compile's async-state decoder against
// golang.org/x/arch's: every VMX register an instruction names (V0-V31,
// VS32-VS63) is among those it reads or writes, and CTR among those of
// mtctr, mfctr, bdnz, bdz, bctr and bctrl.
func checkPPC64Decoder(t *testing.T, name string, code []byte) {
	t.Helper()
	for k := 0; k+4 <= len(code); k += 4 {
		inst, err := ppc64asm.Decode(code[k:k+4], binary.LittleEndian)
		if err != nil {
			continue
		}
		w := binary.LittleEndian.Uint32(code[k:])
		reads, writes, _ := compile.PPC64AsyncWord(w)
		named := uint64(0)
		for _, a := range inst.Args {
			r, ok := a.(ppc64asm.Reg)
			switch {
			case !ok:
			case r >= ppc64asm.V0 && r <= ppc64asm.V31:
				named |= 1 << (r - ppc64asm.V0)
			case r >= ppc64asm.VS32 && r <= ppc64asm.VS63:
				named |= 1 << (r - ppc64asm.VS32)
			}
		}
		switch text := inst.String(); {
		case strings.HasPrefix(text, "mtctr"), strings.HasPrefix(text, "mfctr"), strings.HasPrefix(text, "bdnz"), strings.HasPrefix(text, "bdz"), strings.HasPrefix(text, "bctr"):
			named |= 1 << 32
		}
		if named&^(reads|writes) != 0 {
			t.Errorf("%s: %#x %v names %#x, decoded reads %#x writes %#x", name, k, inst, named, reads, writes)
		}
	}
}

// ppc64VMXUse matches a VMX register operand in a listing.
var ppc64VMXUse = regexp.MustCompile(`\b(v[0-9]+|vs(3[2-9]|[4-5][0-9]|6[0-3]))\b`)

// ppc64InnerLoop returns the first and last PC of the listing's last loop
// (a backward branch and its target, not the split check's return to the
// entry), or -1, -1.
func ppc64InnerLoop(lines []ppc64Line) (from, to int) {
	from, to = -1, -1
	for _, l := range lines {
		if !strings.HasPrefix(l.mnemonic, "b") || len(l.operands) == 0 || !strings.HasPrefix(l.operands[len(l.operands)-1], "0x") {
			continue
		}
		v, err := strconv.ParseInt(l.operands[len(l.operands)-1][2:], 16, 64)
		if err == nil && v != 0 && int(v) <= l.pc {
			from, to = int(v), l.pc
		}
	}
	return from, to
}

// TestAsyncSafePPC64Cost checks what a mark costs a ppc64le loop at the
// baseline tier: a vector Var read and written in the loop one load and one
// store per iteration (power8's X-form accesses need an offset register),
// and a PreferCompactLoops countdown the latch's compare and branch for
// bdnz, at the same code size.
func TestAsyncSafePPC64Cost(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	for _, cpu := range []string{"power8", "power10"} {
		for _, c := range []struct {
			kernel  string
			compact bool
			extra   int // instructions per iteration
		}{
			{"vectors", false, map[string]int{"power8": 4, "power10": 2}[cpu]},
			{"countdown", true, 2},
		} {
			if c.kernel == "vectors" && compile.AllocationCheckEnabled {
				continue // the allocation checker lowers vectors as lanes
			}
			name := fmt.Sprintf("%s/%s", cpu, c.kernel)
			// LoopAlignment 1: padding would obscure the instruction count per iteration.
			spec := compile.TargetSpec{Architecture: "ppc64le", Tier: compile.TierBaseline, CPU: abi.CPUProfile{Level: cpu}, Vectors: compile.VectorsRequire("vsx"), LoopAlignment: 1}
			f := asyncManaged(abi.Go)
			f.PreferCompactLoops = c.compact
			var loops, sizes [2]int
			var listings [2]string
			for k, marked := range []bool{false, true} {
				u := asyncUnit(t, spec, f, c.kernel, marked, true)
				_, code, err := compile.AsyncSafeRanges(u)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				listings[k] = asyncListing(t, u)
				from, to := ppc64InnerLoop(ppc64Lines(listings[k]))
				if from < 0 {
					t.Fatalf("%s: no loop\n%s", name, listings[k])
				}
				loops[k], sizes[k] = (to-from)/4+1, len(code)
			}
			if loops[1] != loops[0]+c.extra {
				t.Errorf("%s: the loop has %d instructions unmarked and %d marked, want %d more\n%s\n%s", name, loops[0], loops[1], c.extra, listings[0], listings[1])
			}
			if c.compact && sizes[1] != sizes[0] {
				t.Errorf("%s: %d code bytes unmarked, %d marked\n%s\n%s", name, sizes[0], sizes[1], listings[0], listings[1])
			}
		}
	}
}

// TestAsyncPreemptPPC64SavedState reads the Go toolchain's
// runtime/preempt_ppc64x.s and fails unless asyncPreempt saves and
// restores exactly R3-R29 but R12 and R13, CR, XER, F0-F31 and FPSCR, names
// no vector register and returns through CTR: the state
// async_safe_vmx.go assumes lost (VMX registers, CTR) or kept. A Go release
// that changes the set fails here before the release gate is widened. Edits
// of the source check that the test notices such changes.
func TestAsyncPreemptPPC64SavedState(t *testing.T) {
	out, err := exec.Command("go", "env", "GOROOT", "GOVERSION").Output()
	if err != nil {
		t.Skipf("go env: %v", err)
	}
	env := strings.Fields(string(out))
	if len(env) != 2 || env[1] != runtime.Version() {
		t.Skipf("go env reports %q, not this binary's %s", env, runtime.Version())
	}
	data, err := os.ReadFile(filepath.Join(env[0], "src", "runtime", "preempt_ppc64x.s"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, p := range ppc64PreemptProblems(source) {
		t.Errorf("runtime/preempt_ppc64x.s: %s: re-audit async_safe_vmx.go", p)
	}
	for _, edit := range []struct{ old, new string }{
		{"\tFMOVD F31, 504(R1)\n", ""},                                           // a register no longer saved
		{"\tFMOVD 504(R1), F31\n", ""},                                           // no longer restored
		{"\tMOVD R14, 112(R1)\n", "\tMOVD R12, 112(R1)\n"},                       // a different register
		{"\tMOVD XER, R31\n", "\tMOVD XER, R30\n"},                               // XER not saved
		{"\tFMOVD F0, 256(R1)\n", "\tFMOVD F0, 256(R1)\n\tSTXV VS32, 560(R1)\n"}, // a vector register
		{"\tJMP (CTR)\n", "\tJMP (LR)\n"},                                        // another return
		{"\tMOVD R31, CTR\n", "\tMOVD R31, LR\n"},
	} {
		if !strings.Contains(source, edit.old) {
			t.Fatalf("runtime/preempt_ppc64x.s lacks %q", edit.old)
		}
		if ppc64PreemptProblems(strings.Replace(source, edit.old, edit.new, 1)) == nil {
			t.Errorf("replacing %q by %q goes unnoticed", edit.old, edit.new)
		}
	}
}

// ppc64PreemptProblems returns how asyncPreempt's source differs from the
// state async_safe_vmx.go assumes, or nil.
func ppc64PreemptProblems(source string) []string {
	var problems []string
	var lines []string
	for _, l := range strings.Split(source, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "//") && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "TEXT ") {
			lines = append(lines, l)
		}
	}
	if v := regexp.MustCompile(`\bV(S)?[0-9]+\b`).FindString(source); v != "" {
		problems = append(problems, "names vector register "+v)
	}
	call := slices.Index(lines, "CALL ·asyncPreempt2(SB)")
	if call < 0 {
		return append(problems, "no call of asyncPreempt2")
	}
	store := regexp.MustCompile(`^F?MOVD (R[0-9]+|F[0-9]+), [0-9]+\(R1\)$`)
	load := regexp.MustCompile(`^F?MOVD [0-9]+\(R1\), (R[0-9]+|F[0-9]+)$`)
	special := map[string]string{
		"MOVW CR, R31":     "CR",
		"MOVD XER, R31":    "XER",
		"MOVFL FPSCR, F0":  "FPSCR",
		"MOVFL R31, $0xff": "CR",
		"MOVD R31, XER":    "XER",
		"MOVFL F0, FPSCR":  "FPSCR",
		"MOVD R31, LR":     "LR",
		"MOVD R31, CTR":    "CTR",
		"MOVD LR, R31":     "",
	}
	// The frame, R31's own save and restore, CR's word and the return.
	frame := regexp.MustCompile(`^(MOVDU? R31, -[0-9]+\(R1\)|MOVW R31, [0-9]+\(R1\)|MOVW [0-9]+\(R1\), R31|MOVD \(R1\), R31|ADD \$[0-9]+, R1|JMP \(CTR\))$`)
	set := func(part []string, re *regexp.Regexp) map[string]bool {
		m := map[string]bool{}
		for _, l := range part {
			if r, ok := special[l]; ok {
				if r != "" {
					m[r] = true
				}
			} else if s := re.FindStringSubmatch(l); s != nil {
				m[s[1]] = true
			} else if !frame.MatchString(l) {
				problems = append(problems, fmt.Sprintf("unknown instruction %q", l))
			}
		}
		return m
	}
	want := map[string]bool{"CR": true, "XER": true, "FPSCR": true}
	for r := 3; r <= 29; r++ {
		if r != 12 && r != 13 {
			want[fmt.Sprintf("R%d", r)] = true
		}
	}
	for f := range 32 {
		want[fmt.Sprintf("F%d", f)] = true
	}
	saved := set(lines[:call], store)
	// R31 is stored as the scratch register for CR and XER.
	delete(saved, "R31")
	if fmt.Sprint(saved) != fmt.Sprint(want) {
		problems = append(problems, fmt.Sprintf("saves %v, want %v", saved, want))
	}
	restored := set(lines[call+1:], load)
	for _, r := range []string{"R2", "R12", "R31", "LR", "CTR"} {
		want[r] = true
	}
	if fmt.Sprint(restored) != fmt.Sprint(want) {
		problems = append(problems, fmt.Sprintf("restores %v, want %v", restored, want))
	}
	// The restored set holds CTR: the interrupted PC.
	if lines[len(lines)-1] != "JMP (CTR)" {
		problems = append(problems, "does not return through CTR")
	}
	return problems
}
