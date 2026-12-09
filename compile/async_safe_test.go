package compile_test

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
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

// asyncListing returns u's listing.
func asyncListing(t *testing.T, u *compile.Unit) string {
	t.Helper()
	l, err := u.Listing()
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

// ppc64Vector matches a VSX or VMX instruction in a ppc64le listing.
var ppc64Vector = regexp.MustCompile(`\b(lxv\w*|stxv\w*|xx\w+|xv\w+|v[a-z]+\w*)\s`)

// asyncSaveRestore matches a prologue's save or an epilogue's restore.
var asyncSaveRestore = regexp.MustCompile(`\b(str|ldr|stp|ldp|st\.d|ld\.d)\b.*\b(SP|r3)\b`)

// TestAsyncSafeLowering lowers each kernel marked and unmarked on every
// target, at both tiers, from Streams and sealed programs: unmarked units
// have no ranges; marked ones have ranges (except where lowering may leave
// them unpreemptible), the same code but for the register withheld from
// the allocation, and none of that register. On riscv64, no safe PC has X31
// live.
func TestAsyncSafeLowering(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	for _, arch := range asyncArchitectures {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, kernel := range []string{"tight", "pressure", "calls", "nested", "vectors"} {
				for _, sealed := range []bool{false, true} {
					for _, flavor := range []abi.Flavor{abi.Go, abi.C} {
						name := fmt.Sprintf("%s/%v/%s/sealed=%v/%v", arch, tier, kernel, sealed, flavor)
						spec := compile.TargetSpec{Architecture: arch, Tier: tier}
						f := asyncManaged(flavor)
						// The C entries' Streams also run the segment checker.
						f.CheckSegments = flavor == abi.C
						plain := asyncUnit(t, spec, f, kernel, false, sealed)
						marked := asyncUnit(t, spec, f, kernel, true, sealed)
						none, plainCode, err := compile.AsyncSafeRanges(plain)
						if err != nil || none != nil {
							t.Fatalf("%s: unmarked ranges %v, %v", name, none, err)
						}
						ranges, code, err := compile.AsyncSafeRanges(marked)
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						listing := asyncListing(t, marked)
						plainListing := asyncListing(t, plain)
						baseline := code != nil
						// The SSA pipeline (TierOptimized vectors) and
						// ppc64le functions with vector registers stay
						// unpreemptible; scalarized vectors need not.
						expect := baseline
						if arch == "ppc64le" && kernel == "vectors" {
							expect = len(ranges) != 0
							if expect && ppc64Vector.MatchString(listing) {
								t.Errorf("%s: ranges %v in a function with vector registers\n%s", name, ranges, listing)
							}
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
							if flavor != abi.C && !re.MatchString(plainListing) && !bytes.Equal(code, plainCode) {
								t.Errorf("%s: the marked code differs without the withheld register", name)
							}
						} else if baseline && !bytes.Equal(code, plainCode) {
							t.Errorf("%s: the marked code differs\n%s\n%s", name, plainListing, listing)
						}
						if arch == "riscv64" {
							checkRISCV64X31(t, name, listing, ranges)
						}
					}
				}
			}
		}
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

// TestAsyncSafeCompactLoops checks that a ppc64le function with CTR loops
// gets no ranges.
func TestAsyncSafeCompactLoops(t *testing.T) {
	f := asyncManaged(abi.Go)
	f.PreferCompactLoops = true
	u := asyncUnit(t, compile.TargetSpec{Architecture: "ppc64le"}, f, "pressure", true, false)
	if r, _, err := compile.AsyncSafeRanges(u); r != nil || err != nil {
		t.Errorf("ranges %v, %v; want none", r, err)
	}
}

// TestAsyncPreemptionRelease checks the Go-version gate: Go 1.27 only.
func TestAsyncPreemptionRelease(t *testing.T) {
	for version, want := range map[string]bool{
		"go1.27": true, "go1.27.0": true, "go1.27.4": true, "go1.27.12": true,
		"go1.26": false, "go1.26.11": false, "go1.28": false, "go1.28.0": false,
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
