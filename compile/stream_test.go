package compile_test

import (
	"bytes"
	"errors"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irconform"
	"github.com/nyanjit/nyanjit/instrument/workload"
	"github.com/nyanjit/nyanjit/ir"
)

func sealedView(p *ir.SealedProgram) *ir.Program {
	return &ir.Program{
		ParameterTypes: p.ParameterTypes(), Variables: p.Variables(), Instructions: p.Instructions(),
		ScopeExits: p.ScopeExits(), Control: p.Control(), Result: p.Result(),
		ResultParts: p.ResultParts(), StackAreas: p.StackAreas(),
	}
}

// streamUnit lowers p through a Stream fed with p's segments.
func streamUnit(t compile.Target, p *ir.SealedProgram, f compile.Func) (*compile.Unit, error) {
	s, err := compile.NewStream(t, f)
	if err != nil {
		return nil, err
	}
	if err := compile.ProgramSegments(sealedView(p), s.Segment); err != nil {
		return nil, err
	}
	return s.Unit()
}

type streamCase struct {
	name    string
	program *ir.SealedProgram
	f       compile.Func
}

func streamCorpus(t *testing.T) []streamCase {
	var cases []streamCase
	for _, w := range workload.All() {
		f := compile.Func{ABI: abi.C}
		if w.Foreign {
			f = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
		}
		size := w.Size
		if testing.Short() && w.ScalingSize != 0 {
			size = w.ScalingSize
		}
		cases = append(cases, streamCase{"workload/" + w.Name, w.Build(size), f})
	}
	for _, c := range irconform.Cases() {
		p, err := c.Build()
		if err != nil {
			continue
		}
		cases = append(cases, streamCase{c.Name, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}})
	}
	return cases
}

// TestStreamOptimizedMatchesLower checks that a TierOptimized Stream fed
// with a program's segments lowers it exactly as Lower does.
func TestStreamOptimizedMatchesLower(t *testing.T) {
	t.Run("late vector", func(t *testing.T) {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Vectors: compile.VectorsOff()})
		if err != nil {
			t.Fatal(err)
		}
		p := finished(t, func(b *nyanjit.Builder) {
			ptr := b.ParamNative()
			x := b.Param()
			for i := range 300 {
				x = b.Add(x, b.Const(uint64(i)))
			}
			next, alias := b.NewLabel(), b.NewLabel()
			b.Jump(next)
			b.Bind(next)
			b.Bind(alias)
			v := b.VLoad(ir.Vec(4, 32), ptr)
			b.VStore(ptr, b.Xor(b.RotateRight(v, 7), b.Add(v, v)))
			b.Return(x)
		})
		f := compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}}
		want, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		s, err := compile.NewStream(target, f)
		if err != nil {
			t.Fatal(err)
		}
		segments := 0
		if err := compile.ProgramSegments(sealedView(p), func(seg *ir.Segment) error {
			segments++
			owned := copySegment(seg)
			err := s.Segment(&owned)
			clear(owned.Code)
			clear(owned.Labels)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if segments < 2 {
			t.Fatal("missing late segment")
		}
		got, err := s.Unit()
		if err != nil {
			t.Fatal(err)
		}
		a, ae := got.Listing()
		b, be := want.Listing()
		if ae != nil || be != nil || a != b {
			t.Fatalf("late fallback listing differs: %v, %v", ae, be)
		}
		gs, ge := got.RegisterScopes()
		ws, we := want.RegisterScopes()
		if ge != nil || we != nil || !reflect.DeepEqual(gs, ws) {
			t.Fatalf("late fallback scopes differ: %v, %v", ge, we)
		}
	})
	cases := streamCorpus(t)
	for _, arch := range []string{"arm64", "amd64", "386"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		same, failed, hostTied := 0, 0, 0
		for _, c := range cases {
			want, werr := compile.Lower(target, c.program, c.f)
			if host := c.program.HostPointerBits(); host != 0 && (arch == "386") != (host == 32) {
				// Lower refuses a program bound to another host's pointer
				// width. Segments do not carry the width: a bound Builder
				// refuses such views instead, so the Stream is not asked.
				if !errors.Is(werr, compile.ErrInvalidFunction) {
					t.Errorf("%s/%s: a %d-bit host-tied program lowered: %v", arch, c.name, host, werr)
				}
				hostTied++
				continue
			}
			got, gerr := streamUnit(target, c.program, c.f)
			if (werr == nil) != (gerr == nil) {
				t.Errorf("%s/%s: Lower error %v, Stream error %v", arch, c.name, werr, gerr)
				continue
			}
			if werr != nil {
				if !errors.Is(gerr, werr) && werr.Error() != gerr.Error() {
					t.Errorf("%s/%s: Lower error %v, Stream error %v", arch, c.name, werr, gerr)
				}
				failed++
				continue
			}
			wl, werr := want.Listing()
			gl, gerr := got.Listing()
			if wl != gl || (werr == nil) != (gerr == nil) {
				t.Errorf("%s/%s: listings differ (errors %v, %v)", arch, c.name, werr, gerr)
				continue
			}
			if !reflect.DeepEqual(want.Report().Snapshot(), got.Report().Snapshot()) {
				t.Errorf("%s/%s: reports differ", arch, c.name)
				continue
			}
			if arch == runtime.GOARCH {
				wt, werr := want.Template()
				gt, gerr := got.Template()
				if werr == nil && gerr == nil {
					wb, _ := wt.Bytes(nil)
					gb, _ := gt.Bytes(nil)
					if !bytes.Equal(wb, gb) {
						t.Errorf("%s/%s: template bytes differ", arch, c.name)
						continue
					}
				} else if !errors.Is(gerr, werr) && (werr == nil) != (gerr == nil) {
					t.Errorf("%s/%s: template errors %v, %v", arch, c.name, werr, gerr)
					continue
				}
			}
			same++
		}
		t.Logf("%s: %d of %d programs identical, %d rejected identically, %d host-tied refused by Lower", arch, same, len(cases), failed, hostTied)
	}
}

