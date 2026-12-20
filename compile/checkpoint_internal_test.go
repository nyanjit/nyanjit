package compile

import (
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

var checkpointForeign = Func{ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}

// checkpointLoop builds a call-free loop over Vars that reads FP constants,
// which the engine pins to registers, with a Checkpoint before it when
// checkpoint is set.
func checkpointLoop(t *testing.T, arch string, checkpoint bool) *ir.SealedProgram {
	t.Helper()
	must := func(v builder.Value, err error) builder.Value {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// A checkpoint's operands are native, which every target resolves to
	// its pointer width.
	bits := ir.NativeWidth
	b := builder.NewBuilder()
	record := must(b.ParamNative())
	n := must(b.ParamNative())
	if checkpoint {
		key := must(b.CastNative(must(b.Load64(record))))
		must(b.Checkpoint(record, key))
	}
	vs := make([]builder.Var, 6)
	for k := range vs {
		v, err := b.Var(must(b.Add(n, must(b.ConstBits(bits, uint64(k))))))
		if err != nil {
			t.Fatal(err)
		}
		vs[k] = v
	}
	f, err := b.Var(must(b.FFromUnsigned(must(b.CastUnsigned(n, 64)), 64)))
	if err != nil {
		t.Fatal(err)
	}
	i, err := b.Var(n)
	if err != nil {
		t.Fatal(err)
	}
	head, done := b.NewLabel(), b.NewLabel()
	b.Bind(head)
	z, err := b.CompareImmediate(must(b.Get(i)), ir.BranchEqual, 0)
	if err != nil {
		t.Fatal(err)
	}
	b.Branch(z, done)
	for k, v := range vs {
		b.Set(v, must(b.Add(must(b.Get(v)), must(b.ConstBits(bits, uint64(k+1))))))
	}
	b.Set(f, must(b.FMul(must(b.FAdd(must(b.Get(f)), must(b.ConstBits(64, 0x3ff8000000000000)))), must(b.ConstBits(64, 0x3fe0000000000000)))))
	b.Set(i, must(b.Sub(must(b.Get(i)), must(b.ConstBits(bits, 1)))))
	b.Jump(head)
	b.Bind(done)
	sum := must(b.CastNative(must(b.FToUnsigned(must(b.Get(f)), 64))))
	for _, v := range vs {
		sum = must(b.Add(sum, must(b.Get(v))))
	}
	b.Return(sum)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// checkpointArchitectures are the targets a checkpointLoop lowers for: all
// six from any host, since the Builder emits native checkpoint operands.
func checkpointArchitectures() []string {
	return []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"}
}

// lowerEngine lowers p with the baseline engine at TierBaseline and returns
// the engine, before it is recycled, with the unit.
func lowerEngine(t *testing.T, arch string, p ir.Input) (*baselineEngine, *Unit) {
	t.Helper()
	target, err := NewTarget(TargetSpec{Architecture: arch, Tier: TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	s, err := newBaselineStream(target, checkpointForeign)
	if err != nil {
		t.Fatal(err)
	}
	s.baseline.wholeProgram = true
	var view ir.Program
	if _, err := validatedSourceInto(p, &view); err != nil {
		t.Fatal(err)
	}
	if err := programSegments(&view, s.Segment); err != nil {
		t.Fatal(err)
	}
	u, err := s.baseline.unit()
	if err != nil {
		t.Fatalf("%s: %v", arch, err)
	}
	return s.baseline, u
}

// TestCheckpointPinsNothing checks that a function with a Checkpoint pins no
// Var, loop pin or constant, where the same loop without one pins some.
func TestCheckpointPinsNothing(t *testing.T) {
	t.Run("late entry", checkCheckpointLateEntry)
	for _, arch := range checkpointArchitectures() {
		e, _ := lowerEngine(t, arch, checkpointLoop(t, arch, false))
		if e.alloc.pinned == 0 {
			t.Errorf("%s: the loop without a Checkpoint pins nothing", arch)
		}
		e, _ = lowerEngine(t, arch, checkpointLoop(t, arch, true))
		if a := &e.alloc; a.pinned != 0 || len(a.consts) != 0 || a.vpinned != 0 || a.nswaps != 0 {
			t.Errorf("%s: a checkpointing function pins registers %#x, %d constants, vectors %#x, %d loop pin sets", arch, a.pinned, len(a.consts), a.vpinned, a.nswaps)
		}
	}
}

// checkpointCalleeSaved names every callee-saved register of each target's C
// convention as its listings do.
var checkpointCalleeSaved = map[string][]string{
	"arm64":   {"X19", "X20", "X21", "X22", "X23", "X24", "X25", "X26", "X27", "X28", "X29", "D8", "D9", "D10", "D11", "D12", "D13", "D14", "D15"},
	"amd64":   {"RBX", "RBP", "R12", "R13", "R14", "R15"},
	"386":     {"EBX", "ESI", "EDI", "EBP"},
	"riscv64": {"x8", "x9", "x18", "x19", "x20", "x21", "x22", "x23", "x24", "x25", "x26", "x27", "f8", "f9", "f18", "f19", "f20", "f21", "f22", "f23", "f24", "f25", "f26", "f27"},
	"loong64": {"r22", "r23", "r24", "r25", "r26", "r27", "r28", "r29", "r30", "r31", "f24", "f25", "f26", "f27", "f28", "f29", "f30", "f31"},
	"ppc64le": {"r14", "r15", "r16", "r17", "r18", "r19", "r20", "r21", "r22", "r23", "r24", "r25", "r26", "r27", "r28", "r29", "r30", "r31",
		"f14", "f15", "f16", "f17", "f18", "f19", "f20", "f21", "f22", "f23", "f24", "f25", "f26", "f27", "f28", "f29", "f30", "f31",
		"v20", "v21", "v22", "v23", "v24", "v25", "v26", "v27", "v28", "v29", "v30", "v31"},
}

// checkpointSpecialSaves are the other callee-saved state's saves (in the
// prologue) and restores (in the epilogue) each target's listing shows:
// ppc64le's CR2-CR4 (mfcr, then mtcrf of the three fields) and VRSAVE
// (mfspr r11, 256 and mtspr 256, r11, which the listing shows as bytes).
var checkpointSpecialSaves = map[string][2][]string{
	"ppc64le": {{"mfcr r11", ".byte a6 42 60 7d"}, {"mtcrf 0x38, r11", ".byte a6 43 60 7d"}},
}

// checkpointSequenceStart is the first instruction of each target's
// Checkpoint sequence, which ends the prologue of a function that starts
// with one.
var checkpointSequenceStart = map[string]string{
	"arm64": "adr X16", "amd64": "lea R11", "386": "call $+5", "riscv64": "auipc x28", "loong64": "pcaddi r12", "ppc64le": "bcl 20",
}

// TestCheckpointSavesEveryCalleeSaved checks that the prologue of a function
// with a Checkpoint saves every callee-saved register of the C convention,
// and that its epilogue restores them, though the body writes none.
func TestCheckpointSavesEveryCalleeSaved(t *testing.T) {
	for arch, names := range checkpointCalleeSaved {
		if !slices.Contains(checkpointArchitectures(), arch) {
			continue
		}
		_, u := lowerEngine(t, arch, checkpointLoop(t, arch, true))
		listing, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		start := strings.Index(listing, checkpointSequenceStart[arch])
		if start < 0 {
			t.Fatalf("%s: no Checkpoint sequence in\n%s", arch, listing)
		}
		prologue := listing[:start]
		lines := strings.Split(strings.TrimRight(listing, "\n"), "\n")
		last := len(lines) - 1
		for last > 0 && !strings.Contains(lines[last], map[string]string{"loong64": "jirl r0, r1", "ppc64le": "blr"}[arch]+"") {
			last--
		}
		if marker := map[string]string{"loong64": "jirl r0, r1", "ppc64le": "blr"}[arch]; marker == "" {
			for last = len(lines) - 1; last > 0 && !strings.Contains(lines[last], "ret"); last-- {
			}
		}
		epilogue := strings.Join(lines[max(0, last-2*len(names)-8):last+1], "\n")
		special := checkpointSpecialSaves[arch]
		for _, text := range special[0] {
			if !strings.Contains(prologue, text) {
				t.Errorf("%s: the prologue has no %q:\n%s", arch, text, prologue)
			}
		}
		for _, text := range special[1] {
			if !strings.Contains(epilogue, text) {
				t.Errorf("%s: the epilogue has no %q:\n%s", arch, text, epilogue)
			}
		}
		for _, name := range names {
			word := regexp.MustCompile(`\b` + name + `\b`)
			if !word.MatchString(prologue) {
				t.Errorf("%s: the prologue does not save %s:\n%s", arch, name, prologue)
			}
			if !word.MatchString(epilogue) {
				t.Errorf("%s: the epilogue does not restore %s:\n%s", arch, name, epilogue)
			}
		}
	}
}

// TestCheckpointContexts checks the context rule: checkpoints need the C ABI
// in ContextForeign or ContextExternal with a platform stack, at both
// tiers; elsewhere Lower returns ErrUnsupported.
func TestCheckpointContexts(t *testing.T) {
	t.Run("remap", checkCheckpointRemap)
	platform := StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}
	refused := map[string]Func{
		"Go ABI":           {ABI: abi.Go, Stack: platform},
		"ContextNative":    {ABI: abi.C, Context: ContextNative, Stack: platform},
		"ContextGoManaged": {ABI: abi.C, Context: ContextGoManaged, Stack: platform},
		"StackNoUse":       {ABI: abi.C, Context: ContextForeign, Stack: StackPolicy{Practice: abi.StackNoUse}},
	}
	accepted := map[string]Func{
		"ContextForeign":  checkpointForeign,
		"ContextExternal": {ABI: abi.C, Context: ContextExternal, Stack: platform},
		"Harden":          {ABI: abi.C, Context: ContextForeign, Stack: platform, Harden: true},
	}
	for _, arch := range checkpointArchitectures() {
		p := checkpointLoop(t, arch, true)
		for _, tier := range []Tier{TierBaseline, TierOptimized} {
			target, err := NewTarget(TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for name, f := range refused {
				if _, err := Lower(target, p, f); !errors.Is(err, ErrUnsupported) {
					t.Errorf("%s tier %d %s: Lower returned %v", arch, tier, name, err)
				}
			}
			for name, f := range accepted {
				if f.Harden && (arch == "riscv64" || arch == "loong64") {
					continue // no speculation barrier to harden control flow with
				}
				if _, err := Lower(target, p, f); err != nil {
					t.Errorf("%s tier %d %s: Lower returned %v", arch, tier, name, err)
				}
			}
		}
	}
}

// TestCheckpointTailCallRestores checks that a ppc64le function with an
// OpCheckpoint restores CR2-CR4, V20-V31 and VRSAVE before a tail call too.
func TestCheckpointTailCallRestores(t *testing.T) {
	b := builder.NewBuilder()
	record, err := b.ParamNative()
	if err != nil {
		t.Fatal(err)
	}
	word, err := b.Load64(record)
	if err != nil {
		t.Fatal(err)
	}
	key, err := b.CastNative(word)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Checkpoint(record, key); err != nil {
		t.Fatal(err)
	}
	if err := b.TailCallC(record, key); err != nil {
		t.Fatal(err)
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	_, u := lowerEngine(t, "ppc64le", p)
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	tail := listing[strings.LastIndex(listing, "lfd f31"):]
	for _, text := range []string{"lvx v20", "mtcrf 0x38, r11", ".byte a6 43 60 7d", "bctr"} {
		if !strings.Contains(tail, text) {
			t.Errorf("the tail call's epilogue has no %q:\n%s", text, tail)
		}
	}
}

func checkCheckpointRemap(t *testing.T) {
	withVarPromotion(t)
	pb := ir.NewProgramBuilder()
	entry, start := pb.Entry(), pb.NewBlock()
	record := pb.Param(entry, abi.Word{Bits: 64})
	value := pb.Param(entry, abi.Word{Bits: 64})
	key := pb.Param(entry, abi.Word{Bits: 64})
	v := pb.Var(entry, ir.Scalar(64), record)
	get := pb.Append(entry, ir.Instruction{Op: ir.OpGet, Variable: v, Bits: 64})
	pb.Jump(entry, start)
	pb.Append(start, ir.Instruction{Op: ir.OpCheckpointStart, Args: []int{get, value, value, key}})
	pb.Resume(start, get, value, key)
	sealed, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	p, facts, err := validatedSource(sealed)
	if err != nil {
		t.Fatal(err)
	}
	before := p.Clone()
	check := func(t *testing.T, q *ir.Program, want []int) {
		t.Helper()
		ins := q.Instructions[len(q.Instructions)-1]
		if ins.Op != ir.OpCheckpointStart || !slices.Equal(ins.Args, want) {
			t.Errorf("CheckpointStart args %v, want %v", ins.Args, want)
		}
		step := q.Control.Steps[len(q.Control.Steps)-1]
		if step.Term != ir.TermResume || !slices.Equal(step.Args, []int{want[0], want[1], want[3]}) {
			t.Errorf("Resume args %v", step.Args)
		}
		if err := q.Validate(); err != nil {
			t.Error(err)
		}
	}
	t.Run("uses", func(t *testing.T) {
		q := p.Clone()
		remapUses(q, func(id int) int {
			if id == get {
				return record
			}
			return id
		}, nil)
		check(t, q, []int{record, value, value, key})
	})
	t.Run("promotion", func(t *testing.T) {
		q := promoteVariables(p, facts, promotionPolicies["all"])
		if len(q.Variables) != 0 {
			t.Fatal("expected promoted record")
		}
		check(t, q, []int{0, 1, 1, 2})
	})
	t.Run("threading", func(t *testing.T) {
		q, err := threadCrossBlockValues(p, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		// Sorted live IDs are value, key, get.
		base := q.Control.Steps[len(q.Control.Steps)-1].Start
		check(t, q, []int{base + 2, base, base, base + 1})
		checkThreadOwned(t, p)
	})
	if !reflect.DeepEqual(before, p.Clone()) {
		t.Error("source changed")
	}
}

// The later block fixes the earlier block's entry from its cached Var.
// A checkpoint disables pinning and the first-read masks.
func checkCheckpointLateEntry(t *testing.T) {
	b := builder.NewBuilder()
	r := must(b.ParamNative())
	n := must(b.ParamNative())
	must(b.Checkpoint(r, n))
	v := must(b.Var(n))
	early, later := b.NewLabel(), b.NewLabel()
	mustDo(b.Jump(later))
	mustDo(b.Bind(early))
	mustDo(b.Return(must(b.Get(v))))
	mustDo(b.Bind(later))
	mustDo(b.Set(v, must(b.Add(must(b.Get(v)), must(b.ConstNative(1))))))
	mustDo(b.Jump(early))
	p := must(b.Finish())

	for _, arch := range checkpointArchitectures() {
		_, u := lowerEngine(t, arch, p)
		if _, err := u.Listing(); err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
	}
}
