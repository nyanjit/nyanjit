package compile_test

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// hintArchitectures are the targets, with how a listing spells each hint
// (the whole instruction) and a plain store.
var hintArchitectures = []struct {
	arch       string
	spin, nop  string
	storeMatch *regexp.Regexp
}{
	{"arm64", "isb", "nop", regexp.MustCompile(`^str X\d+, \[X\d+`)},
	{"amd64", "pause", "nop", regexp.MustCompile(`^mov qword ptr \[R[A-Z0-9]+`)},
	{"386", "pause", "nop", regexp.MustCompile(`^mov dword ptr \[E(AX|BX|CX|DX|SI|DI) `)},
	{"riscv64", "pause", "nop", regexp.MustCompile(`^sd x\d+, \d+\(x\d+\)`)},
	{"loong64", "ibar 0", "nop", regexp.MustCompile(`^st\.d r\d+, \d+\(r\d+\)`)},
	{"ppc64le", "or r27, r27, r27", "nop", regexp.MustCompile(`^std r\d+, \d+\(r\d+\)`)},
}

// hintModes are the lowering routes: the two tiers, and the SSA pipeline.
var hintModes = []struct {
	name string
	tier compile.Tier
	ssa  bool
}{
	{"baseline", compile.TierBaseline, false},
	{"optimized", compile.TierOptimized, false},
	{"ssa", compile.TierOptimized, true},
}

// hintLine is one listed instruction: its offset (-1 when the listing
// has none, as on 386) and its text.
type hintLine struct {
	pc   int
	text string
}

var listingOffset = regexp.MustCompile(`^\s*([0-9a-f]{4,}):?\s+(.*)$`)

func hintLines(listing string) []hintLine {
	var out []hintLine
	for _, line := range strings.Split(listing, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := listingOffset.FindStringSubmatch(line); m != nil {
			pc, _ := strconv.ParseInt(m[1], 16, 64)
			out = append(out, hintLine{int(pc), strings.TrimSpace(m[2])})
			continue
		}
		out = append(out, hintLine{-1, strings.TrimSpace(line)})
	}
	return out
}

// lowerHintProgram lowers p for arch by mode and returns the unit.
func lowerHintProgram(t *testing.T, arch string, tier compile.Tier, ssa bool, p *ir.SealedProgram, f compile.Func) *compile.Unit {
	t.Helper()
	if ssa {
		defer compile.ForceSSA()()
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		t.Fatalf("%s: %v", arch, err)
	}
	if ssa != (compile.UnitPipeline(u) == "ssa") {
		t.Fatalf("%s: lowered by the %s pipeline", arch, compile.UnitPipeline(u))
	}
	return u
}

