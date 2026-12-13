package compile_test

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func TestMathIntrinsicSource(t *testing.T) {
	for _, w := range []uint8{32, 64} {
		for id, typed := range map[intrinsic.ID]func(*n.Builder, n.Value) n.Value{
			intrinsic.FSin: (*n.Builder).FSin, intrinsic.FCos: (*n.Builder).FCos,
			intrinsic.FLog: (*n.Builder).FLog, intrinsic.FLog10: (*n.Builder).FLog10,
			intrinsic.FExp:  (*n.Builder).FExp,
			intrinsic.FSinh: (*n.Builder).FSinh,
			intrinsic.FCosh: (*n.Builder).FCosh,
			intrinsic.FTanh: (*n.Builder).FTanh,
		} {
			build := func(generic bool) *ir.SealedProgram {
				b := n.NewBuilder()
				x := b.ParamBits(w)
				if generic {
					b.Return(b.Intrinsic(id, x))
				} else {
					b.Return(typed(b, x))
				}
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			p := build(true)
			if p.Len() != 2 || !reflect.DeepEqual(p.Clone(), build(false).Clone()) {
				t.Fatal(id, w)
			}
			row := p.Instructions()[1]
			if row.Op != ir.OpIntrinsic || row.Imm != uint64(id) || row.Bits != w || !reflect.DeepEqual(row.Args, []int{0}) {
				t.Fatal(row)
			}
			for _, args := range [][]ir.Type{nil, {ir.Scalar(16)}, {ir.Vec(2, 32)}, {ir.Scalar(w), ir.Scalar(w)}} {
				if _, ok := id.Result(args...); ok {
					t.Fatal(id, args)
				}
			}
			bad := p.Clone()
			bad.Result = 0
			bad.Instructions[1].Imm |= 1 << 63
			if bad.Validate() == nil {
				t.Fatal("accepted invalid dead ID")
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				err = compile.ProgramSegments(p.Clone(), func(s *ir.Segment) error {
					s.Step.Result = 0
					s.Code[1].Args = nil
					return checkedStream(target, compile.Func{}, []ir.Segment{*s}, true)
				})
				if !errors.Is(err, compile.ErrInvalidFunction) {
					t.Fatalf("invalid dead operands: %v", err)
				}
			}
		}
	}
}

func TestMathIntrinsicSegments(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		f := compile.Func{CheckSegments: true}
		build := func(b *n.Builder) {
			x := b.ParamBits(64)
			b.Enter()
			a := b.FLog10(x)
			b.Leave(a)
			l := b.NewLabel()
			b.Jump(l)
			b.Bind(l)
			b.Return(b.FAdd(b.FLog10(a), b.FSin(x)))
		}
		b := n.NewBuilder()
		build(b)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		want := p.Clone()
		sealed, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		b = n.NewBuilderFor(target, f)
		build(b)
		bound, err := b.Lower()
		if err != nil {
			t.Fatal(err)
		}
		a, err := sealed.Listing()
		if err != nil {
			t.Fatal(err)
		}
		c, err := bound.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if tier == compile.TierOptimized {
			expected, err := sealed.RegisterScopes()
			if err != nil {
				t.Fatal(err)
			}
			actual, err := bound.RegisterScopes()
			if err != nil || !reflect.DeepEqual(expected, actual) {
				t.Fatalf("RegisterScopes: %v %v, want %v", actual, err, expected)
			}
		}
		if a != c || !reflect.DeepEqual(want, p.Clone()) {
			t.Fatal("sealed/stream mismatch or mutated source", tier)
		}
	}
}

func TestMathIntrinsicSSAFallback(t *testing.T) {
	compile.WithSSAPipeline(t)
	TestMathIntrinsicSegments(t)
}

func TestMathIntrinsicBindings(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		f := compile.Func{Constants: map[string]uint64{ir.MathPi4Symbol: 0x120000}, CheckSegments: true}
		b := n.NewBuilder()
		b.Return(b.FCos(b.ParamBits(64)))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		a, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		b = n.NewBuilderFor(target, f)
		b.Return(b.FCos(b.ParamBits(64)))
		v, err := b.Lower()
		if err != nil {
			t.Fatal(err)
		}
		c, err := v.Listing()
		if err != nil || a != c {
			t.Fatalf("bound listing mismatch: %v", err)
		}
	}
}

// A Unit may first request its listing or template after another Stream has
// reused the storage that held its expansion.
func TestMathIntrinsicStorage(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		// The template targets arm64 even when the test runs on another host.
		f := compile.Func{CheckSegments: true, Context: compile.ContextExternal,
			Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}
		build := func(id intrinsic.ID) (*compile.Unit, error) {
			b := n.NewBuilderFor(target, f)
			x := b.ParamBits(64)
			b.Return(b.Intrinsic(id, x))
			return b.Lower()
		}
		reference, err := build(intrinsic.FTanh)
		if err != nil {
			t.Fatal(err)
		}
		want, err := reference.Listing()
		if err != nil {
			t.Fatal(err)
		}
		var group sync.WaitGroup
		for range 4 {
			group.Add(1)
			go func() {
				defer group.Done()
				for range 8 {
					u, err := build(intrinsic.FTanh)
					if err != nil {
						t.Error(err)
						return
					}
					if _, err = build(intrinsic.FExp); err != nil {
						t.Error(err)
						return
					}
					got, err := u.Listing()
					if err != nil || got != want {
						t.Errorf("lost math expansion in tier %v: %v", tier, err)
						return
					}
					if _, err = u.Template(); err != nil {
						t.Error(err)
						return
					}
				}
			}()
		}
		group.Wait()
	}
}

