package compile

import (
	"bytes"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

func TestEngineVectorStorage(t *testing.T) {
	indexes := vectorIndexes{values: []legalizedValue{{lanes: []int{1}, pieces: []vectorPiece{{}}}}, boundary: []int{2}}
	if !indexes.reset() || indexes.values[0].lanes != nil || indexes.values[0].pieces != nil || indexes.boundary[0] != 0 {
		t.Fatal("vector indexes retained stale data")
	}
	indexes.boundary = make([]int, 0, scratchPointerLimit/4+1)
	if indexes.reset() {
		t.Fatal("oversized vector indexes retained")
	}

	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierBaseline})
	opts := target.options(Func{})
	plain := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Bits: 64, Imm: 42}}}
	same, _, err := legalizeVectorsFor(plain, opts, false, true)
	if err != nil || same != plain {
		t.Fatalf("no-op input: %p %v", same, err)
	}
	typ := ir.Vec(2, 64)
	small := laneMoveProgram(typ, typ, ir.OpAdd, nil, 0)
	small.Instructions[4].B = 3
	large := laneMoveProgram(typ, typ, ir.OpIntrinsic, nil, uint64(intrinsic.VCarrylessMul(0, 0)))
	large.Instructions[4].A = 0
	large.Instructions[4].Args = []int{2, 3}
	// Force expansion past the retention limit with nearly the same input size.
	tail := large.Instructions[5:]
	large.Instructions = large.Instructions[:5:5]
	for range 16 {
		ins := large.Instructions[4]
		ins.Args = []int{len(large.Instructions) - 1, 3}
		large.Instructions = append(large.Instructions, ins)
	}
	tail[0].B = len(large.Instructions) - 1
	large.Instructions = append(large.Instructions, tail...)
	large.Result = len(large.Instructions) - 1
	if err := large.Validate(); err != nil {
		t.Fatal(err)
	}
	ssa, _, err := legalizeVectors(small, opts)
	if err != nil {
		t.Fatal(err)
	}
	want := ssa.Clone()
	for _, p := range []*ir.Program{small, large, small, large, small} {
		out, _, err := legalizeVectorsFor(p, opts, false, true)
		if err != nil {
			t.Fatal(err)
		}
		rows := out.Instructions
		if (len(rows) > 4096) != (p == large) {
			t.Fatalf("unexpected expansion %d", len(rows))
		}
		if p == small {
			rows[0].Data = []byte{42}
		}
		releaseEngineVectorRows(rows)
		// Nobody else uses this pool concurrently in this sequential test.
		if p == small && !reflect.DeepEqual(rows[0], ir.Instruction{}) {
			t.Fatal("uncleared row")
		}
		if p == large && rows[0].Op != ir.OpParam {
			t.Fatal("oversized buffer recycled")
		}
	}
	if !reflect.DeepEqual(ssa.Clone(), want) {
		t.Fatal("SSA instructions overwritten")
	}
}

func TestEngineVectorOwnership(t *testing.T) {
	typ := ir.Vec(4, 32)
	p := laneMoveProgram(typ, typ, ir.OpVShuffle, []byte{7, 0, 5, 2}, 0)
	sealed, err := ir.SealOwned(p.Clone())
	if err != nil {
		t.Fatal(err)
	}
	f := Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}
	for _, tier := range []Tier{TierBaseline, TierOptimized} {
		target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: tier})
		lower := func() *Unit {
			u, err := Lower(target, sealed, f)
			if err != nil {
				t.Error(err)
				return nil
			}
			return u
		}
		code := func(u *Unit) []byte {
			if u == nil {
				return nil
			}
			tmpl, err := u.Template()
			if err != nil {
				t.Error(err)
				return nil
			}
			b, err := tmpl.Bytes(nil)
			if err != nil {
				t.Error(err)
			}
			return b
		}
		want := code(lower())
		if len(want) == 0 {
			t.Fatal("empty template")
		}
		held := lower()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 16 {
					if !bytes.Equal(code(lower()), want) {
						t.Error("concurrent lowering changed output")
						return
					}
				}
			})
		}
		wg.Wait()
		if !bytes.Equal(code(held), want) || !reflect.DeepEqual(sealed.Clone(), p.Clone()) {
			t.Fatal("retained unit or input changed")
		}
	}
}

func TestEngineVectorFallbackStorage(t *testing.T) {
	// A sub-register comparison is considered by the engine, but neither
	// plan has native pieces. The optimized tier retries with SSA.
	b := builder.NewBuilder()
	x := must(b.VLoad(ir.Vec(2, 32), must(b.ParamNative())))
	mustDo(b.Return(must(b.MaskBits(must(b.VCompare(x, ir.BranchGreater, x))))))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized})
	f := Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}
	before := p.Clone()
	if _, _, err := lowerBaseline(target, p, f, false); !errors.Is(err, errBaselineVectors) {
		t.Fatalf("expected SSA retry, got %v", err)
	}
	if _, err := Lower(target, p, f); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, p.Clone()) {
		t.Fatal("fallback changed sealed input")
	}
}