// hintStores stores x, hints when kind is nonzero, then stores x+1 at the
// next word and returns x.
func hintStores(t *testing.T, kind ir.HintKind) *ir.SealedProgram {
	t.Helper()
	b := nyanjit.NewBuilder()
	p, x := b.ParamNative(), b.Param()
	b.Store64(p, x)
	if kind != 0 {
		b.Hint(kind)
	}
	b.Store64(b.Add(p, b.ConstNative(8)), b.Add(x, b.Const(1)))
	b.Return(x)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// hintSpin is a spin loop: each poll hints, then reads the flag
// atomically, and counts until it is nonzero.
func hintSpin(b *nyanjit.Builder, kind ir.HintKind) {
	flag := b.ParamNative()
	count := b.Var(b.Const(0))
	top, done := b.NewLabel(), b.NewLabel()
	b.Jump(top)
	b.Bind(top)
	b.Hint(kind)
	polled := b.AtomicLoad(flag, 32)
	b.Branch(b.IsZero(polled).Not(), done)
	b.Set(count, b.Add(b.Get(count), b.Const(1)))
	b.Jump(top)
	b.Bind(done)
	b.Return(b.Get(count))
}

func hintSpinProgram(t *testing.T, kind ir.HintKind) *ir.SealedProgram {
	t.Helper()
	b := nyanjit.NewBuilder()
	hintSpin(b, kind)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return program
}

// TestHintBetweenStores lowers store, hint, store on every target, tier
// and the SSA pipeline: the hint is listed once, between the two stores,
// and removing it from the listing leaves the listing of the program
// without it (no register, frame or flag work moves).
func TestHintBetweenStores(t *testing.T) {
	plain := hintStores(t, 0)
	for _, a := range hintArchitectures {
		for _, m := range hintModes {
			want := lowerHintProgram(t, a.arch, m.tier, m.ssa, plain, compile.Func{ABI: abi.C})
			wantListing, err := want.Listing()
			if err != nil {
				t.Fatal(err)
			}
			for _, kind := range []ir.HintKind{ir.HintSpinPause, ir.HintNop} {
				spelling := a.spin
				if kind == ir.HintNop {
					spelling = a.nop
				}
				u := lowerHintProgram(t, a.arch, m.tier, m.ssa, hintStores(t, kind), compile.Func{ABI: abi.C})
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				where := a.arch + "/" + m.name + "/" + strconv.Itoa(int(kind))
				lines := hintLines(listing)
				hint, stores := -1, []int{}
				var rest []string
				for i, l := range lines {
					switch {
					case l.text == spelling:
						if hint >= 0 {
							t.Errorf("%s: the hint is listed twice:\n%s", where, listing)
						}
						hint = i
						continue
					case a.storeMatch.MatchString(l.text):
						stores = append(stores, i)
					}
					rest = append(rest, l.text)
				}
				if hint < 0 || len(stores) < 2 || stores[0] > hint || stores[len(stores)-1] < hint {
					t.Errorf("%s: want one %q between the stores:\n%s", where, spelling, listing)
				}
				var without []string
				for _, l := range hintLines(wantListing) {
					without = append(without, l.text)
				}
				if strings.Join(rest, "\n") != strings.Join(without, "\n") {
					t.Errorf("%s: without the hint the code differs:\n%s\nwant\n%s", where, listing, wantListing)
				}
				r, w := u.Report(), want.Report()
				if r.MayReadMemory() != w.MayReadMemory() || r.MayWriteMemory() != w.MayWriteMemory() || r.FlagsClobbered() != w.FlagsClobbered() ||
					r.HasFunctionCalls() || r.StackBytes() != w.StackBytes() || strings.Join(r.ClobberedRegisters(), ",") != strings.Join(w.ClobberedRegisters(), ",") {
					t.Errorf("%s: the hint changes the Report", where)
				}
			}
		}
	}
}

// TestHintSpinLoop lowers a spin loop on every target, tier and the SSA
// pipeline: the hint is listed once, inside the loop (at or after the
// back edge's target and before the back edge), so that it runs once per
// poll; it is neither hoisted nor dropped.
func TestHintSpinLoop(t *testing.T) {
	backEdge := regexp.MustCompile(`^(b|jmp|jal x0,) 0x([0-9a-f]+)$`)
	for _, a := range hintArchitectures {
		for _, m := range hintModes {
			for _, kind := range []ir.HintKind{ir.HintSpinPause, ir.HintNop} {
				spelling := a.spin
				if kind == ir.HintNop {
					spelling = a.nop
				}
				u := lowerHintProgram(t, a.arch, m.tier, m.ssa, hintSpinProgram(t, kind), compile.Func{ABI: abi.C})
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				where := a.arch + "/" + m.name + "/" + strconv.Itoa(int(kind))
				lines := hintLines(listing)
				hint, back := -1, -1
				for i, l := range lines {
					if l.text == spelling {
						if hint >= 0 {
							t.Errorf("%s: the hint is listed twice:\n%s", where, listing)
						}
						hint = i
					}
					if backEdge.MatchString(l.text) {
						back = i
					}
				}
				if hint < 0 {
					t.Fatalf("%s: no %q in\n%s", where, spelling, listing)
				}
				if lines[hint].pc < 0 {
					continue // 386 listings have no offsets
				}
				if back < 0 {
					t.Fatalf("%s: no back edge in\n%s", where, listing)
				}
				head, _ := strconv.ParseInt(backEdge.FindStringSubmatch(lines[back].text)[2], 16, 64)
				if int(head) > lines[hint].pc || back < hint {
					t.Errorf("%s: the hint at %#x is outside the loop %#x..%#x:\n%s", where, lines[hint].pc, head, lines[back].pc, listing)
				}
			}
		}
	}
}

// TestHintContexts lowers a hint in every context, hardened and not, in a
// leaf without a frame: it stays one instruction and adds no frame.
func TestHintContexts(t *testing.T) {
	program := hintStores(t, ir.HintSpinPause)
	plain := hintStores(t, 0)
	lowered, refused := 0, 0
	defer func() { t.Logf("%d lowered, %d refused with and without the hint", lowered, refused) }()
	for _, a := range hintArchitectures {
		for _, m := range hintModes {
			for _, context := range []compile.Context{compile.ContextNative, compile.ContextExternal, compile.ContextForeign, compile.ContextGoManaged} {
				for _, harden := range []bool{false, true} {
					f := compile.Func{ABI: abi.C, Context: context, Harden: harden,
						Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
					if context == compile.ContextGoManaged {
						f.ABI, f.AssumePointerFree = abi.Go, true
					}
					where := a.arch + "/" + m.name + "/" + strconv.Itoa(int(context))
					if harden {
						where += "/harden"
					}
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: a.arch, Tier: m.tier})
					if err != nil {
						t.Fatal(err)
					}
					lower := func(p *ir.SealedProgram) (*compile.Unit, error) {
						if m.ssa {
							defer compile.ForceSSA()()
						}
						return compile.Lower(target, p, f)
					}
					want, wantErr := lower(plain)
					u, err := lower(program)
					if wantErr != nil {
						// The context or hardening is refused without the
						// hint too: the hint must not change why.
						if err == nil || err.Error() != wantErr.Error() {
							t.Errorf("%s: %v, without the hint %v", where, err, wantErr)
						}
						refused++
						continue
					}
					if err != nil {
						t.Errorf("%s: %v", where, err)
						continue
					}
					lowered++
					listing, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					if strings.Count(listing, a.spin) != 1 {
						t.Errorf("%s: want one %q in\n%s", where, a.spin, listing)
					}
					if u.Report().StackBytes() != want.Report().StackBytes() {
						t.Errorf("%s: the hint changes the frame: %d bytes, %d without", where, u.Report().StackBytes(), want.Report().StackBytes())
					}
				}
			}
		}
	}
}

