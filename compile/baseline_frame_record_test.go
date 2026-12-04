package compile_test

import (
	"regexp"
	"strconv"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
)

// frameRecordListing lowers build for arm64 at the baseline tier with f.
func frameRecordListing(t *testing.T, f compile.Func, build func(*n.Builder)) string {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		t.Fatal(err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestBaselineFrameRecordListing checks on arm64 that a C frame of 16 to
// 496 bytes opens with the AAPCS64 frame record (STP X29, X30 pre-indexed,
// MOV X29, SP) and leaves with one LDP, that a larger one keeps Go's
// layout, and that a Go-ABI function keeps Go's layout at any size.
func TestBaselineFrameRecordListing(t *testing.T) {
	record := regexp.MustCompile(`(?m)^\s*0000  stp X29, X30, \[SP, #-(\d+)\]!\n\s*0004  mov X29, SP$`)
	leave := regexp.MustCompile(`(?m)\sldp X29, X30, \[SP\], #(\d+)$`)
	goSmall := regexp.MustCompile(`(?m)^\s*0000  str X30, \[SP, #-(\d+)\]!$`)
	goLarge := regexp.MustCompile(`(?m)^\s*0000  mov X17, SP$`)
	c := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	seenRecord, seenLarge := false, false
	for live := 1; live <= 80; live++ {
		l := frameRecordListing(t, c, earlyReturnBuild(0x1000, live))
		if m := record.FindStringSubmatch(l); m != nil {
			seenRecord = true
			frame, _ := strconv.Atoi(m[1])
			if frame < 16 || frame > 496 || frame%16 != 0 {
				t.Errorf("%d live: frame record of %d bytes:\n%s", live, frame, l)
			}
			for _, x := range leave.FindAllStringSubmatch(l, -1) {
				if x[1] != m[1] {
					t.Errorf("%d live: LDP leaves %s bytes of a %s-byte frame:\n%s", live, x[1], m[1], l)
				}
			}
			if len(leave.FindAllString(l, -1)) == 0 {
				t.Errorf("%d live: no LDP leaving the frame:\n%s", live, l)
			}
			continue
		}
		switch {
		case goLarge.MatchString(l):
			seenLarge = true // above 240 bytes, built in X17; a record frame would fit only to 496
			if m := regexp.MustCompile(`(?m)\sadd SP, SP, #(\d+)$`).FindAllStringSubmatch(l, -1); len(m) == 0 {
				t.Errorf("%d live: a large frame without its ADD SP:\n%s", live, l)
			}
		case goSmall.MatchString(l):
			t.Errorf("%d live: a small C frame in Go's layout:\n%s", live, l)
		default:
			t.Errorf("%d live: no frame:\n%s", live, l)
		}
	}
	if !seenRecord || !seenLarge {
		t.Errorf("record frames seen %v, larger frames seen %v", seenRecord, seenLarge)
	}
	// A Go-ABI function keeps Go's layout, which the Go runtime unwinds.
	g := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	l := frameRecordListing(t, g, func(b *n.Builder) {
		// Forty values live to the end spill: a frame without calls.
		x := b.Param()
		vs := make([]n.Value, 40)
		for k := range vs {
			vs[k] = b.Mul(x, b.Const(uint64(2*k+3)))
		}
		s := b.Const(0)
		for k := len(vs) - 1; k >= 0; k-- {
			s = b.Xor(b.ShiftLeft(s, 1), vs[k])
		}
		b.Return(s)
	})
	if goLayout := goSmall.MatchString(l) || goLarge.MatchString(l); record.MatchString(l) || !goLayout {
		t.Errorf("Go ABI: frame record %v, Go layout %v:\n%s", record.MatchString(l), goLayout, l)
	}
	// A leaf with nothing in its frame takes none: the reserved slot alone
	// does not make one.
	l = frameRecordListing(t, c, func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(1))) })
	if record.MatchString(l) || goSmall.MatchString(l) || goLarge.MatchString(l) {
		t.Errorf("leaf: a frame:\n%s", l)
	}
}
