package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// ssaRecordListing lowers build for arm64 at TierOptimized with f and
// returns its listing and frame bytes.
func ssaRecordListing(t *testing.T, f compile.Func, build func(*n.Builder)) (string, int) {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64"})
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
	return l, u.Report().StackBytes()
}

var (
	ssaRecordSmall = regexp.MustCompile(`(?m)^\s*0000  stp X29, X30, \[SP, #-(\d+)\]!\n\s*0004  mov X29, SP$`)
	ssaRecordLarge = regexp.MustCompile(`(?m)^\s*0000  sub SP, SP, #\d+\n(\s*[0-9a-f]+  sub SP, SP, #\d+\n)*\s*[0-9a-f]+  stp X29, X30, \[SP\]\n\s*[0-9a-f]+  mov X29, SP$`)
	// ssaGoLayout matches Go's layout: FP saved or restored below SP.
	ssaGoLayout = regexp.MustCompile(`(?m)\s(stur X29, \[SP, #-8\]|ldur X29, \[SP, #-8\]|str X30, \[SP, #-\d+\]!|mov X17, SP)$`)
	ssaListLine = regexp.MustCompile(`^\s*[0-9a-f]+  (.*)$`)
)

// checkSSARecordFrame checks that listing l, of a function with a frame of
// frame bytes, opens it with the AAPCS64 frame record (one pre-indexed STP
// up to 496 bytes, SP first above), never saves FP in Go's layout, and
// leaves it with the record before every RET and every tail call's BR X16.
func checkSSARecordFrame(t *testing.T, name string, l string, frame int) {
	t.Helper()
	if frame == 0 {
		if strings.Contains(l, "X29") {
			t.Errorf("%s: no frame, yet X29 is written:\n%s", name, l)
		}
		return
	}
	if ssaGoLayout.MatchString(l) {
		t.Errorf("%s: a C frame in Go's layout, FP below SP:\n%s", name, l)
	}
	small := frame <= 496
	if m := ssaRecordSmall.FindStringSubmatch(l); small && (m == nil || m[1] != strconv.Itoa(frame)) {
		t.Errorf("%s: a %d-byte frame opens without STP X29, X30, [SP, #-%d]!; MOV X29, SP:\n%s", name, frame, frame, l)
	}
	if !small && !ssaRecordLarge.MatchString(l) {
		t.Errorf("%s: a %d-byte frame opens without SUB SP steps, STP X29, X30, [SP]; MOV X29, SP:\n%s", name, frame, l)
	}
	var lines []string
	for _, line := range strings.Split(l, "\n") {
		if m := ssaListLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, m[1])
		}
	}
	leaves := 0
	for i, line := range lines {
		if line != "ret" && line != "br X16" {
			continue
		}
		leaves++
		left := false
		if small {
			left = i >= 1 && lines[i-1] == "ldp X29, X30, [SP], #"+strconv.Itoa(frame)
		} else {
			// LDP X29, X30, [SP], then ADD SP steps that sum to the frame.
			j, sum := i-1, 0
			for ; j >= 0 && strings.HasPrefix(lines[j], "add SP, SP, #"); j-- {
				step, _ := strconv.Atoi(strings.TrimPrefix(lines[j], "add SP, SP, #"))
				sum += step
			}
			left = j >= 0 && lines[j] == "ldp X29, X30, [SP]" && sum == frame
		}
		if !left {
			t.Errorf("%s: %q at line %d does not follow the frame record's leave:\n%s", name, line, i, l)
		}
	}
	if leaves == 0 {
		t.Errorf("%s: no return:\n%s", name, l)
	}
}

// ssaLoads loads live words from p onward: values the SSA pipeline cannot
// recompute after a call, so they stay live across it.
func ssaLoads(b *n.Builder, p n.Value, live int) []n.Value {
	vs := make([]n.Value, live)
	for k := range vs {
		vs[k] = b.LoadBits(b.Add(p, b.ConstNative(uint64(8*k))), 64)
	}
	return vs
}

// ssaRecordBuild builds f(x, p): a branch that returns x+1, and one that
// calls callee with live words loaded from p live across the call, then
// returns their sum or, with tail, tail-calls callee with it.
func ssaRecordBuild(callee uintptr, live int, tail bool) func(*n.Builder) {
	return func(b *n.Builder) {
		x, p := b.Param(), b.ParamNative()
		rest := b.NewLabel()
		b.Branch(b.IsZero(x), rest)
		vs := ssaLoads(b, p, live)
		s := b.CallC(b.ConstNative(uint64(callee)), x)
		for k, v := range vs {
			s = b.Add(b.ShiftLeft(s, uint8(k%5+1)), v)
		}
		if tail {
			b.TailCallC(b.ConstNative(uint64(callee)), s)
		} else {
			b.Return(s)
		}
		b.Bind(rest)
		b.Return(b.Add(x, b.Const(1)))
	}
}