// TestHintValidation rejects a hint with an undefined kind, a width, a
// type or operands, and accepts the defined kinds.
func TestHintValidation(t *testing.T) {
	seal := func(hint ir.Instruction) error {
		_, err := ir.Seal(&ir.Program{Result: 0, Instructions: []ir.Instruction{
			{Op: ir.OpParam},
			hint,
		}})
		return err
	}
	for _, kind := range []ir.HintKind{ir.HintSpinPause, ir.HintNop} {
		if err := seal(ir.Instruction{Op: ir.OpHint, Imm: uint64(kind)}); err != nil {
			t.Errorf("kind %d: %v", kind, err)
		}
	}
	for _, ins := range []ir.Instruction{
		{Op: ir.OpHint},
		{Op: ir.OpHint, Imm: 3},
		{Op: ir.OpHint, Imm: 255},
		{Op: ir.OpHint, Imm: 0x101},
		{Op: ir.OpHint, Imm: 1, Bits: 64},
		{Op: ir.OpHint, Imm: 1, Type: ir.Type{Kind: ir.ScalarKind, Lanes: 1, LaneBits: 64}},
		{Op: ir.OpHint, Imm: 1, Type: ir.Vec(2, 64)},
		{Op: ir.OpHint, Imm: 1, A: 1},
		{Op: ir.OpHint, Imm: 1, B: 1},
		{Op: ir.OpHint, Imm: 1, Args: []int{0}},
		{Op: ir.OpHint, Imm: 1, ByteOrder: ir.ByteOrderBigEndian},
	} {
		if err := seal(ins); !errors.Is(err, ir.ErrInvalidProgram) {
			t.Errorf("%+v: got %v", ins, err)
		}
	}
	// A hint defines no value.
	_, err := ir.Seal(&ir.Program{Result: 1, Instructions: []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpHint, Imm: 1},
	}})
	if !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("a hint as the result: %v", err)
	}
	_, err = ir.Seal(&ir.Program{Result: 2, Instructions: []ir.Instruction{
		{Op: ir.OpParam},
		{Op: ir.OpHint, Imm: 1},
		{Op: ir.OpAdd, A: 0, B: 1},
	}})
	if !errors.Is(err, ir.ErrInvalidProgram) {
		t.Errorf("a hint as an operand: %v", err)
	}
}

