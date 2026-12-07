package compile_test

import (
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestMultiResultStreamCheck checks that a Stream with CheckSegments takes
// and refuses calls and returns of several result words as sealing does,
// for a valid program and mutations of its projections and returns.
func TestMultiResultStreamCheck(t *testing.T) {
	u := abi.Word{Bits: 64}
	f32 := abi.Word{Kind: abi.WordFloat, Bits: 32}
	i8 := abi.Word{Kind: abi.WordSigned, Bits: 8}
	b := n.NewBuilder()
	x := b.ParamWord(u)
	v := b.Call(abi.Go, b.CastNative(b.Symbol("f")), abi.Signature{Params: []abi.Word{u}, Results: []abi.Word{u, f32, i8}}, x)
	other := b.NewLabel()
	b.Branch(b.IsZero(v[0]), other)
	b.Return(v[0], v[1], v[2])
	b.Bind(other)
	b.Return(x, v[1], v[2])
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	var segs []ir.Segment
	if err := compile.ProgramSegments(sealedView(p), func(s *ir.Segment) error {
		segs = append(segs, copySegment(s))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	projection := func(segs []ir.Segment, k int) *ir.Instruction {
		for si := range segs {
			for i := range segs[si].Code {
				if ins := &segs[si].Code[i]; ins.Op == ir.OpCallResult && ins.Imm == uint64(k) {
					return ins
				}
			}
		}
		t.Fatal("no projection")
		return nil
	}
	mutations := map[string]func(segs []ir.Segment){
		"unchanged":         func([]ir.Segment) {},
		"dropped":           func(segs []ir.Segment) { *projection(segs, 2) = ir.Instruction{Op: ir.OpConst, Bits: 8} },
		"width":             func(segs []ir.Segment) { projection(segs, 1).Bits = 64 },
		"index":             func(segs []ir.Segment) { projection(segs, 2).Imm = 1 },
		"call":              func(segs []ir.Segment) { projection(segs, 1).A = 0 },
		"not after a call":  func(segs []ir.Segment) { *projection(segs, 1) = ir.Instruction{Op: ir.OpConst, Bits: 32} },
		"C call":            func(segs []ir.Segment) { segs[0].Code[projection(segs, 1).A].Op = ir.OpCallC },
		"short return":      func(segs []ir.Segment) { segs[len(segs)-1].Step.ResultParts = segs[len(segs)-1].Step.ResultParts[:2] },
		"listed results":    func(segs []ir.Segment) { segs[0].Signature.Results = []abi.Word{u, f32} },
		"listed kinds only": func(segs []ir.Segment) { segs[0].Signature.Results = []abi.Word{u, {Bits: 32}, {Bits: 8}} },
	}
	f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
	for _, arch := range []string{"arm64", "amd64"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for name, mutate := range mutations {
				mut := copySegments(segs)
				mutate(mut)
				if err := checkAgainstSeal(target, f, mut); err != nil {
					t.Errorf("%s %d %s: %v", arch, tier, name, err)
				}
			}
		}
	}
}