func TestMathStreamFallback(t *testing.T) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: compile.TierOptimized, Vectors: compile.VectorsRequire("pclmulqdq")})
	if err != nil {
		t.Fatal(err)
	}
	for _, split := range []bool{false, true} {
		p := finished(t, func(b *n.Builder) {
			addr := b.ParamNative()
			x := b.ParamBits(64)
			b.Enter()
			y := b.FExp(x)
			b.Leave(y)
			if split {
				next := b.NewLabel()
				b.Jump(next)
				b.Bind(next)
			}
			a := b.VLoad(ir.Vec(2, 64), addr)
			b.Return(b.Xor(y, b.ExtractLane(b.CarrylessMul(a, a, 0, 1), 0)))
		})
		f := compile.Func{CheckSegments: true}
		whole, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		streamed, err := streamUnit(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		a, err := whole.Listing()
		if err != nil {
			t.Fatal(err)
		}
		c, err := streamed.Listing()
		if err != nil {
			t.Fatal(err)
		}
		if a != c || !reflect.DeepEqual(whole.Report().VectorOperations(), streamed.Report().VectorOperations()) {
			t.Fatal("mixed math and SIMD lowering differs", split)
		}
	}
}

func TestScalarArithmeticIntrinsics(t *testing.T) {
	for _, w := range []uint8{32, 64} {
		for id := intrinsic.FSin; id <= intrinsic.FProductError; id++ {
			arity := 1
			switch id {
			case intrinsic.FAtan2, intrinsic.FPow, intrinsic.FHypot, intrinsic.FAdd, intrinsic.FSub, intrinsic.FMul, intrinsic.FDiv, intrinsic.FMin, intrinsic.FMax:
				arity = 2
			case intrinsic.FProductError:
				arity = 3
			}
			types := []ir.Type{ir.Scalar(w), ir.Scalar(w), ir.Scalar(w)}
			result, ok := id.Result(types[:arity]...)
			if id == intrinsic.FProductError && w == 32 {
				if ok {
					t.Fatal("binary32 residual accepted")
				}
				continue
			}
			if !ok || result != types[0] {
				t.Fatal(id, w)
			}
			if _, ok := id.Result(types[:arity-1]...); ok {
				t.Fatal("missing argument", id)
			}
			if arity > 1 {
				types[1] = ir.Scalar(96 - w)
				if _, ok := id.Result(types[:arity]...); ok {
					t.Fatal("mixed widths", id)
				}
			}
			b := n.NewBuilder()
			args := make([]n.Value, arity)
			for k := range args {
				args[k] = b.ParamBits(w)
			}
			b.Return(b.Intrinsic(id, args...))
			p, err := b.Finish()
			if err != nil {
				t.Fatal(id, w, err)
			}
			row := p.Instructions()[arity]
			if p.Len() != arity+1 || row.Op != ir.OpIntrinsic || row.Imm != uint64(id) {
				t.Fatal(id, row)
			}
			for k, x := range row.Args {
				if k != x {
					t.Fatal("argument order", id)
				}
			}
		}
	}
}

func TestScalarPrimitiveLowering(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "amd64", Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for id, op := range map[intrinsic.ID]ir.Opcode{
			intrinsic.FAdd: ir.OpFAdd, intrinsic.FSub: ir.OpFSub, intrinsic.FMul: ir.OpFMul, intrinsic.FDiv: ir.OpFDiv, intrinsic.FMin: ir.OpFMin, intrinsic.FMax: ir.OpFMax, intrinsic.FSqrt: ir.OpFSqrt, intrinsic.FProductError: ir.OpFProductError,
		} {
			p := productErrorProgram()
			r := &p.Instructions[3]
			r.Op = op
			if op != ir.OpFProductError {
				r.C = 0
			}
			if op == ir.OpFSqrt {
				r.B = 0
			}
			u, err := compile.Lower(target, p, compile.Func{})
			if err != nil {
				t.Fatal(id, err)
			}
			want, err := u.Listing()
			if err != nil {
				t.Fatal(id, err)
			}
			*r = ir.Instruction{Op: ir.OpIntrinsic, Type: ir.Scalar(64), Bits: 64, Imm: uint64(id), Args: r.Inputs()}
			sealed, err := ir.SealOwned(p)
			if err != nil {
				t.Fatal(id, err)
			}
			got, err := streamUnit(target, sealed, compile.Func{CheckSegments: true})
			if err != nil {
				t.Fatal(id, err)
			}
			text, err := got.Listing()
			if err != nil || text != want {
				t.Fatalf("%v %v: %v\n%s\n%s", id, tier, err, text, want)
			}
		}
	}
}