// TestHintBuilderErrors rejects an undefined kind, a nil Builder and a
// closed block.
func TestHintBuilderErrors(t *testing.T) {
	b := builder.NewBuilder()
	for _, kind := range []ir.HintKind{0, 3, 255} {
		if err := b.Hint(kind); !errors.Is(err, builder.ErrInvalidFunction) {
			t.Errorf("kind %d: %v", kind, err)
		}
	}
	var nilBuilder *builder.Builder
	if err := nilBuilder.Hint(ir.HintNop); !errors.Is(err, builder.ErrInvalidFunction) {
		t.Errorf("nil Builder: %v", err)
	}
	x, err := b.Param()
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Hint(ir.HintSpinPause); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(x); err != nil {
		t.Fatal(err)
	}
	if err := b.Hint(ir.HintNop); !errors.Is(err, builder.ErrInvalidFunction) {
		t.Errorf("after Return: %v", err)
	}
	root := nyanjit.NewBuilder()
	root.Hint(ir.HintKind(7))
	root.Return(root.Const(0))
	if _, err := root.Finish(); !errors.Is(err, compile.ErrInvalidFunction) {
		t.Errorf("root Builder, kind 7: %v", err)
	}
}

// TestHintStreamCheck feeds a Stream with Func.CheckSegments a hint, then
// the same hint with each invalid field: the checker agrees with sealing.
func TestHintStreamCheck(t *testing.T) {
	b := nyanjit.NewBuilder()
	hintSpin(b, ir.HintSpinPause)
	program, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	var segs []ir.Segment
	if err := compile.ProgramSegments(sealedView(program), func(s *ir.Segment) error {
		segs = append(segs, copySegment(s))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mutations := []func(*ir.Instruction){
		func(i *ir.Instruction) {},
		func(i *ir.Instruction) { i.Imm = uint64(ir.HintNop) },
		func(i *ir.Instruction) { i.Imm = 0 },
		func(i *ir.Instruction) { i.Imm = 3 },
		func(i *ir.Instruction) { i.Imm = 0x101 },
		func(i *ir.Instruction) { i.Bits = 64 },
		func(i *ir.Instruction) { i.Type = ir.Type{Kind: ir.ScalarKind, Lanes: 1, LaneBits: 64} },
		func(i *ir.Instruction) { i.A = 1 },
	}
	for _, config := range []struct {
		arch string
		tier compile.Tier
	}{{"arm64", compile.TierBaseline}, {"386", compile.TierBaseline}, {"amd64", compile.TierOptimized}} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: config.arch, Tier: config.tier})
		if err != nil {
			t.Fatal(err)
		}
		for k, mutate := range mutations {
			mut := copySegments(segs)
			found := 0
			for s := range mut {
				for i := range mut[s].Code {
					if mut[s].Code[i].Op == ir.OpHint {
						mutate(&mut[s].Code[i])
						found++
					}
				}
			}
			if found != 1 {
				t.Fatalf("%d hints in the segments", found)
			}
			if err := checkAgainstSeal(target, compile.Func{ABI: abi.C}, mut); err != nil {
				t.Errorf("%s mutation %d: %v", config.arch, k, err)
			}
			got := checkedStream(target, compile.Func{ABI: abi.C}, mut, true)
			if valid := k < 2; valid != (got == nil) {
				t.Errorf("%s mutation %d: %v", config.arch, k, got)
			}
		}
	}
}

