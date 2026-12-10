package compile_test

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

var asyncArchitectures = []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"}

// asyncKernels build loops in a scope that scope opens, marked or not.
var asyncKernels = map[string]func(b *nyanjit.Builder, scope func()){
	// tight: nyancc's reproducer.
	"tight": func(b *nyanjit.Builder, scope func()) {
		flag := b.ParamNative()
		x := b.Var(b.ConstNative(0))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.IsZero(b.Load64(flag)).Not(), done)
		b.Set(x, b.Add(b.Get(x), b.ConstNative(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// hint: tight with a spin-wait hint per poll (OpHint), an ordinary
	// safe PC.
	"hint": func(b *nyanjit.Builder, scope func()) {
		flag := b.ParamNative()
		x := b.Var(b.ConstNative(0))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Hint(ir.HintSpinPause)
		b.Branch(b.IsZero(b.Load64(flag)).Not(), done)
		b.Set(x, b.Add(b.Get(x), b.ConstNative(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// atomic: a spin-wait on an atomic load, whose riscv64 fences must not
	// count as X31 uses.
	"atomic": func(b *nyanjit.Builder, scope func()) {
		flag := b.ParamNative()
		x := b.Var(b.ConstNative(0))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Hint(ir.HintSpinPause)
		b.Branch(b.IsZero(b.AtomicLoad(flag, 64)).Not(), done)
		b.Set(x, b.Add(b.Get(x), b.ConstNative(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// pressure: 24 integer and 8 float accumulators, which reach arm64 X27
	// and loong64 R30 when they are allocatable, and a compare with a wide
	// constant (a riscv64 X31 temporary).
	"pressure": func(b *nyanjit.Builder, scope func()) {
		const vars, fvars = 24, 8
		n := b.Param()
		i := b.Var(b.Const(0))
		a := make([]nyanjit.Var, vars)
		for k := range a {
			a[k] = b.Var(b.Const(uint64(k + 1)))
		}
		f := make([]nyanjit.Var, fvars)
		for k := range f {
			f[k] = b.Var(b.Float64(float64(k) + 0.5))
		}
		scope()
		l, skip, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		for k := range a {
			b.Set(a[k], b.Add(b.Get(a[k]), b.Xor(b.Get(a[(k+1)%vars]), b.Get(i))))
		}
		b.Branch(b.Compare(b.Get(a[3]), ir.BranchEqual, b.Const(0x123456789ab)), skip)
		for k := range f {
			b.Set(f[k], b.FAdd(b.FMul(b.Get(f[k]), b.Float64(0.999)), b.Get(f[(k+1)%fvars])))
		}
		b.Bind(skip)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		x := b.Get(a[0])
		for _, w := range a[1:] {
			x = b.Xor(x, b.Get(w))
		}
		for _, w := range f {
			x = b.Xor(x, b.FToSigned(b.Get(w), 64))
		}
		b.Return(x)
	},
	// calls: Go and C calls in the loop, whose targets pass through the
	// call-target register (riscv64 X31).
	"calls": func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		i, x := b.Var(b.Const(0)), b.Var(b.Const(0))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		r := b.CallGo(b.ConstNative(0x1000), b.Get(x))
		r = b.CallC(b.ConstNative(0x2000), r, b.Get(i))
		b.Set(x, b.Add(r, b.Get(x)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// nested: the loop is in a plain scope inside the marked one, which it
	// inherits the mark from.
	"nested": func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		i, x := b.Var(b.Const(0)), b.Var(b.Const(0))
		scope()
		b.Enter()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		b.Set(x, b.Add(b.Get(x), b.Xor(b.Get(i), b.ShiftRight(b.Get(i), 3))))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Leave()
		b.Return(b.Get(x))
	},
	// minmax: a scalar MaxUnsigned in the loop, which the engine leaves
	// to the SSA pipeline at TierOptimized.
	"minmax": func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		i, x := b.Var(b.Const(0)), b.Var(b.Const(0))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		b.Set(x, b.MaxUnsigned(b.Add(b.Get(x), b.Get(i)), b.Xor(b.Get(x), b.Get(i))))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// switch: a dense switch in the loop, which lowers to a jump table:
	// its code and its data are never safe.
	"switch": func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		i, x := b.Var(b.Const(0)), b.Var(b.Const(0))
		scope()
		l, next, other, done := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		cases := make([]nyanjit.Label, 12)
		for k := range cases {
			cases[k] = b.NewLabel()
		}
		// A 32-bit selector: 386 keeps a 64-bit one's tree.
		b.Switch(b.CastUnsigned(b.And(b.Get(i), b.Const(15)), 32), cases, other)
		for k, c := range cases {
			b.Bind(c)
			b.Set(x, b.Add(b.Mul(b.Get(x), b.Const(31)), b.Const(uint64(k))))
			b.Jump(next)
		}
		b.Bind(other)
		b.Set(x, b.Xor(b.Get(x), b.Const(5)))
		b.Bind(next)
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Get(x))
	},
	// vectors: Vec(2, 64) accumulators, which ppc64le keeps in VSX
	// registers when it does not scalarize them.
	"vectors": func(b *nyanjit.Builder, scope func()) {
		n := b.Param()
		vec := ir.Vec(2, 64)
		i := b.Var(b.Const(0))
		v := b.Var(b.Splat(vec, b.Const(3)))
		scope()
		l, done := b.NewLabel(), b.NewLabel()
		b.Bind(l)
		b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
		b.Set(v, b.Add(b.Get(v), b.Splat(vec, b.Get(i))))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(l)
		b.Bind(done)
		b.Leave()
		b.Return(b.Xor(b.ExtractLane(b.Get(v), 0), b.ExtractLane(b.Get(v), 1)))
	},
}

// asyncManaged is a ContextGoManaged function of abi.
func asyncManaged(flavor abi.Flavor) compile.Func {
	return compile.Func{ABI: flavor, Context: compile.ContextGoManaged, AssumePointerFree: true,
		Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
}

// asyncUnit lowers kernel for spec and f, marked or not, from a Stream or
// a sealed program.
func asyncUnit(t *testing.T, spec compile.TargetSpec, f compile.Func, kernel string, marked, sealed bool) *compile.Unit {
	t.Helper()
	target, err := compile.NewTarget(spec)
	if err != nil {
		t.Fatal(err)
	}
	var b *nyanjit.Builder
	if sealed {
		b = nyanjit.NewBuilder()
	} else {
		b = nyanjit.NewBuilderFor(target, f)
	}
	scope := func() { b.Enter() }
	if marked {
		scope = func() { b.Enter(builder.AsyncSafe) }
	}
	asyncKernels[kernel](b, scope)
	var u *compile.Unit
	if sealed {
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range p.ScopeExits() {
			if x.AsyncSafe != marked && x.ID == 1 {
				t.Fatalf("scope 1: AsyncSafe %v, want %v", x.AsyncSafe, marked)
			}
		}
		u, err = compile.Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
	} else if u, err = b.Lower(); err != nil {
		t.Fatal(err)
	}
	return u
}

// asyncListing returns u's listing: with the template's PCs, or with
// symbolic gateways for a unit of the SSA pipeline whose Go-managed C calls
// need another host's gateways (laid out symbolically, at the same PCs).
func asyncListing(t *testing.T, u *compile.Unit) string {
	t.Helper()
	l, err := u.Listing()
	if errors.Is(err, compile.ErrUnsupported) {
		l, err = u.ListingSymbolic()
	}
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// asyncClobbered matches the register asyncPreempt clobbers on each
// architecture in a listing.
var asyncClobbered = map[string]*regexp.Regexp{
	"arm64":   regexp.MustCompile(`\b[XW]27\b`),
	"loong64": regexp.MustCompile(`\br30\b`),
}

// asyncSaveRestore matches a prologue's save or an epilogue's restore.
var asyncSaveRestore = regexp.MustCompile(`\b(str|ldr|stp|ldp|st\.d|ld\.d)\b.*\b(SP|r3)\b`)

// TestAsyncSafeLowering lowers each kernel marked and unmarked on every
// target, at both tiers and through the SSA pipeline, from Streams and
// sealed programs: unmarked units have no ranges; marked ones have ranges
// (except where lowering may leave them unpreemptible), the same code but
// for the register withheld from the allocation, and none of that
// register. On riscv64, no safe PC has X31 live.
func TestAsyncSafeLowering(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	for _, arch := range asyncArchitectures {
		for _, mode := range []string{"baseline", "optimized", "ssa"} {
			tier := compile.TierBaseline
			if mode != "baseline" {
				tier = compile.TierOptimized
			}
			for _, kernel := range []string{"tight", "hint", "pressure", "calls", "nested", "vectors", "minmax", "switch"} {
				for _, sealed := range []bool{false, true} {
					for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
						name := fmt.Sprintf("%s/%s/%s/sealed=%v/%v", arch, mode, kernel, sealed, flavor)
						spec := compile.TargetSpec{Architecture: arch, Tier: tier}
						f := asyncManaged(flavor)
						// The C entries' Streams also run the segment checker.
						f.CheckSegments = flavor == abi.C
						restore := func() {}
						if mode == "ssa" {
							restore = compile.ForceSSA()
						}
						plain := asyncUnit(t, spec, f, kernel, false, sealed)
						marked := asyncUnit(t, spec, f, kernel, true, sealed)
						restore()
						pipeline := compile.UnitPipeline(marked)
						if mode == "ssa" && pipeline != "ssa" {
							t.Fatalf("%s: lowered by the %s pipeline", name, pipeline)
						}
						none, plainCode, err := compile.AsyncSafeRanges(plain)
						if err != nil || none != nil {
							t.Fatalf("%s: unmarked ranges %v, %v", name, none, err)
						}
						ranges, code, err := compile.AsyncSafeRanges(marked)
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						listing := asyncListing(t, marked)
						if mode == "optimized" && kernel == "minmax" && pipeline != "ssa" {
							// The natural route through the SSA pipeline.
							t.Errorf("%s: lowered by the %s pipeline", name, pipeline)
						}
						plainListing := asyncListing(t, plain)
						// On ppc64le no safe PC has a VMX register or CTR
						// live. Code the SSA pipeline cannot encode on this
						// host (Go-managed C calls of another target) is not
						// checked.
						expect := code != nil
						if arch == "ppc64le" {
							checkPPC64Ranges(t, name, listing, ranges)
						}
						if expect && len(ranges) == 0 {
							t.Errorf("%s: no async-safe ranges\n%s", name, listing)
						}
						if !expect && len(ranges) != 0 {
							t.Errorf("%s: ranges %v, want none", name, ranges)
						}
						if re := asyncClobbered[arch]; re != nil && expect {
							// A C entry saves and restores it; nothing
							// else may use it.
							for _, line := range strings.Split(listing, "\n") {
								if re.MatchString(line) && (flavor != abi.C || !asyncSaveRestore.MatchString(line)) {
									t.Errorf("%s: a marked function uses %s: %s\n%s", name, re, line, listing)
									break
								}
							}
							// The runtime may change it: a C entry saves and
							// restores it.
							if flavor == abi.C && len(re.FindAllString(listing, -1)) < 2 {
								t.Errorf("%s: a marked C entry does not save and restore %s\n%s", name, re, listing)
							}
							if flavor != abi.C && !re.MatchString(plainListing) && !bytes.Equal(code, plainCode) {
								t.Errorf("%s: the marked code differs without the withheld register", name)
							}
						} else if code != nil && !bytes.Equal(code, plainCode) && !(arch == "ppc64le" && ppc64VMXUse.MatchString(plainListing)) {
							// A marked ppc64le block keeps vectors in
							// memory at its entry.
							t.Errorf("%s: the marked code differs\n%s\n%s", name, plainListing, listing)
						}
						if arch == "riscv64" {
							checkRISCV64X31(t, name, listing, ranges)
						}
						if kernel == "switch" {
							checkJumpTableUnsafe(t, name, listing, ranges)
						}
					}
				}
			}
		}
	}
}

// asyncTableData matches a jump table's data line without a PC (386).
var asyncTableData = regexp.MustCompile(`(?m)^\s*\.long `)

// asyncListingPC matches a listing line's PC and text.
var asyncListingPC = regexp.MustCompile(`^\s*([0-9a-f]+):?\s+(.*)$`)

// checkJumpTableUnsafe checks that no range covers a jump table: its data
// words (.word, .long or riscv64's .byte lines) and the indirect jump
// before them. It
// requires a table, which a marked switch kernel has on every target.
func checkJumpTableUnsafe(t *testing.T, name, listing string, ranges []goregister.PCRange) {
	t.Helper()
	lines := strings.Split(listing, "\n")
	tables := 0
	for k, line := range lines {
		m := asyncListingPC.FindStringSubmatch(line)
		if m == nil || !strings.HasPrefix(m[2], ".word") && !strings.HasPrefix(m[2], ".long") && !strings.HasPrefix(m[2], ".byte") {
			continue
		}
		pcs := []string{m[1]}
		if k > 0 {
			if prev := asyncListingPC.FindStringSubmatch(lines[k-1]); prev != nil && !strings.HasPrefix(prev[2], ".") {
				pcs = append(pcs, prev[1]) // the indirect jump
				tables++
			}
		}
		for _, text := range pcs {
			pc, err := strconv.ParseUint(text, 16, 64)
			if err != nil {
				t.Fatalf("%s: %q: %v", name, line, err)
			}
			for _, r := range ranges {
				if int(pc) >= r.Start && int(pc) < r.End {
					t.Errorf("%s: range [%d,%d) covers the jump table at %#x\n%s", name, r.Start, r.End, pc, listing)
					return
				}
			}
		}
	}
	if tables == 0 && !asyncTableData.MatchString(listing) {
		// 386 listings carry no PCs: only the table's presence is
		// checked there (checkAsyncSafeLayout checks its ranges).
		t.Errorf("%s: no jump table\n%s", name, listing)
	}
}

// TestAsyncSafeIgnored checks that other contexts ignore the mark: the
// code equals the unmarked code, with nothing withheld.
func TestAsyncSafeIgnored(t *testing.T) {
	for _, arch := range asyncArchitectures {
		for _, f := range []compile.Func{
			{ABI: abi.Go},
			{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}},
		} {
			spec := compile.TargetSpec{Architecture: arch}
			plain := asyncUnit(t, spec, f, "pressure", false, false)
			marked := asyncUnit(t, spec, f, "pressure", true, false)
			if a, b := asyncListing(t, plain), asyncListing(t, marked); a != b {
				t.Errorf("%s %v: the mark changed the code of another context", arch, f.Context)
			}
			if r, _, err := compile.AsyncSafeRanges(marked); r != nil || err != nil {
				t.Errorf("%s %v: ranges %v, %v", arch, f.Context, r, err)
			}
		}
	}
}

// TestAsyncSafeCompactLoops checks that a marked ppc64le countdown loop
// with PreferCompactLoops keeps its compare and gets ranges, and that the
// unmarked one is a CTR loop.
func TestAsyncSafeCompactLoops(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	f := asyncManaged(abi.Go)
	f.PreferCompactLoops = true
	for _, mode := range []string{"baseline", "ssa"} {
		restore := func() {}
		if mode == "ssa" {
			restore = compile.ForceSSA()
		}
		spec := compile.TargetSpec{Architecture: "ppc64le", Tier: compile.TierOptimized}
		plain := asyncUnit(t, spec, f, "countdown", false, false)
		u := asyncUnit(t, spec, f, "countdown", true, false)
		restore()
		if l := asyncListing(t, plain); !strings.Contains(l, "bdnz") {
			t.Errorf("%s: the unmarked countdown is no CTR loop\n%s", mode, l)
		}
		r, _, err := compile.AsyncSafeRanges(u)
		l := asyncListing(t, u)
		if len(r) == 0 || err != nil || strings.Contains(l, "bdnz") {
			t.Errorf("%s: ranges %v, %v; want some, and no CTR loop\n%s", mode, r, err, l)
		}
		checkPPC64Ranges(t, mode, l, r)
	}
}

// TestAsyncPreemptionRelease checks the Go-version gate: Go 1.26 and 1.27.
func TestAsyncPreemptionRelease(t *testing.T) {
	for version, want := range map[string]bool{
		"go1.27": true, "go1.27.0": true, "go1.27.4": true, "go1.27.12": true,
		"go1.26": true, "go1.26.0": true, "go1.26.11": true,
		"go1.25": false, "go1.25.12": false, "go1.28": false, "go1.28.0": false, "go1.26rc2": false, "go1.26.x": false,
		"go1.27rc1": false, "go1.27.": false, "go1.27.x": false, "devel go1.27-abc": false, "go1.270": false,
	} {
		if got := compile.AsyncPreemptionRelease(version); got != want {
			t.Errorf("%q: %v, want %v", version, got, want)
		}
	}
}

// riscv64Line is one listing line: PC, mnemonic and operands.
var riscv64Line = regexp.MustCompile(`^\s*([0-9a-f]+)\s+(\S+)\s*([^#]*)`)

// checkRISCV64X31 checks, from the listing alone, that X31 is dead at every
// PC of ranges: from each, it is written before it is read or control
// leaves the straight line.
func checkRISCV64X31(t *testing.T, name, listing string, ranges []goregister.PCRange) {
	t.Helper()
	type insn struct {
		pc            int
		mnemonic      string
		reads, writes bool
	}
	var code []insn
	x31 := regexp.MustCompile(`\bx31\b`)
	for _, line := range strings.Split(listing, "\n") {
		m := riscv64Line.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		pc, err := strconv.ParseInt(m[1], 16, 64)
		if err != nil {
			continue
		}
		ops := strings.Split(strings.TrimSpace(m[3]), ",")
		in := insn{pc: int(pc), mnemonic: m[2]}
		store := map[string]bool{"sb": true, "sh": true, "sw": true, "sd": true, "fsw": true, "fsd": true}[in.mnemonic]
		branch := strings.HasPrefix(in.mnemonic, "b")
		for k, op := range ops {
			if !x31.MatchString(op) {
				continue
			}
			if k == 0 && !store && !branch && !strings.Contains(op, "(") {
				in.writes = true
			} else {
				in.reads = true
			}
		}
		code = append(code, in)
	}
	for _, r := range ranges {
		for k, in := range code {
			if in.pc < r.Start || in.pc >= r.End {
				continue
			}
			for _, next := range code[k:] {
				if next.reads {
					t.Errorf("%s: X31 is live at safe PC %#x (read at %#x)", name, in.pc, next.pc)
					break
				}
				if next.writes || next.mnemonic == "jal" || next.mnemonic == "jalr" || next.mnemonic == "ret" || strings.HasPrefix(next.mnemonic, "b") {
					break
				}
			}
		}
	}
}

// TestAsyncSafeSSAVariants lowers marked kernels through the SSA pipeline
// with the options that change its layout (hardening, compact loops, loop
// alignment): the ranges pass both checks, and are present.
func TestAsyncSafeSSAVariants(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	defer compile.ForceSSA()()
	for _, arch := range asyncArchitectures {
		for _, variant := range []string{"harden", "compact", "align"} {
			for _, kernel := range []string{"tight", "pressure", "nested", "calls"} {
				name := fmt.Sprintf("%s/%s/%s", arch, variant, kernel)
				spec := compile.TargetSpec{Architecture: arch, Tier: compile.TierOptimized}
				f := asyncManaged(abi.Go)
				switch variant {
				case "harden":
					if arch == "riscv64" || arch == "loong64" {
						continue // hardened control flow is refused there
					}
					f.Harden = true
				case "compact":
					f.PreferCompactLoops = true
				case "align":
					spec.LoopAlignment = 64
				}
				u := asyncUnit(t, spec, f, kernel, true, false)
				ranges, _, err := compile.AsyncSafeRanges(u)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				if len(ranges) == 0 {
					t.Errorf("%s: ranges %v\n%s", name, ranges, asyncListing(t, u))
				}
				if arch == "riscv64" {
					checkRISCV64X31(t, name, asyncListing(t, u), ranges)
				}
				if arch == "ppc64le" {
					checkPPC64Ranges(t, name, asyncListing(t, u), ranges)
				}
			}
		}
	}
}

// TestAsyncSafeTemplateFrames checks, on the host, the frames the
// Templates hand to goregister: an unmarked function's has no ranges, so it
// is registered as before (FuncFlagAsm, every PC unsafe); a marked one's
// has the unit's ranges, from both pipelines.
func TestAsyncSafeTemplateFrames(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	for _, mode := range []string{"baseline", "ssa"} {
		for _, kernel := range []string{"tight", "pressure", "calls", "nested", "minmax", "switch"} {
			for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
				for _, marked := range []bool{false, true} {
					name := fmt.Sprintf("%s/%s/%v/marked=%v", mode, kernel, flavor, marked)
					spec := compile.TargetSpec{Tier: compile.TierBaseline}
					restore := func() {}
					if mode == "ssa" {
						spec.Tier = compile.TierOptimized
						restore = compile.ForceSSA()
					}
					u := asyncUnit(t, spec, asyncManaged(flavor), kernel, marked, false)
					restore()
					if compile.UnitPipeline(u) != mode {
						t.Fatalf("%s: lowered by the %s pipeline", name, compile.UnitPipeline(u))
					}
					ranges, err := compile.TemplateAsyncSafe(u)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					want, _, err := compile.AsyncSafeRanges(u)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					if !marked && ranges != nil {
						t.Errorf("%s: an unmarked frame has ranges %v", name, ranges)
					}
					if marked && len(ranges) == 0 || fmt.Sprint(ranges) != fmt.Sprint(want) {
						t.Errorf("%s: the Template's ranges %v, the unit's %v", name, ranges, want)
					}
				}
			}
		}
	}
}

// TestAsyncSafeSSAEpilogues marks every block of SSA units async-safe, as
// if their returns lay inside a marked scope (the Builders close nested
// scopes before a return): the ranges must still leave out each epilogue
// from its first restore or frame leave, and a C entry's restore of the
// withheld register, and pass both checks.
func TestAsyncSafeSSAEpilogues(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	defer compile.ForceSSA()()
	for _, arch := range asyncArchitectures {
		for _, kernel := range []string{"tight", "pressure", "calls"} {
			for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
				name := fmt.Sprintf("%s/%s/%v", arch, kernel, flavor)
				u := asyncUnit(t, compile.TargetSpec{Architecture: arch, Tier: compile.TierOptimized}, asyncManaged(flavor), kernel, true, false)
				compile.MarkAllBlocksAsyncSafe(u)
				ranges, _, err := compile.AsyncSafeRanges(u)
				if err != nil {
					t.Fatalf("%s: %v\n%s", name, err, asyncListing(t, u))
				}
				if len(ranges) == 0 {
					t.Errorf("%s: no ranges", name)
				}
			}
		}
	}
}
