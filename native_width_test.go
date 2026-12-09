package nyanjit_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

type nativeViewRecord struct {
	A uint64
	N int
}

var nativeViewCell = nativeViewRecord{A: 7, N: 9}

// hostViews builds one function per view that embeds this process's
// layouts or addresses: each returns a value read through the view.
var hostViews = []struct {
	name  string
	build func(b *nyanjit.Builder)
}{
	{"ValueParam", func(b *nyanjit.Builder) { b.Return(nyanjit.ValueParam[nativeViewRecord](b).Field("A")) }},
	{"PointerParam", func(b *nyanjit.Builder) { b.Return(nyanjit.PointerParam[nativeViewRecord](b).Field("A")) }},
	{"SliceParam", func(b *nyanjit.Builder) { b.Return(nyanjit.SliceParam[uint64](b).Len()) }},
	{"StackData", func(b *nyanjit.Builder) { b.Return(nyanjit.StackData[nativeViewRecord](b).Field("N")) }},
	{"ValueCell", func(b *nyanjit.Builder) { b.Return(nyanjit.ValueCell(b, &nativeViewCell).Field("A")) }},
	{"SliceCell", func(b *nyanjit.Builder) { b.Return(nyanjit.SliceCell(b, []uint64{1, 2, 3}).Len()) }},
}

// otherWidthArchitecture is an architecture whose pointer width differs
// from this process's, and hostWidthArchitecture one whose width is this
// process's.
func otherWidthArchitecture() string {
	if strconv.IntSize == 64 {
		return "386"
	}
	return "amd64"
}

func hostWidthArchitecture() string {
	if strconv.IntSize == 64 {
		return "amd64"
	}
	return "386"
}

var nativeTiers = []compile.Tier{compile.TierBaseline, compile.TierOptimized}

