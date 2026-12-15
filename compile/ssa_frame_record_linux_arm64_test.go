package compile_test

import (
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// ssaScribble is what the scribbler stores below its caller's SP.
const ssaScribble = uintptr(0x5c5c5c5c5c5c5c50)

// ssaScribbler compiles s(x) = x+1, a frameless baseline C function that
// first stores ssaScribble in the 16 words below its frame address, its
// caller's SP at the call, as a native callee's frame or a signal frame
// may.
func ssaScribbler(t *testing.T) uintptr {
	c, u := fvCode(t, compile.TierBaseline, checkpointFunc, func(b *n.Builder) {
		x := b.ParamNative()
		cfa := b.FrameAddress()
		pattern := b.ConstNative(uint64(ssaScribble))
		for k := 1; k <= 16; k++ {
			storeNative(b, b.Sub(cfa, b.ConstNative(uint64(8*k))), pattern)
		}
		b.Return(b.Add(x, b.ConstNative(1)))
	})
	if u.Report().StackBytes() != 0 {
		t.Fatalf("the scribbler has a %d-byte frame, which it would overwrite", u.Report().StackBytes())
	}
	return bfEntry(t, c)
}

// ssaWalker compiles g(out, frame), a baseline C function whose frame of
// frame bytes holds the AAPCS64 frame record: it stores in out[0] its
// frame address (its caller's SP at the call) and in out[1] its caller's
// X29, from its record. Where the two agree, the caller's X29 points at its
// own record, and g follows it: out[2] is the caller's saved FP and out[3]
// its saved LR. g calls leaf, so it has a frame.
func ssaWalker(t *testing.T, leaf uintptr) (uintptr, uintptr) {
	c, u := fvCode(t, compile.TierBaseline, checkpointFunc, func(b *n.Builder) {
		out, frame := b.ParamNative(), b.ParamNative()
		cfa := b.FrameAddress()
		fp := loadNative(b, b.Sub(cfa, frame))
		storeNative(b, out, cfa)
		storeNative(b, b.Add(out, b.ConstNative(uint64(fvWord))), fp)
		skip := b.NewLabel()
		b.Branch(b.Compare(fp, ir.BranchNotEqual, cfa), skip)
		storeNative(b, b.Add(out, b.ConstNative(uint64(2*fvWord))), loadNative(b, fp))
		storeNative(b, b.Add(out, b.ConstNative(uint64(3*fvWord))), loadNative(b, b.Add(fp, b.ConstNative(uint64(fvWord)))))
		b.Bind(skip)
		b.Return(fvCallC(b, b.ConstNative(uint64(leaf)), b.ConstNative(1)))
	})
	return bfEntry(t, c), uintptr(u.Report().StackBytes())
}

// TestSSAFrameRecordSurvivesCallee runs C functions the SSA pipeline lowers
// on arm64 (a vector program at TierOptimized, which falls back to it, and
// a scalar one with the pipeline forced), with small and large frames,
// returning and tail-calling. Each f calls a callee that writes the words
// below f's SP, as a native frame may, and then the walker. Go's layout
// saved f's FP there, so f returned with X29 overwritten; with the frame
// record f's X29 is its SP, its record holds the caller's FP and LR, and
// the caller's X29 survives f. The caller h is a baseline C function.
func TestSSAFrameRecordSurvivesCallee(t *testing.T) {
	requireForeign(t)
	scribbler := ssaScribbler(t)
	walker, walkerFrame := ssaWalker(t, fvLeaf(t, compile.TierBaseline))
	hc, hu := fvCode(t, compile.TierBaseline, checkpointFunc, func(b *n.Builder) {
		f, x, out := b.ParamNative(), b.ParamNative(), b.ParamNative()
		r := fvCallC(b, f, x, out)
		b.CallC(b.ConstNative(uint64(walker)), b.Add(out, b.ConstNative(uint64(4*fvWord))), b.ConstNative(uint64(walkerFrame)))
		b.Return(r)
	})
	hEntry, hCode := fvSpan(t, hu, hc)
	vector := onHeap(new([2]uint64))
	vector[0], vector[1] = 0x1234, 0x5678
	data := onHeap(new([80]uintptr))
	for k := range data {
		data[k] = uintptr(k)*0x9e3779b97f4a7c15 + 1
	}
	type shape struct {
		name   string
		vector bool
		live   int
		tail   bool
	}
	build := func(s shape) func(*n.Builder) {
		return func(b *n.Builder) {
			x, out := b.ParamNative(), b.ParamNative()
			var lane0, lane1 n.Value
			if s.vector {
				v := b.VLoad(ir.Vec(2, 64), b.ConstNative(uint64(uintptr(unsafe.Pointer(vector)))))
				lane0, lane1 = b.ExtractLane(v, 0), b.ExtractLane(v, 1)
			}
			// The fallback takes a vector program without control flow.
			var early n.Label
			if !s.vector {
				early = b.NewLabel()
				b.Branch(b.IsZero(x), early)
			}
			vs := ssaLoads(b, b.ConstNative(uint64(uintptr(unsafe.Pointer(data)))), s.live)
			// The loads are 64-bit; so is the sum.
			r := b.CastUnsigned(fvCallC(b, b.ConstNative(uint64(scribbler)), x), 64)
			b.CallC(b.ConstNative(uint64(walker)), out, b.ConstNative(uint64(walkerFrame)))
			for _, v := range vs {
				r = b.Add(b.ShiftLeft(r, 1), b.Xor(v, b.CastUnsigned(x, 64)))
			}
			if s.vector {
				r = b.Add(r, b.Xor(lane0, lane1))
			}
			if s.tail {
				b.TailCallC(b.ConstNative(uint64(scribbler)), r)
			} else {
				b.Return(r)
			}
			if !s.vector {
				b.Bind(early)
				b.Return(b.Const(7))
			}
		}
	}
	want := func(s shape, x uintptr) uintptr {
		if x == 0 && !s.vector {
			return 7
		}
		r := x + 1
		for _, v := range data[:s.live] {
			r = r<<1 + (v ^ x)
		}
		if s.vector {
			r += 0x1234 ^ 0x5678
		}
		if s.tail {
			r++
		}
		return r
	}
	run := func(t *testing.T, s shape, f *execution.Code, fu *compile.Unit) {
		frame := fu.Report().StackBytes()
		if large := s.live > 40; frame == 0 || large != (frame > 496) {
			t.Fatalf("%s: a %d-byte frame", s.name, frame)
		}
		for _, x := range []uintptr{0, 5, 0x9e3779b9} {
			out := onHeap(new([8]uintptr))
			got := cpCall(t, hc, bfEntry(t, f), x, uintptr(unsafe.Pointer(out)))
			if w := want(s, x); got != w {
				t.Errorf("%s x=%#x: result %#x, want %#x", s.name, x, got, w)
			}
			if out[5] != out[4] {
				t.Errorf("%s x=%#x: the caller's X29 is %#x after f returned, want its SP %#x", s.name, x, out[5], out[4])
			}
			if x == 0 && !s.vector {
				continue
			}
			if out[1] != out[0] {
				t.Errorf("%s x=%#x: f's X29 is %#x, want its SP %#x (the frame record)", s.name, x, out[1], out[0])
				continue
			}
			if out[2] != out[4] {
				t.Errorf("%s x=%#x: f's record holds FP %#x, want the caller's X29 %#x", s.name, x, out[2], out[4])
			}
			if out[0]+uintptr(frame) != out[4] {
				t.Errorf("%s x=%#x: f's SP %#x and %d-byte frame end below the caller's SP %#x", s.name, x, out[0], frame, out[4])
			}
			if out[3] < hEntry || out[3] >= hEntry+uintptr(len(hCode)) {
				t.Errorf("%s x=%#x: f's record holds LR %#x, outside the caller's code", s.name, x, out[3])
			}
		}
	}
	var shapes []shape
	for _, live := range []int{2, 70} {
		for _, tail := range []bool{false, true} {
			name := "small"
			if live > 40 {
				name = "large"
			}
			if tail {
				name += " tail"
			}
			shapes = append(shapes, shape{name: name, live: live, tail: tail})
		}
	}
	// The TierOptimized fallback: a vector program without control flow
	// takes the SSA pipeline (a tail call is control flow).
	var vectors []shape
	var fallback []string
	for _, s := range shapes {
		if s.tail {
			continue
		}
		s.vector, s.name = true, "vector "+s.name
		f, fu := fvCode(t, compile.TierOptimized, checkpointFunc, build(s))
		l, err := fu.Listing()
		if err != nil {
			t.Fatal(err)
		}
		vectors, fallback = append(vectors, s), append(fallback, l)
		run(t, s, f, fu)
	}
	t.Run("forced", func(t *testing.T) {
		compile.WithSSAPipeline(t)
		// The vector programs lower as they did at the default tier, so they
		// took the SSA pipeline there.
		for i, s := range vectors {
			_, fu := fvCode(t, compile.TierOptimized, checkpointFunc, build(s))
			if l, err := fu.Listing(); err != nil || l != fallback[i] {
				t.Errorf("%s: the default tier's listing is not the SSA pipeline's (%v):\n%s\n%s", s.name, err, fallback[i], l)
			}
		}
		for _, s := range shapes {
			s.name = "forced " + s.name
			f, fu := fvCode(t, compile.TierOptimized, checkpointFunc, build(s))
			run(t, s, f, fu)
		}
	})
}