// TestSSAFrameRecordListing checks on arm64 that the SSA pipeline opens a C
// frame that is not Go-managed with the AAPCS64 frame record, as the
// baseline engine does (TestBaselineFrameRecordListing): through the
// TierOptimized fallback (a vector program) and through the forced SSA
// pipeline, in ContextExternal and ContextForeign, for frames up to and
// above 496 bytes, at every return and tail call. Go's layout saved FP
// below SP there, where a native callee's frame overwrites it. Go-ABI and
// Go-managed frames keep Go's layout.
func TestSSAFrameRecordListing(t *testing.T) {
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}
	external := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: stack}
	foreign := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: stack}
	// The reported shape: a vector load and a C call, at the default tier,
	// which takes the SSA pipeline for the vector.
	vector := func(live int) func(*n.Builder) {
		return func(b *n.Builder) {
			p, callee := b.ParamNative(), b.ParamNative()
			v := b.VLoad(ir.Vec(2, 64), p)
			vs := ssaLoads(b, b.Add(p, b.ConstNative(16)), live)
			r := b.CallC(callee, b.ExtractLane(v, 0))
			for k, x := range vs {
				r = b.Add(b.ShiftLeft(r, uint8(k%5+1)), x)
			}
			b.Return(b.Add(r, b.ExtractLane(v, 1)))
		}
	}
	lives := []int{0, 1, 8, 40, 70}
	var fallback []string
	seenSmall, seenLarge := false, false
	for _, live := range lives {
		for _, f := range []compile.Func{external, foreign} {
			l, frame := ssaRecordListing(t, f, vector(live))
			if !strings.Contains(l, "ldr Q") {
				t.Fatalf("vector %d: no vector load:\n%s", live, l)
			}
			fallback = append(fallback, l)
			checkSSARecordFrame(t, "vector "+strconv.Itoa(live), l, frame)
			seenSmall, seenLarge = seenSmall || frame > 0 && frame <= 496, seenLarge || frame > 496
		}
	}
	if !seenSmall || !seenLarge {
		t.Errorf("vector: small frames %v, large frames %v", seenSmall, seenLarge)
	}
	t.Run("forced", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		// The vector programs lower as at the default tier: they took the
		// SSA pipeline there.
		i := 0
		for _, live := range lives {
			for _, f := range []compile.Func{external, foreign} {
				if l, _ := ssaRecordListing(t, f, vector(live)); l != fallback[i] {
					t.Errorf("vector %d: the default tier's listing is not the SSA pipeline's:\n%s\n%s", live, fallback[i], l)
				}
				i++
			}
		}
		seenSmall, seenLarge := false, false
		for live := 0; live <= 80; live += 4 {
			for _, f := range []compile.Func{external, foreign} {
				for _, tail := range []bool{false, true} {
					name := "return " + strconv.Itoa(live)
					if tail {
						name = "tail " + strconv.Itoa(live)
					}
					l, frame := ssaRecordListing(t, f, ssaRecordBuild(0x1000, live, tail))
					if tail && !strings.Contains(l, "br X16") {
						t.Fatalf("%s: no tail call:\n%s", name, l)
					}
					checkSSARecordFrame(t, name, l, frame)
					seenSmall, seenLarge = seenSmall || frame > 0 && frame <= 496, seenLarge || frame > 496
				}
			}
		}
		if !seenSmall || !seenLarge {
			t.Errorf("forced: small frames %v, large frames %v", seenSmall, seenLarge)
		}
		// A leaf takes no frame.
		l, frame := ssaRecordListing(t, foreign, func(b *n.Builder) { b.Return(b.Add(b.Param(), b.Const(1))) })
		checkSSARecordFrame(t, "leaf", l, frame)
		// Go-ABI and Go-managed frames keep Go's layout, which the Go
		// runtime unwinds.
		spills := func(b *n.Builder) {
			p := b.ParamNative()
			vs := ssaLoads(b, p, 40)
			// Stores keep the loads apart from their uses.
			for k := range vs {
				b.StoreBits(b.Add(p, b.ConstNative(uint64(8*k))), b.Const(uint64(k)))
			}
			// 64 bits, as the loads are, on hosts of any width.
			s := b.Const(0)
			for k := len(vs) - 1; k >= 0; k-- {
				s = b.Xor(b.ShiftLeft(s, 1), vs[k])
			}
			b.Return(s)
		}
		goABI := compile.Func{ABI: abi.Go, Stack: stack}
		managed := compile.Func{ABI: abi.C, Context: compile.ContextGoManaged, Stack: stack, AssumePointerFree: true}
		for _, f := range []compile.Func{goABI, managed} {
			l, frame := ssaRecordListing(t, f, spills)
			if frame == 0 || !ssaGoLayout.MatchString(l) || strings.Contains(l, "stp X29, X30") {
				t.Errorf("ABI %v context %v: Go layout %v, frame record %v:\n%s", f.ABI, f.Context, ssaGoLayout.MatchString(l), strings.Contains(l, "stp X29, X30"), l)
			}
		}
	})
}
