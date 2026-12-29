package nyanjit_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

func TestDataDeferredErrors(t *testing.T) {
	for _, pointer := range []bool{false, true} {
		b := n.NewBuilder()
		var s n.Data
		if pointer {
			s = n.PointerParam[struct{ X uint32 }](b)
		} else {
			s = n.ValueParam[struct{ X uint32 }](b)
		}
		s.Field("Missing")
		s.At("X").Field("Later")
		s.At("X").Store(b.Const(4))
		b.Return(b.Const(0))
		_, err := b.Finish()
		if !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "Missing") || strings.Contains(err.Error(), "Later") {
			t.Fatalf("first error: %v", err)
		}
	}
	b := n.NewBuilder()
	n.ValueParam[struct{ Bad string }](b)
	b.Return(b.Const(0))
	if _, err := b.Finish(); !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "Bad") {
		t.Fatalf("layout error: %v", err)
	}
	b = n.NewBuilder()
	s := n.ValueParam[struct{ X uint64 }](b)
	s.At("X").Store(b.Const(1))
	if _, err := b.Finish(); !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("read-only Store: %v", err)
	}
	// Zero/uninitialized wrappers and nil builders must not panic.
	n.ValueParam[struct{}](nil).Field("X")
	var zero n.Data
	zero.Field("X")
	zero.At("X").Addr()
	zero.Store(n.Value{})
	zero.Index(n.Value{}, n.Label{})
}

type nativeViewRecord struct {
	A uint64
	N int
}

var nativeViewCell = nativeViewRecord{A: 7, N: 9}

// hostViews builds one function per view that embeds this process's
// layouts or addresses: each returns a value read through the view.
var hostViews = []struct {
	name  string
	build func(b *n.Builder)
}{
	{"ValueParam", func(b *n.Builder) { b.Return(n.ValueParam[nativeViewRecord](b).Field("A")) }},
	{"PointerParam", func(b *n.Builder) { b.Return(n.PointerParam[nativeViewRecord](b).Field("A")) }},
	{"SliceParam", func(b *n.Builder) { b.Return(n.SliceParam[uint64](b).Len()) }},
	{"StackData", func(b *n.Builder) { b.Return(n.StackData[nativeViewRecord](b).Field("N")) }},
	{"ValueCell", func(b *n.Builder) { b.Return(n.ValueCell(b, &nativeViewCell).Field("A")) }},
	{"SliceCell", func(b *n.Builder) { b.Return(n.SliceCell(b, []uint64{1, 2, 3}).Len()) }},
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
			b := n.NewBuilderFor(other, compile.Func{ABI: abi.C})
			view.build(b)
			if _, err := b.Lower(); !errors.Is(err, compile.ErrInvalidFunction) || !strings.Contains(err.Error(), "bound to a target") {
				t.Errorf("tier %d %s for %s: Lower returned %v, want the bound-Builder refusal", tier, view.name, otherWidthArchitecture(), err)
			}
			same, err := compile.NewTarget(compile.TargetSpec{Architecture: hostWidthArchitecture(), Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			b = n.NewBuilderFor(same, compile.Func{ABI: abi.C})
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
		b := n.NewBuilder()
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
	b := n.NewBuilder()
	b.Return(b.Add(b.ParamNative(), b.ConstNative(1)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if got := p.HostPointerBits(); got != 0 {
		t.Errorf("plain program: HostPointerBits %d", got)
	}
}