// TestHintAsyncSafe lowers the async-safe spin loop with and without a
// hint per poll on every target, at both tiers and through the SSA
// pipeline: the hint is an ordinary safe PC, so the marked ranges cover
// exactly the hint's bytes more, and its PC where the listing has offsets.
func TestHintAsyncSafe(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	covered := func(ranges []goregister.PCRange) (n int) {
		for _, r := range ranges {
			n += r.End - r.Start
		}
		return n
	}
	for _, a := range hintArchitectures {
		size := 4
		if a.arch == "amd64" || a.arch == "386" {
			size = 2
		}
		for _, m := range hintModes {
			spec := compile.TargetSpec{Architecture: a.arch, Tier: m.tier}
			restore := func() {}
			if m.ssa {
				restore = compile.ForceSSA()
			}
			plain := asyncUnit(t, spec, asyncManaged(abi.Go), "tight", true, true)
			hinted := asyncUnit(t, spec, asyncManaged(abi.Go), "hint", true, true)
			restore()
			where := a.arch + "/" + m.name
			want, _, err := compile.AsyncSafeRanges(plain)
			if err != nil {
				t.Fatalf("%s: %v", where, err)
			}
			got, code, err := compile.AsyncSafeRanges(hinted)
			if err != nil {
				t.Fatalf("%s: %v", where, err)
			}
			if code == nil {
				continue
			}
			listing := asyncListing(t, hinted)
			if covered(got) != covered(want)+size {
				t.Errorf("%s: %d safe bytes with the hint, %d without:\n%s\n%v", where, covered(got), covered(want), listing, got)
			}
			for _, l := range hintLines(listing) {
				if l.text != a.spin || l.pc < 0 {
					continue
				}
				in := false
				for _, r := range got {
					in = in || l.pc >= r.Start && l.pc < r.End
				}
				if !in {
					t.Errorf("%s: the hint at %#x is not async-safe: %v\n%s", where, l.pc, got, listing)
				}
			}
		}
	}
}

// TestAtomicLoopAsyncSafe checks that a marked spin-wait on an atomic load
// has async-safe PCs inside the loop on every target: riscv64's fences
// (MISC-MEM) name no X31 and must not make the whole loop unsafe.
func TestAtomicLoopAsyncSafe(t *testing.T) {
	if !compile.AsyncPreemption() {
		t.Skip("async-safe scopes are ignored by this Go release")
	}
	for _, a := range hintArchitectures {
		for _, m := range hintModes {
			spec := compile.TargetSpec{Architecture: a.arch, Tier: m.tier}
			restore := func() {}
			if m.ssa {
				restore = compile.ForceSSA()
			}
			u := asyncUnit(t, spec, asyncManaged(abi.Go), "atomic", true, true)
			restore()
			where := a.arch + "/" + m.name
			got, code, err := compile.AsyncSafeRanges(u)
			if err != nil {
				t.Fatalf("%s: %v", where, err)
			}
			if code == nil {
				continue
			}
			listing := asyncListing(t, u)
			// A listing without offsets (386) cannot place the hint: then
			// the loop must at least have a safe range.
			in, placed := false, false
			for _, l := range hintLines(listing) {
				if l.text != a.spin || l.pc < 0 {
					continue
				}
				placed = true
				for _, r := range got {
					in = in || l.pc >= r.Start && l.pc < r.End
				}
			}
			if !placed {
				in = len(got) > 0
			}
			if !in {
				t.Errorf("%s: the atomic spin loop has no async-safe hint PC: %v\n%s", where, got, listing)
			}
		}
	}
}
