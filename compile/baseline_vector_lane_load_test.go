package compile_test

import (
	"regexp"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// laneLoadShapes are vectorLaneLoadBuild's shapes, each with whether the
// engine loads straight into the vector on arm64 and amd64.
var laneLoadShapes = []struct {
	shape  string
	direct bool
}{
	{"32", true},       // a 32-bit load into lane 0 of a zero vector
	{"64", true},       // the same with 64-bit lanes
	{"raw", true},      // OpVZero and OpVInsertZero, as a Wasm front end emits them
	{"gpfirst", true},  // an integer use of the load before the insert
	{"call", true},     // the vector lives across a call
	{"loop", true},     // in a loop that widens the lane's bytes, as Wasm's load32_zero
	{"store", false},   // a store between the load and the insert
	{"between", false}, // a call between the load and the insert
	{"nonzero", false}, // lane 0 of a loaded vector
	{"const", false},   // lane 0 of a nonzero constant
	{"lane1", false},   // lane 1
	{"narrow", false},  // a narrow whose second operand takes the lowest register
}

// vectorLaneLoadBuild builds shape (laneLoadShapes) over the uint32 words
// at src and dst; "call" calls callee and "loop" runs count iterations.
// Every shape stores its vectors to dst, and the scalars it reads to dst+64.
func vectorLaneLoadBuild(callee uintptr, shape string) func(*n.Builder) {
	return func(b *n.Builder) {
		src, dst, count := b.ParamNative(), b.ParamNative(), b.ParamNative()
		typ := ir.Vec(4, 32)
		lane := func(s n.Value, k uint16) n.Value {
			return b.InsertLane(b.ConstVector(typ, make([]byte, 16)), k, s)
		}
		add := func(v n.Value) { b.VStore(dst, b.Add(b.VLoad(v.Type(), dst), v)) }
		switch shape {
		case "32":
			add(lane(b.Load32(src), 0))
		case "64":
			typ = ir.Vec(2, 64)
			add(lane(b.Load64(src), 0))
		case "gpfirst":
			l := b.Load32(src)
			t := b.Add(l, b.ConstBits(32, 5))
			add(lane(l, 0))
			b.Store32(b.Add(dst, b.ConstNative(64)), t)
		case "call":
			v := lane(b.Load32(src), 0)
			b.CallC(b.ConstNative(uint64(callee)), count)
			add(v)
		case "loop":
			i := b.Var(b.ConstNative(0))
			loop, done := b.NewLabel(), b.NewLabel()
			b.Bind(loop)
			b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
			v := b.Reinterpret(ir.Vec(16, 8), lane(b.Load32(b.Add(src, b.ShiftLeft(b.Get(i), 2))), 0))
			w := b.WidenHalfLanes(b.WidenHalfLanes(v, false), false)
			at := b.Add(dst, b.ShiftLeft(b.And(b.Get(i), b.ConstNative(3)), 4))
			b.VStore(at, b.MaxSigned(b.VLoad(typ, at), w))
			b.Set(i, b.Add(b.Get(i), b.ConstNative(1)))
			b.Jump(loop)
			b.Bind(done)
		case "store":
			l := b.Load32(src)
			b.Store32(b.Add(dst, b.ConstNative(64)), b.ConstBits(32, 9))
			add(lane(l, 0))
		case "between":
			l := b.Load32(src)
			b.CallC(b.ConstNative(uint64(callee)), count)
			add(lane(l, 0))
		case "nonzero":
			add(b.InsertLane(b.VLoad(typ, b.Add(src, b.ConstNative(16))), 0, b.Load32(src)))
		case "const":
			data := make([]byte, 16)
			for i := range data {
				data[i] = byte(i + 1)
			}
			add(b.InsertLane(b.ConstVector(typ, data), 0, b.Load32(src)))
		case "lane1":
			add(lane(b.Load32(src), 1))
		case "narrow":
			wide := ir.Vec(8, 16)
			y := b.VLoad(wide, b.Add(src, b.ConstNative(16)))
			x := b.VLoad(wide, src)
			b.VStore(dst, b.NarrowLanesUnsigned(x, y))
		}
		b.Return(b.ConstNative(0))
	}
}

// vectorLaneLoadProgram returns shape's program: "raw" is raw IR.
func vectorLaneLoadProgram(t *testing.T, callee uintptr, shape string) ir.Input {
	if shape != "raw" {
		b := n.NewBuilder()
		vectorLaneLoadBuild(callee, shape)(b)
		p, err := testFinishRaw(b)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	typ := ir.Vec(4, 32)
	p := &ir.Program{Result: 9, Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpLoad32, Bits: 32, A: 0},
		{Op: ir.OpVZero, Type: typ, Bits: 32},
		{Op: ir.OpVInsertZero, Type: typ, Bits: 32, A: 4, B: 3},
		{Op: ir.OpVLoad, Type: typ, Bits: 32, A: 1},
		{Op: ir.OpAdd, Type: typ, Bits: 32, A: 6, B: 5},
		{Op: ir.OpVStore, Type: typ, Bits: 32, A: 1, B: 7},
		{Op: ir.OpConst, Bits: 64},
	}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestBaselineVectorLaneLoadListing checks that a load into lane 0 of a
// zero vector loads the vector itself, with no lane insert: on arm64 for
// every shape, and on amd64 for the raw IR (SSE2 builds the Builder's
// inserts lane by lane before the engine sees them). It also checks that an
// arm64 narrow writes a destination other than its second operand.
func TestBaselineVectorLaneLoadListing(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker lowers vectors as lanes")
	}
	insert := map[string]*regexp.Regexp{
		"arm64": regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+(?:ins|movi) V`),
		"amd64": regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+(?:pxor|pandn|por) `),
	}
	narrowMove := regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+sqxtun2 V31\.16B`)
	for _, arch := range []string{"arm64", "amd64"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range laneLoadShapes {
			if arch == "amd64" && c.shape != "raw" {
				continue
			}
			u, err := compile.Lower(target, vectorLaneLoadProgram(t, 0x10000, c.shape), compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}})
			if err != nil {
				t.Fatal(err)
			}
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if c.shape == "narrow" {
				if narrowMove.MatchString(listing) {
					t.Errorf("%s narrow: the narrow goes through V31:\n%s", arch, listing)
				}
				continue
			}
			if got := insert[arch].MatchString(listing); got == c.direct {
				t.Errorf("%s %q: lane insert %v, want %v:\n%s", arch, c.shape, got, !c.direct, listing)
			}
			load := map[string]string{"32": "ldr S", "raw": "ldr S", "call": "ldr S", "loop": "ldr S", "64": "ldr D", "gpfirst": "fmov D"}[c.shape]
			if arch == "amd64" {
				load = "movq xmm"
			}
			if c.direct && !strings.Contains(listing, load) {
				t.Errorf("%s %q: no %s:\n%s", arch, c.shape, load, listing)
			}
		}
	}
}
