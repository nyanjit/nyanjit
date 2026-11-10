package compile

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/ir"
)

// sinProgram returns f(x) = sin(x) on binary64 bits. Its range reduction
// reads the 4/π table that ir.MathPi4Symbol names.
func sinProgram(t *testing.T) *ir.SealedProgram {
	t.Helper()
	b := builder.NewBuilder()
	x, err := b.ParamBits(64)
	if err != nil {
		t.Fatal(err)
	}
	y, err := b.FSin(x)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Return(y); err != nil {
		t.Fatal(err)
	}
	sealed, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

var externalFunc = Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}

// TestExternalUnitsEmbedPi4 checks that a ContextExternal unit carries the
// 4/π table in its own code, on every architecture and in both tiers, so
// linking never binds ir.MathPi4Symbol to this process's table. On 386 the
// table's address is absolute and needs the code base.
func TestExternalUnitsEmbedPi4(t *testing.T) {
	sealed := sinProgram(t)
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"} {
		for _, tier := range []Tier{TierOptimized, TierBaseline} {
			target, err := NewTarget(TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := Lower(target, sealed, externalFunc)
			if err != nil {
				t.Fatalf("%s/%d: %v", arch, tier, err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatalf("%s/%d: Template: %v", arch, tier, err)
			}
			for _, r := range tpl.Relocations() {
				if r.Symbol == ir.MathPi4Symbol {
					t.Fatalf("%s/%d: the table is linked, not embedded", arch, tier)
				}
			}
			code, err := tpl.LinkAt(nil, 0x10000)
			if err != nil {
				t.Fatalf("%s/%d: LinkAt: %v", arch, tier, err)
			}
			if !bytes.Contains(code, mathPi4Bytes) {
				t.Fatalf("%s/%d: the code does not contain the table", arch, tier)
			}
			_, err = tpl.Bytes(nil)
			if arch == "386" && !errors.Is(err, ErrCodeBaseRequired) || arch != "386" && err != nil {
				t.Fatalf("%s/%d: Bytes: %v", arch, tier, err)
			}
			if _, err := tpl.Bind(nil); !errors.Is(err, ErrExternalCallOnly) {
				t.Fatalf("%s/%d: Bind: %v", arch, tier, err)
			}
			// The embedded table leaves nothing for a caller's binding to
			// supply, so linking refuses one.
			if _, err := tpl.LinkAt(execution.Symbols{ir.MathPi4Symbol: 0x1000}, 0x10000); !errors.Is(err, ErrInvalidFunction) {
				t.Fatalf("%s/%d: LinkAt with a table binding: %v", arch, tier, err)
			}
			listing, err := u.Listing()
			if err != nil || listing == "" {
				t.Fatalf("%s/%d: Listing: %v", arch, tier, err)
			}
		}
	}
}

// TestNativeUnitsLinkPi4 checks that other contexts still link the table
// in this process, as before.
func TestNativeUnitsLinkPi4(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native emission needs Linux")
	}
	sealed := sinProgram(t)
	for _, tier := range []Tier{TierOptimized, TierBaseline} {
		target, err := NewTarget(TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := Lower(target, sealed, Func{ABI: abi.C, Stack: externalFunc.Stack})
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		linked := false
		for _, r := range tpl.Relocations() {
			linked = linked || r.Symbol == ir.MathPi4Symbol
		}
		if !linked {
			t.Fatalf("tier %d: the table is not linked", tier)
		}
	}
}

// mapExternal maps an external template's bytes as ordinary code, as a
// raw-byte caller would: Bind refuses external templates. Code-base
// relocations (the 386 table address) are linked at the mapping.
func mapExternal(t *testing.T, tpl *execution.Template) *execution.Code {
	t.Helper()
	relocations := tpl.Relocations()
	local := []machine.Relocation{}
	for _, r := range relocations {
		if r.NeedsCodeBase() {
			local = append(local, r)
		} else {
			t.Fatalf("unexpected symbol relocation %q", r.Symbol)
		}
	}
	raw, err := tpl.LinkAt(nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := tpl.Report()
	words := 0
	for _, location := range r.ArgumentLocations() {
		words += len(location.Words)
	}
	mapped := execution.NewTemplate(raw, r, local, execution.CodeOptions{
		ABI: r.ABI(), Arity: len(r.ArgumentLocations()), ArgumentWords: words, ResultWords: r.ResultWords(),
		WorkspaceBytes: r.WorkspaceBytes(), StackBytes: r.StackBytes() + r.CallStackBytes(),
	}, goregister.Frame{})
	code, err := mapped.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// trigArguments reach every reduction path, including Payne-Hanek, which
// reads the table.
var trigArguments = []float64{0, 0.5, -2.75, 100.25, 1e6 + 0.5, 1 << 29, 1e22, -1e100, 3.5e300, math.MaxFloat64}

func callWide(t *testing.T, code *execution.Code, args ...any) uint64 {
	t.Helper()
	lo, hi, err := code.CallPair(execution.Words(args...)...)
	if err != nil {
		t.Fatal(err)
	}
	if strconv.IntSize == 32 {
		return execution.Wide(lo, hi)
	}
	return uint64(lo)
}

// TestExternalPi4RunsOnHost maps a host external unit's bytes and checks
// sin against package math.
func TestExternalPi4RunsOnHost(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("execution needs Linux")
	}
	sealed := sinProgram(t)
	for _, tier := range []Tier{TierOptimized, TierBaseline} {
		target, err := NewTarget(TargetSpec{Architecture: runtime.GOARCH, Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := Lower(target, sealed, externalFunc)
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code := mapExternal(t, tpl)
		for _, x := range trigArguments {
			if got, want := callWide(t, code, math.Float64bits(x)), math.Float64bits(math.Sin(x)); got != want {
				t.Fatalf("tier %d: sin(%g) = %g, want %g", tier, x, math.Float64frombits(got), math.Sin(x))
			}
		}
		code.Close()
	}
}

// TestExternalPi4AroundCall takes the table's address on both sides of an
// outbound C call. ppc64le's address sequence moves LR through R12, and a
// call through R12 sets LR too, so a sequence that lost LR, or a call that
// the sequence clobbered, would return to the wrong place.
func TestExternalPi4AroundCall(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("execution needs Linux")
	}
	// The callee returns its argument: g(x) = x.
	identity := builder.NewBuilder()
	p, _ := identity.ParamBits(64)
	identity.Return(p)
	callee, err := identity.Finish()
	if err != nil {
		t.Fatal(err)
	}
	host, err := NewTarget(TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	cu, err := Lower(host, callee, Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	ct, err := cu.Template()
	if err != nil {
		t.Fatal(err)
	}
	g, err := ct.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	address, err := g.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	// f(x, g) = sin(g(sin(x))).
	b := builder.NewBuilder()
	x, _ := b.ParamBits(64)
	fn, _ := b.ParamNative()
	inner, _ := b.FSin(x)
	called, err := b.CallC(fn, inner)
	if err != nil {
		t.Fatal(err)
	}
	outer, _ := b.FSin(called)
	b.Return(outer)
	sealed, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []Tier{TierOptimized, TierBaseline} {
		target, err := NewTarget(TargetSpec{Architecture: runtime.GOARCH, Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := Lower(target, sealed, externalFunc)
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code := mapExternal(t, tpl)
		for _, v := range trigArguments {
			if got, want := callWide(t, code, math.Float64bits(v), address), math.Float64bits(math.Sin(math.Sin(v))); got != want {
				t.Fatalf("tier %d: sin(sin(%g)) = %g, want %g", tier, v, math.Float64frombits(got), math.Float64frombits(want))
			}
		}
		code.Close()
	}
}

// TestExternalTemplatesConcurrent encodes distinct external units for every
// architecture and tier at once and checks they match sequential encoding.
func TestExternalTemplatesConcurrent(t *testing.T) {
	sealed := sinProgram(t)
	type unit struct {
		arch string
		tier Tier
	}
	var units []unit
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"} {
		for _, tier := range []Tier{TierOptimized, TierBaseline} {
			units = append(units, unit{arch, tier})
		}
	}
	encode := func(u unit) ([]byte, error) {
		target, err := NewTarget(TargetSpec{Architecture: u.arch, Tier: u.tier})
		if err != nil {
			return nil, err
		}
		lowered, err := Lower(target, sealed, externalFunc)
		if err != nil {
			return nil, err
		}
		tpl, err := lowered.Template()
		if err != nil {
			return nil, err
		}
		return tpl.LinkAt(nil, 0x10000)
	}
	want := make([][]byte, len(units))
	for i, u := range units {
		code, err := encode(u)
		if err != nil {
			t.Fatal(err)
		}
		want[i] = code
	}
	const rounds = 4
	errs := make(chan error, rounds*len(units))
	var wg sync.WaitGroup
	for range rounds {
		for i, u := range units {
			wg.Add(1)
			go func() {
				defer wg.Done()
				code, err := encode(u)
				if err == nil && !bytes.Equal(code, want[i]) {
					err = fmt.Errorf("%s/%d: concurrent bytes differ", u.arch, u.tier)
				}
				if err != nil {
					errs <- err
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// TestExternalPi4FarTable places the table more than 1 MiB after the code
// that takes its address, beyond arm64 ADR's reach, so both tiers must
// switch to the long form; on arm64 the code also runs.
func TestExternalPi4FarTable(t *testing.T) {
	if testing.Short() {
		t.Skip("lowers a 1 MiB function")
	}
	const steps = 160000
	b := builder.NewBuilder()
	x, _ := b.ParamBits(64)
	y, _ := b.FSin(x)
	acc := y
	for i := range steps {
		k, _ := b.ConstBits(64, uint64(i)|1)
		acc, _ = b.Mul(acc, k)
		acc, _ = b.Xor(acc, x)
	}
	b.Return(acc)
	sealed, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	want := func(v float64) uint64 {
		a, bits := math.Float64bits(math.Sin(v)), math.Float64bits(v)
		for i := range steps {
			a = a*(uint64(i)|1) ^ bits
		}
		return a
	}
	for _, tier := range []Tier{TierOptimized, TierBaseline} {
		target, err := NewTarget(TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := Lower(target, sealed, externalFunc)
		if err != nil {
			t.Fatal(err)
		}
		if u.Report().CodeBytes() <= 1<<20 {
			t.Fatalf("tier %d: %d code bytes do not test the long form", tier, u.Report().CodeBytes())
		}
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(listing, "adr X16, .") {
			t.Fatalf("tier %d: no long table address in the listing", tier)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "linux" || runtime.GOARCH != "arm64" {
			continue
		}
		code := mapExternal(t, tpl)
		for _, v := range trigArguments {
			if got := callWide(t, code, math.Float64bits(v)); got != want(v) {
				t.Fatalf("tier %d: f(%g) = %#x, want %#x", tier, v, got, want(v))
			}
		}
		code.Close()
	}
}

// TestExternalPi4AsCallArgument passes the table's address to an outbound C
// call, so its address sequence runs while the call's target and arguments
// are being placed (on ppc64le the target goes to R12, which the sequence
// uses for LR). The callee returns the address; the function loads word 1.
func TestExternalPi4AsCallArgument(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("execution needs Linux")
	}
	identity := builder.NewBuilder()
	p, _ := identity.ParamNative()
	identity.Return(p)
	callee, err := identity.Finish()
	if err != nil {
		t.Fatal(err)
	}
	host, err := NewTarget(TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	cu, err := Lower(host, callee, Func{ABI: abi.C})
	if err != nil {
		t.Fatal(err)
	}
	ct, err := cu.Template()
	if err != nil {
		t.Fatal(err)
	}
	g, err := ct.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	address, err := g.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	native := uint8(strconv.IntSize)
	sealed, err := ir.SealOwned(&ir.Program{
		Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: native},
			{Op: ir.OpConst, Bits: native, Symbol: ir.MathPi4Symbol},
			{Op: ir.OpCallC, Bits: native, Args: []int{0, 1}},
			{Op: ir.OpConst, Bits: native, Imm: 8},
			{Op: ir.OpAdd, Bits: native, A: 2, B: 3},
			{Op: ir.OpLoad64, Bits: 64, A: 4},
		},
		Arity: 1, Result: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []Tier{TierOptimized, TierBaseline} {
		target, err := NewTarget(TargetSpec{Architecture: runtime.GOARCH, Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := Lower(target, sealed, externalFunc)
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code := mapExternal(t, tpl)
		if got := callWide(t, code, address); got != pi4[1] {
			t.Fatalf("tier %d: word 1 = %#x, want %#x", tier, got, pi4[1])
		}
		code.Close()
	}
}

// TestExternalPi4InLeafCompare compares a parameter with the table's
// address in a branch of a frameless function. On ppc64le's baseline the
// compare holds its left operand in R12 and builds its right one in R11, so
// the address sequence must keep LR without R12; it must also leave R0 zero.
func TestExternalPi4InLeafCompare(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("execution needs Linux")
	}
	native := uint8(strconv.IntSize)
	for _, swap := range []bool{false, true} {
		b := builder.NewBuilder()
		x, _ := b.ParamBits(native)
		table, _ := b.Symbol(ir.MathPi4Symbol)
		if native != 64 {
			table, _ = b.CastUnsigned(table, native)
		}
		left, right := x, table
		if swap {
			left, right = table, x
		}
		predicate, err := b.Compare(left, ir.BranchEqual, right)
		if err != nil {
			t.Fatal(err)
		}
		equal := b.NewLabel()
		if err := b.Branch(predicate, equal); err != nil {
			t.Fatal(err)
		}
		two, _ := b.ConstBits(native, 2)
		b.Return(two)
		b.Bind(equal)
		// Read word 1 through the parameter, which equals the address here.
		eight, _ := b.ConstBits(native, 8)
		at, _ := b.Add(x, eight)
		word, _ := b.Load64(at)
		b.Return(word)
		sealed, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		for _, tier := range []Tier{TierOptimized, TierBaseline} {
			target, err := NewTarget(TargetSpec{Architecture: runtime.GOARCH, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := Lower(target, sealed, externalFunc)
			if err != nil {
				t.Fatal(err)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code := mapExternal(t, tpl)
			entry, err := code.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}
			if got := callWide(t, code, uintptr(12345)); got != 2 {
				t.Fatalf("swap %v tier %d: unequal compare gave %#x", swap, tier, got)
			}
			// The table follows the code; find it in the mapped bytes.
			raw, _ := tpl.LinkAt(nil, uint64(entry))
			offset := bytes.Index(raw, mathPi4Bytes)
			if offset < 0 {
				t.Fatal("no table in the code")
			}
			if got := callWide(t, code, entry+uintptr(offset)); got != pi4[1] {
				t.Fatalf("swap %v tier %d: equal compare gave %#x, want %#x", swap, tier, got, pi4[1])
			}
			code.Close()
		}
	}
}

// TestExternalBeyondHostProfile encodes an external unit for this host's
// architecture with a CPU profile the host lacks, which only other contexts
// reject, and checks that Bind still refuses it without mapping.
func TestExternalBeyondHostProfile(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("host profiles are for Linux")
	}
	candidates := map[string][]abi.CPUProfile{
		"amd64":   {{Level: "x86-64-v4"}, {Level: "x86-64-v3"}},
		"386":     {{Level: "i686", Extensions: []string{"bmi2"}}, {Level: "i686", Extensions: []string{"pclmulqdq"}}},
		"arm64":   {{Extensions: []string{"sve2"}}, {Extensions: []string{"lse"}}, {Extensions: []string{"pmull"}}},
		"riscv64": {{Level: "rva23u64"}, {Level: "rv64gc", Extensions: []string{"zbb"}}},
		"ppc64le": {{Level: "power10"}, {Level: "power9"}},
		"loong64": {{Level: "la64v1.0", Extensions: []string{"lasx"}}, {Level: "la64v1.0", Extensions: []string{"lsx"}}},
	}
	sealed := sinProgram(t)
	for _, cpu := range candidates[runtime.GOARCH] {
		spec := TargetSpec{Architecture: runtime.GOARCH, CPU: cpu}
		target, err := NewTarget(spec)
		if err != nil {
			t.Fatal(err)
		}
		native, err := Lower(target, sealed, Func{ABI: abi.C, Stack: externalFunc.Stack})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := native.Template(); !errors.Is(err, ErrCPUUnsupported) {
			continue // the host has this profile
		}
		u, err := Lower(target, sealed, externalFunc)
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatalf("%v: external template: %v", cpu, err)
		}
		if _, err := tpl.Bind(nil); !errors.Is(err, ErrExternalCallOnly) {
			t.Fatalf("%v: Bind: %v", cpu, err)
		}
		if got := u.Report().CPU(); !got.Supports(cpu) && cpu.Level != "" {
			t.Fatalf("%v: report CPU %v", cpu, got)
		}
		return
	}
	t.Skip("the host has every candidate profile")
}