// TestStreamOptimizedValidatesAsLower checks that a TierOptimized Stream
// rejects a function whose program fails validation, as Lower's callers
// see from ir.Seal, also where the baseline engine alone would lower it: an
// operand in a field the operation does not use, and a return of a value
// that is not defined.
func TestStreamOptimizedValidatesAsLower(t *testing.T) {
	var segs []ir.Segment
	if err := compile.ProgramSegments(sealedView(workload.Chain(4)), func(s *ir.Segment) error {
		c := *s
		c.Code = slices.Clone(s.Code)
		segs = append(segs, c)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Code[0].Op != ir.OpParam {
		t.Fatalf("Chain(4) gives %d segments, want one starting with OpParam", len(segs))
	}
	mutations := []struct {
		name   string
		mutate func(*ir.Segment)
	}{
		{"operand on OpParam", func(s *ir.Segment) { s.Code[0].A = 1 }},
		{"undefined result", func(s *ir.Segment) { s.Step.Result = len(s.Code) + 2 }},
	}
	for _, arch := range []string{"arm64", "amd64", "386"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mutations {
			seg := segs[0]
			seg.Code = slices.Clone(seg.Code)
			m.mutate(&seg)
			s, err := compile.NewStream(target, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			err = s.Segment(&seg)
			if err == nil {
				_, err = s.Unit()
			}
			var ve *ir.ValidationError
			if !errors.Is(err, compile.ErrInvalidFunction) || !errors.As(err, &ve) {
				t.Errorf("%s %s: the Stream returned %v, want a validation error", arch, m.name, err)
			}
		}
	}
}

// TestStreamOptimizedRegisterScopesBindConstants checks that a TierOptimized
// Stream's unit, which keeps its recording unsealed, reports the register
// scopes Lower's does with Func.Constants bound, and none for a binding
// Lower rejects.
func TestStreamOptimizedRegisterScopesBindConstants(t *testing.T) {
	p := finished(t, func(b *nyanjit.Builder) {
		x := b.ParamNative()
		b.Enter()
		v := b.Var(b.Add(x, b.Symbol("k")))
		loop, done := b.NewLabel(), b.NewLabel()
		b.Jump(loop)
		b.Bind(loop)
		b.Branch(b.IsZero(b.Get(v)), done)
		b.Set(v, b.Sub(b.Get(v), b.Symbol("k")))
		b.Jump(loop)
		b.Bind(done)
		r := b.Get(v)
		b.Leave(r)
		b.Return(r)
	})
	for _, arch := range []string{"arm64", "amd64", "386"} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch})
		if err != nil {
			t.Fatal(err)
		}
		f := compile.Func{ABI: abi.C, Constants: map[string]uint64{"k": 3}}
		want, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := streamUnit(target, p, f)
		if err != nil {
			t.Fatal(err)
		}
		ws, werr := want.RegisterScopes()
		var group sync.WaitGroup
		for range 4 {
			group.Go(func() {
				gs, gerr := got.RegisterScopes()
				if werr != nil || gerr != nil || !reflect.DeepEqual(ws, gs) {
					t.Errorf("%s: RegisterScopes %v (%v), want %v (%v)", arch, gs, gerr, ws, werr)
				}
				got.Report().Snapshot()
				_, _ = got.Listing()
				_, _ = got.Template()
			})
		}
		group.Wait()
	}
}
