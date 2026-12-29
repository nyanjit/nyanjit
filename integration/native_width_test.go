package integration

import (
	"errors"
	"strconv"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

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

func hostWidthArchitecture() string {
	if strconv.IntSize == 64 {
		return "amd64"
	}
	return "386"
}

var nativeTiers = []compile.Tier{compile.TierBaseline, compile.TierOptimized}