// TestBoundBuilderRefusesHostViews checks that a Builder bound to a target
// of another pointer width refuses every view that embeds this process's
// layouts or addresses (a Segment has no HostPointerBits), and that one
// bound to a target of this width accepts them.
func TestBoundBuilderRefusesHostViews(t *testing.T) {
	for _, tier := range nativeTiers {
		for _, view := range hostViews {
			other, err := compile.NewTarget(compile.TargetSpec{Architecture: otherWidthArchitecture(), Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			b := nyanjit.NewBuilderFor(other, compile.Func{ABI: abi.C})
			view.build(b)
			if _, err := b.Lower(); !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "bound to a target") {
				t.Errorf("tier %d %s for %s: Lower returned %v, want the bound-Builder refusal", tier, view.name, otherWidthArchitecture(), err)
			}
			same, err := compile.NewTarget(compile.TargetSpec{Architecture: hostWidthArchitecture(), Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			b = nyanjit.NewBuilderFor(same, compile.Func{ABI: abi.C})
			view.build(b)
			if _, err := b.Lower(); err != nil {
				t.Errorf("tier %d %s for %s: Lower returned %v", tier, view.name, hostWidthArchitecture(), err)
			}
		}
	}
}

// TestHostViewsSetHostPointerBits checks that a sealed program with a view
// records this process's pointer width, which Lower then requires.
func TestHostViewsSetHostPointerBits(t *testing.T) {
	for _, view := range hostViews {
		b := nyanjit.NewBuilder()
		view.build(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatalf("%s: %v", view.name, err)
		}
		if got := p.HostPointerBits(); got != strconv.IntSize {
			t.Errorf("%s: HostPointerBits %d, want %d", view.name, got, strconv.IntSize)
		}
		for _, tier := range nativeTiers {
			other, err := compile.NewTarget(compile.TargetSpec{Architecture: otherWidthArchitecture(), Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := compile.Lower(other, p, compile.Func{ABI: abi.C}); !errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("tier %d %s for %s: Lower returned %v, want ErrInvalidFunction", tier, view.name, otherWidthArchitecture(), err)
			}
			same, err := compile.NewTarget(compile.TargetSpec{Architecture: hostWidthArchitecture(), Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := compile.Lower(same, p, compile.Func{ABI: abi.C}); err != nil {
				t.Errorf("tier %d %s for %s: Lower returned %v", tier, view.name, hostWidthArchitecture(), err)
			}
		}
	}
	// A program without views is valid for every target.
	b := nyanjit.NewBuilder()
	b.Return(b.Add(b.ParamNative(), b.ConstNative(1)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if got := p.HostPointerBits(); got != 0 {
		t.Errorf("plain program: HostPointerBits %d", got)
	}
}

// TestConstNativeRange checks that a native constant lowers for 386 only
// when it is the zero or sign extension of its low 32 bits, through a sealed
// program and a bound Builder at both tiers, and for amd64 whatever it is.
func TestConstNativeRange(t *testing.T) {
	for _, c := range []struct {
		value uint64
		fits  bool
	}{
		{1 << 40, false},
		{0x1_0000_0000, false},
		{0xffff_ffff_0000_0000, false},
		{0, true},
		{0x8000_0000, true},
		{0xffff_ffff, true},
		{^uint64(0), true},
		{^uint64(63), true},
	} {
		build := func(b *nyanjit.Builder) {
			b.Return(b.Xor(b.ParamNative(), b.ConstNative(c.value)))
		}
		for _, tier := range nativeTiers {
			for _, arch := range []string{"amd64", "386"} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				valid := c.fits || arch == "amd64"
				check := func(path string, err error) {
					t.Helper()
					switch {
					case valid && err != nil:
						t.Errorf("tier %d %s %s ConstNative(%#x): %v", tier, arch, path, c.value, err)
					case !valid && !errors.Is(err, compile.ErrInvalidFunction):
						t.Errorf("tier %d %s %s ConstNative(%#x): %v, want ErrInvalidFunction", tier, arch, path, c.value, err)
					}
				}
				b := nyanjit.NewBuilder()
				build(b)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				_, err = compile.Lower(target, p, compile.Func{ABI: abi.C})
				check("Lower", err)
				b = nyanjit.NewBuilderFor(target, compile.Func{ABI: abi.C})
				build(b)
				_, err = b.Lower()
				check("bound Builder", err)
			}
		}
	}
}

// TestBoundOptimizedDataViewRecording lowers a TierOptimized Stream with a
// Data view parameter that the engine leaves to the SSA pipeline (a vector
// load): the Stream's recording, which seals, must carry HostPointerBits
// for its typed parameter (segments do not).
func TestBoundOptimizedDataViewRecording(t *testing.T) {
	type lanes struct{ V [4]uint32 }
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: hostWidthArchitecture(), Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"ValueParam", "PointerParam"} {
		b := nyanjit.NewBuilderFor(target, compile.Func{ABI: abi.C})
		d := nyanjit.ValueParam[lanes](b)
		if view == "PointerParam" {
			d = nyanjit.PointerParam[lanes](b)
		}
		v := b.VLoad(ir.Vec(4, 32), d.Addr())
		b.Return(b.CastUnsigned(b.ExtractLane(b.Add(v, v), 1), 64))
		if _, err := b.Lower(); err != nil {
			t.Errorf("%s: Lower returned %v", view, err)
		}
	}
	// Vars across a loop take the SSA pipeline's Var promotion and
	// cross-block passes, which rebuild the program.
	for _, tier := range nativeTiers {
		b := nyanjit.NewBuilder()
		d := nyanjit.PointerParam[lanes](b)
		acc, i := b.Var(b.Const(0)), b.Var(b.Const(0))
		loop, done := b.NewLabel(), b.NewLabel()
		b.Bind(loop)
		b.Branch(b.CompareImmediate(b.Get(i), ir.BranchAboveEqual, 4), done)
		v := b.VLoad(ir.Vec(4, 32), d.Addr())
		b.Set(acc, b.Add(b.Get(acc), b.CastUnsigned(b.ExtractLane(b.Add(v, v), 1), 64)))
		b.Set(i, b.Add(b.Get(i), b.Const(1)))
		b.Jump(loop)
		b.Bind(done)
		b.Return(b.Get(acc))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		tg, err := compile.NewTarget(compile.TargetSpec{Architecture: hostWidthArchitecture(), Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(tg, p, compile.Func{ABI: abi.C}); err != nil {
			t.Errorf("tier %d loop: Lower returned %v", tier, err)
		}
	}
	// The same through a sealed program, at both tiers: the engine's vector
	// legalizer and the SSA pipeline rebuild the program and seal it again.
	for _, tier := range nativeTiers {
		b := nyanjit.NewBuilder()
		d := nyanjit.PointerParam[lanes](b)
		v := b.VLoad(ir.Vec(4, 32), d.Addr())
		b.Return(b.CastUnsigned(b.ExtractLane(b.Add(v, v), 1), 64))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		tg, err := compile.NewTarget(compile.TargetSpec{Architecture: hostWidthArchitecture(), Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := compile.Lower(tg, p, compile.Func{ABI: abi.C}); err != nil {
			t.Errorf("tier %d: Lower returned %v", tier, err)
		}
	}
}
