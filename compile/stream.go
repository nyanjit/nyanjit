package compile

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"sync"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Check the inclusive limit before narrowing edge destinations to int32.
const maxStreamLabel = 1 << 24

// Stream lowers one function for a Target as its front end produces it, one
// ir.Segment at a time. A Builder from nyanjit.NewBuilderFor drives a Stream;
// raw-IR front ends may drive one directly.
//
// For a TierBaseline Target, Segment converts each segment to the baseline's
// compact form and keeps no ir.Instruction. For a TierOptimized Target,
// Segment does the same, checks the segment as Func.CheckSegments does, and
// also records it. Where the engine refuses the function, the recording is
// sealed instead, so the Stream rejects what ir.Seal rejects, and Unit
// lowers it through the SSA pipeline where Lower would. The same segments
// then give output identical to Lower's for the concatenated program. On
// WebAssembly, whose emitter needs the whole function, a Stream at either
// tier only records, and Unit lowers the recording.
//
// Segment and Unit check what they receive: at TierOptimized, or with
// Func.CheckSegments, against every rule ir.Seal applies, and otherwise
// against what the baseline engine relies on. A front end that passes IR it
// does not trust sets CheckSegments or seals the program. Rule violations
// return an error wrapping ErrInvalidFunction, located by a
// *ir.ValidationError with a program-wide ID. Limits return ErrBackendLimit,
// or a *LimitError when the limit is a number. Gaps in the baseline tier
// return ErrUnsupported, and may come before a violation later in the
// function. After the first error, every later call returns it. A Stream is
// not safe for concurrent use.
type Stream struct {
	target   Target
	f        Func
	err      error
	done     bool
	recorder *segmentRecorder
	baseline *baselineEngine
	check    *streamChecker
}

// NewStream starts lowering a function entered as f describes, for t. It
// returns Lower's errors for an invalid Target, Context or ABI, and
// ErrUnsupported when t is TierBaseline and f asks for what that tier does not
// implement yet (§6.2.6).
func NewStream(t Target, f Func) (*Stream, error) {
	if t == nil || t.resolved() == nil {
		return nil, ErrInvalidFunction
	}
	if f.Context > ContextExternal {
		return nil, fmt.Errorf("unknown call context %d: %w: %w", f.Context, abi.ErrInvalidSpec, ErrInvalidFunction)
	}
	if f.PCRelativeSymbols && f.Context != ContextExternal {
		return nil, fmt.Errorf("PCRelativeSymbols requires ContextExternal: %w", ErrInvalidFunction)
	}
	if err := f.checkSwitchOptions(); err != nil {
		return nil, err
	}
	if f.LateBlockSearchDepth < 0 {
		return nil, fmt.Errorf("negative late block search depth %d: %w", f.LateBlockSearchDepth, ErrInvalidFunction)
	}
	if t.resolved().architecture == "wasm" {
		// The emitter's stackifier needs the whole function, so at either
		// tier the Stream records its segments and Unit lowers the sealed
		// recording, as Lower would (.agents/docs/wasm-target-design.md,
		// section 3, "Tiers").
		return &Stream{target: t, f: f, recorder: getSegmentRecorder()}, nil
	}
	if t.resolved().spec.Tier == TierBaseline {
		s, err := newBaselineStream(t, f)
		if err == nil && f.CheckSegments {
			s.check = getStreamChecker()
			s.check.e, s.baseline.check = s.baseline, s.check
		}
		return s, err
	}
	s := &Stream{target: t, f: f, recorder: getSegmentRecorder()}
	if !optimizedSSA && !t.resolved().ssa {
		// The engine lowers as the segments arrive, as Lower's does; a
		// function it refuses, or one with vector operations, lowers from
		// the recording.
		if engine, err := newBaselineEngine(t.resolved(), f); err == nil {
			engine.wholeProgram = true
			s.baseline = engine
			s.recorder.compact = true
			// While the engine lowers, its checker stands in for the
			// recording's validation.
			s.check = getStreamChecker()
			s.check.e, engine.check = engine, s.check
		}
	}
	return s, nil
}

// newBaselineStream starts lowering a function with the baseline engine,
// at either tier.
func newBaselineStream(t Target, f Func) (*Stream, error) {
	engine, err := newBaselineEngine(t.resolved(), f)
	if err != nil {
		return nil, err
	}
	return &Stream{target: t, f: f, baseline: engine}, nil
}

// Segment consumes the function's next segment in layout order. It does not
// retain seg or anything it refers to after it returns, except the
// Finalizers, which the Unit's Codes share.
func (s *Stream) Segment(seg *ir.Segment) error {
	if s == nil {
		return ErrInvalidFunction
	}
	if s.err != nil {
		return s.err
	}
	if s.done {
		return fmt.Errorf("Segment after Unit: %w", ErrInvalidFunction)
	}
	var err error
	if seg == nil {
		err = fmt.Errorf("nil segment: %w", ErrInvalidFunction)
	} else if s.check != nil {
		err = s.check.begin(seg)
	}
	if err == nil && s.recorder != nil {
		err = s.recorder.segment(seg)
	}
	if err == nil && s.baseline != nil {
		err = s.baseline.segment(seg)
		if err != nil && s.recorder != nil && (s.check == nil || s.check.err == nil) {
			// At TierOptimized the recording lowers instead, and its seal
			// checks it.
			s.releaseCheck()
			s.baseline.recycle()
			s.baseline, err = nil, nil
		}
	}
	if err != nil {
		s.err = err
		if s.baseline != nil {
			s.baseline.recycle()
			s.baseline = nil
		}
		s.releaseCheck()
		if s.recorder != nil {
			// Eager recording may still hold borrowed payloads from
			// instructions after the one that failed validation.
			putSegmentRecorder(s.recorder)
			s.recorder = nil
		}
	}
	return err
}

func (s *Stream) releaseCheck() {
	if s.check != nil {
		if s.baseline != nil {
			s.baseline.check = nil
		}
		putStreamChecker(s.check)
		s.check = nil
	}
}

// Unit ends the function and returns its Unit. It checks rules that span
// segments (dominance, unbound labels, a complete function) and returns an
// error wrapping ErrInvalidFunction for a violation. Unit consumes the
// Stream; a second call returns ErrInvalidFunction.
func (s *Stream) Unit() (*Unit, error) {
	if s == nil {
		return nil, ErrInvalidFunction
	}
	if s.done {
		return nil, fmt.Errorf("Unit called twice: %w", ErrInvalidFunction)
	}
	s.done = true
	if s.err != nil {
		return nil, s.err
	}
	if s.recorder != nil {
		u, err := s.optimizedUnit()
		s.err = err
		return u, err
	}
	if s.check != nil {
		err := s.check.finish()
		s.releaseCheck()
		if err != nil {
			s.baseline.recycle()
			s.baseline = nil
			s.err = err
			return nil, err
		}
	}
	u, err := s.baseline.unit()
	if err == nil && s.baseline.vectors != nil {
		u.baseline.vectorOperations = s.baseline.vectors.l.reports
	}
	s.baseline.recycle()
	s.baseline = nil
	s.err = err
	return u, err
}

// optimizedUnit ends a TierOptimized Stream. The recording is sealed first,
// so the function is rejected as ir.Seal would reject it. The engine's unit
// is the result when Lower would keep it; otherwise Lower lowers the sealed
// program.
func (s *Stream) optimizedUnit() (*Unit, error) {
	if s.check != nil {
		return s.checkedUnit()
	}
	program, err := s.recorder.sealed()
	putSegmentRecorder(s.recorder)
	s.recorder = nil
	if err != nil {
		if s.baseline != nil {
			s.baseline.recycle()
			s.baseline = nil
		}
		return nil, err
	}
	if s.baseline != nil {
		u, err := s.baseline.unit()
		s.baseline.recycle()
		s.baseline = nil
		// Defensive for a future engine path without a Stream checker.
		if baselineCheckFailure(err) {
			return nil, err
		}
		if err == nil && !u.baseline.exceedsGoroutineStack(s.f) {
			u.baseline.program = ir.Input(program)
			if len(s.f.Constants) != 0 {
				if u.baseline.program, err = bindSymbols(program, s.f.Constants, architecturePointerBits(s.target.resolved().architecture), s.f.MathNaN, nil); err != nil {
					return nil, err
				}
			}
			return u, nil
		}
	}
	return Lower(s.target, program, s.f)
}

// checkedUnit ends a TierOptimized Stream whose engine lowered every
// segment, with the checker. The checker rejects what ir.Seal would, so the
// engine's unit keeps the recording unsealed, for RegisterScopes; a function
// Lower would not keep on the engine lowers from the sealed recording.
func (s *Stream) checkedUnit() (*Unit, error) {
	err := s.check.finish()
	s.releaseCheck()
	var source *streamSource
	if err == nil {
		source = new(streamSource)
		err = s.recorder.assemble(&source.program)
		if err == nil {
			source.rows = recorded(&s.recorder.rows)
			source.full = recorded(&s.recorder.full)
		}
	}
	putSegmentRecorder(s.recorder)
	s.recorder = nil
	if err != nil {
		s.baseline.recycle()
		s.baseline = nil
		return nil, err
	}
	u, err := s.baseline.unit()
	s.baseline.recycle()
	s.baseline = nil
	if baselineCheckFailure(err) {
		return nil, err
	}
	if err == nil && !u.baseline.exceedsGoroutineStack(s.f) {
		u.baseline.source, u.baseline.constants = source, s.f.Constants
		return u, nil
	}
	sealed, err := ir.SealOwned(source.expand())
	if err != nil {
		return nil, invalidSource(err)
	}
	return Lower(s.target, sealed, s.f)
}

// segmentRecorder concatenates segments into an ir.Program for the
// optimized tier. Label tables, which segments do not carry, are inferred:
// a label's scope is the scope active where it is bound, and its parameters
// come from the edges that target it and the OpLabelParam reads of its block.
//
// Its tables are pooled scratch: program copies them to exact-size storage
// the program owns, or takes the large ones, and putSegmentRecorder clears
// them for the next Stream.
type segmentRecorder struct {
	// Forced SSA uses instructions directly. When the engine starts,
	// keep rows even if it later refuses a segment.
	compact      bool
	rows         []sourceRow
	full         []ir.Instruction
	instructions []ir.Instruction
	variables    []ir.Variable
	exits        []ir.ScopeExit
	steps        []ir.ControlStep
	paramTypes   []reflect.Type
	signature    abi.Signature
	finalizers   backend.Finalizers
	// ints holds the program's small owned lists (Args, Initial, Hidden,
	// step operands). It is never pooled: the program keeps its chunks.
	ints        []int
	segments    int
	firstLabels bool
	// bindings[l] is the segment index binding label l, plus one.
	bindings []int
	over     labelOverflow[int]
	// segmentStart[i] is the base of segment i; labelScope[l] its scope.
	segmentStart []int
	labelScope   []int
	scopes       []int // the active scope stack while recording
	varSegment   []int // the segment that declared each Variable
	stackAreas   []ir.StackArea
	// program's scratch: each label's parameter types, and which are known
	types [][]ir.Type
	known [][]bool
}

var segmentRecorders = sync.Pool{New: func() any { return new(segmentRecorder) }}

func getSegmentRecorder() *segmentRecorder { return segmentRecorders.Get().(*segmentRecorder) }

// putSegmentRecorder clears r's references into the finished program and
// pools its tables, unless one has grown past scratchBufferLimit.
func putSegmentRecorder(r *segmentRecorder) {
	if bufferBytes(r.bindings) > scratchBufferLimit || bufferBytes(r.labelScope) > scratchBufferLimit ||
		bufferBytes(r.types) > scratchBufferLimit || bufferBytes(r.known) > scratchBufferLimit ||
		bufferBytes(r.rows) > scratchBufferLimit || bufferBytes(r.full) > scratchBufferLimit || bufferBytes(r.instructions) > scratchBufferLimit || bufferBytes(r.steps) > scratchBufferLimit ||
		bufferBytes(r.variables) > scratchBufferLimit || bufferBytes(r.exits) > scratchBufferLimit {
		return
	}
	r.over.reset()
	clear(r.full)
	clear(r.instructions)
	clear(r.variables)
	clear(r.exits)
	clear(r.steps)
	for i := range r.known {
		r.known[i] = r.known[i][:0]
	}
	for i := range r.types {
		r.types[i] = r.types[i][:0]
	}
	*r = segmentRecorder{
		rows: r.rows[:0], full: r.full[:0], instructions: r.instructions[:0], variables: r.variables[:0], exits: r.exits[:0], steps: r.steps[:0],
		bindings: r.bindings[:0], segmentStart: r.segmentStart[:0], labelScope: r.labelScope[:0],
		scopes: r.scopes[:0], varSegment: r.varSegment[:0], stackAreas: r.stackAreas[:0], types: r.types, known: r.known,
		over: labelOverflow[int]{entries: r.over.entries},
	}
	segmentRecorders.Put(r)
}

// ownedInts copies src into r.ints, keeping nil for an empty source.
func (r *segmentRecorder) ownedInts(src []int) []int { return carveCopy(&r.ints, src) }

// recordTakeBytes is the size from which program takes a recorder table
// instead of copying it: copying a large table costs more than growing a
// new one in the next Stream.
const recordTakeBytes = 64 << 10

// recorded returns a recorder table for the program to own: the table
// itself, clipped, when it is large, which the recorder then drops, and an
// exact-size copy otherwise. An empty table gives nil, as appending to a
// nil table gave.
func recorded[T any](table *[]T) []T {
	src := *table
	if len(src) == 0 {
		return nil
	}
	if bufferBytes(src) < recordTakeBytes {
		return append(make([]T, 0, len(src)), src...)
	}
	*table = nil
	return src[:len(src):len(src)]
}

// Keep ordinary forward gaps dense. Beyond this prefix a gap starts an
// overflow list, so one high label cannot force a large allocation. Stay
// dense when the current segment already supplies enough labels to cover
// the gap, including a large batch of aliases in reverse order.
const denseLabelPrefix = 4096

func sparseLabel(l ir.Label, n, denseEnd int, sparse bool) bool {
	return l >= denseLabelPrefix && int(l) >= n && (sparse || int(l) >= denseEnd && int(l) > n)
}

type labelEntry[T int | int32] struct {
	label        ir.Label
	block, scope T
}

// labelOverflow holds the bindings beyond a dense label table, in binding
// order. Its labels all lie at or beyond the table's end: while it is
// nonempty, the table grows only below denseLabelPrefix. A strictly
// monotone list cannot repeat a label, so index exists only once the order
// turns. When the bindings so far could fill the gap twice over, settle
// moves the list into the table, keeping table storage linear in the labels
// bound.
type labelOverflow[T int | int32] struct {
	entries []labelEntry[T]
	index   map[ir.Label]struct{}
	dir     int8 // +1 ascending, -1 descending, 0 below two entries
	max     ir.Label
	bound   int // labels bound so far, in the table and here
}

func (o *labelOverflow[T]) add(l ir.Label, block, scope T) error {
	if n := len(o.entries); n != 0 && o.index == nil {
		last, d := o.entries[n-1].label, int8(1)
		if l < last {
			d = -1
		}
		switch {
		case l == last:
			return segmentError(-1, "label %d bound twice", l)
		case o.dir == 0:
			o.dir = d
		case d != o.dir:
			o.index = make(map[ir.Label]struct{}, 2*n)
			for _, e := range o.entries {
				o.index[e.label] = struct{}{}
			}
		}
	}
	if o.index != nil {
		if _, ok := o.index[l]; ok {
			return segmentError(-1, "label %d bound twice", l)
		}
		o.index[l] = struct{}{}
	}
	o.entries = append(o.entries, labelEntry[T]{label: l, block: block, scope: scope})
	o.max = max(o.max, l)
	return nil
}

// settle drains a nonempty list into the table when that keeps the table
// within twice the labels bound. Callers count the labels first.
func (o *labelOverflow[T]) settle(blocks, scopes *[]T, hole T) {
	if int(o.max) < denseLabelPrefix+2*o.bound {
		o.drain(blocks, scopes, hole)
	}
}

func (o *labelOverflow[T]) drain(blocks, scopes *[]T, hole T) {
	extendLabels(blocks, int(o.max)+1, hole)
	if scopes != nil {
		extendLabels(scopes, int(o.max)+1, 0)
	}
	for _, e := range o.entries {
		(*blocks)[e.label] = e.block
		if scopes != nil {
			(*scopes)[e.label] = e.scope
		}
	}
	o.clear()
}

func extendLabels[T int | int32](s *[]T, n int, hole T) {
	old := len(*s)
	if n <= old {
		return
	}
	*s = slices.Grow(*s, n-old)[:n]
	for i := old; i < n; i++ {
		(*s)[i] = hole
	}
}

// clear empties the list, keeping its storage and the count of labels.
func (o *labelOverflow[T]) clear() {
	o.entries, o.index, o.dir, o.max = o.entries[:0], nil, 0, 0
}

// reset prepares the list for another function.
func (o *labelOverflow[T]) reset() {
	o.clear()
	o.bound = 0
	if bufferBytes(o.entries) > scratchBufferLimit {
		o.entries = nil
	}
}

// sort orders the list by label.
func (o *labelOverflow[T]) sort() {
	switch {
	case o.index != nil:
		slices.SortFunc(o.entries, func(a, b labelEntry[T]) int { return cmp.Compare(a.label, b.label) })
	case o.dir < 0:
		slices.Reverse(o.entries)
	}
	o.index, o.dir = nil, 1
	if len(o.entries) < 2 {
		o.dir = 0
	}
}

// find returns the block bound to l in the list.
func (o *labelOverflow[T]) find(l ir.Label) (T, bool) {
	if o.dir < 0 || o.index != nil {
		o.sort()
	}
	i, ok := slices.BinarySearchFunc(o.entries, l, func(e labelEntry[T], l ir.Label) int { return cmp.Compare(e.label, l) })
	if !ok {
		return 0, false
	}
	return o.entries[i].block, true
}

// unbind removes the last n entries, which a segment being recorded again
// added.
func (o *labelOverflow[T]) unbind(n int) {
	for _, e := range o.entries[len(o.entries)-n:] {
		delete(o.index, e.label)
	}
	o.entries = o.entries[:len(o.entries)-n]
}

// complete reports the lowest unbound label of a nonempty list and its
// table, for streams that bind every label below the highest, before they
// add a synthetic entry. Without a hole, settle has already drained the
// list, so the table stays within the labels bound.
func (o *labelOverflow[T]) complete(blocks, scopes *[]T) error {
	for l, block := range *blocks {
		if block == 0 {
			return fmt.Errorf("label %d is unbound: %w", l, ErrInvalidFunction)
		}
	}
	o.sort()
	for i, e := range o.entries {
		if l := len(*blocks) + i; int(e.label) != l {
			return fmt.Errorf("label %d is unbound: %w", l, ErrInvalidFunction)
		}
	}
	o.drain(blocks, scopes, 0)
	return nil
}

func checkStreamBinding(l ir.Label) error {
	if l < 0 {
		return segmentError(-1, "negative label %d", l)
	}
	if l > maxStreamLabel {
		return segmentError(-1, "label %d out of range", l)
	}
	return nil
}

// checkSegmentCoordinates runs before the checker or recorder appends source data.
func checkSegmentCoordinates(seg *ir.Segment, number, base, exits int) error {
	if seg.Base != base {
		return segmentError(seg.Base, "segment base %d does not continue at %d", seg.Base, base)
	}
	step := &seg.Step
	if step.IsLabel {
		return segmentError(-1, "segment step is a label step")
	}
	if step.Start != base || step.End != base+len(seg.Code) || step.LeaveStart != exits || step.LeaveEnd != exits+len(seg.ScopeExits) {
		return segmentError(-1, "segment %d step coordinates disagree with its code and scope exits", number)
	}
	return nil
}

// Mutable declarations must arrive before their initializing Sets are
// consumed. Immutable captures can arrive after their scope entry.
func checkVariableSegment(v *ir.Variable, k, base int) error {
	if !v.Immutable && v.Declaration < base {
		return segmentError(-1, "Var %d is declared before its segment", k)
	}
	return nil
}

// checkLaterSegment rejects entry metadata before a recorder can discard
// it. The baseline engine may fall back to that recording at TierOptimized.
func checkLaterSegment(seg *ir.Segment, number int) error {
	if len(seg.Labels) == 0 {
		return segmentError(seg.Base, "segment %d binds no label", number)
	}
	if len(seg.ParameterTypes) != 0 {
		return segmentError(-1, "ParameterTypes on segment %d", number)
	}
	if seg.Signature.Params != nil || seg.Signature.Results != nil {
		return segmentError(-1, "Signature on segment %d", number)
	}
	return nil
}

func (r *segmentRecorder) segment(seg *ir.Segment) error {
	if err := checkSegmentCoordinates(seg, r.segments, r.length(), len(r.exits)); err != nil {
		return err
	}
	if r.segments == 0 {
		// A lone unlabeled return loses its step during assembly.
		if len(seg.Labels) == 0 && seg.Step.Term == ir.TermReturn {
			if rule := stepRule(&seg.Step); rule != "" {
				return segmentError(-1, "segment 0: %s", rule)
			}
		}
		r.paramTypes = append([]reflect.Type(nil), seg.ParameterTypes...)
		r.signature = seg.Signature.Clone()
		r.firstLabels = len(seg.Labels) != 0
		r.scopes = append(r.scopes[:0], 0)
	} else if err := checkLaterSegment(seg, r.segments); err != nil {
		return err
	}
	scope := r.scopes[len(r.scopes)-1]
	denseEnd := len(r.bindings) + len(seg.Labels)
	for _, l := range seg.Labels {
		if err := checkStreamBinding(l); err != nil {
			return err
		}
		if int(l) == len(r.bindings) && len(r.over.entries) == 0 {
			r.bindings = append(r.bindings, r.segments+1)
			r.labelScope = append(r.labelScope, scope)
		} else if sparseLabel(l, len(r.bindings), denseEnd, len(r.over.entries) != 0) {
			if err := r.over.add(l, r.segments+1, scope); err != nil {
				return err
			}
		} else {
			for int(l) >= len(r.bindings) {
				r.bindings = append(r.bindings, 0)
				r.labelScope = append(r.labelScope, 0)
			}
			if r.bindings[l] != 0 {
				return segmentError(-1, "label %d bound twice", l)
			}
			r.bindings[l], r.labelScope[l] = r.segments+1, scope
		}
		r.steps = append(r.steps, ir.ControlStep{IsLabel: true, Label: int(l)})
	}
	if r.over.bound += len(seg.Labels); len(r.over.entries) != 0 {
		r.over.settle(&r.bindings, &r.labelScope, 0)
	}
	r.segmentStart = append(r.segmentStart, seg.Base)
	if r.compact {
		r.rows = slices.Grow(r.rows, len(seg.Code))
		r.rows = r.rows[:seg.Base+len(seg.Code)]
	} else {
		r.instructions = append(r.instructions, seg.Code...)
	}
	for i := range seg.Code {
		ins := &seg.Code[i]
		if r.compact {
			r.record(&r.rows[seg.Base+i], ins)
		} else {
			r.own(&r.instructions[seg.Base+i])
		}
		// Concatenation would let a later segment supply a missing
		// capture or stack area. Count this segment's listings too.
		switch ins.Op {
		case ir.OpGet:
			if ins.Variable < 0 || ins.Variable >= len(r.variables)+len(seg.Variables) {
				return checkInvalid(seg.Base+i, ins.Op, "Var %d out of range", ins.Variable)
			}
		case ir.OpStackAddress:
			if ins.Imm >= uint64(len(r.stackAreas)+len(seg.StackAreas)) {
				return checkInvalid(seg.Base+i, ins.Op, "stack area %d is not declared", ins.Imm)
			}
		case ir.OpScopeEnter:
			r.scopes = append(r.scopes, int(ins.Imm))
		case ir.OpScopeLeave:
			if len(r.scopes) > 1 {
				r.scopes = r.scopes[:len(r.scopes)-1]
			}
		}
	}
	r.stackAreas = append(r.stackAreas, seg.StackAreas...)
	r.finalizers = appendFinalizers(r.finalizers, seg.Finalizers)
	for _, v := range seg.Variables {
		if err := checkVariableSegment(&v, len(r.variables), seg.Base); err != nil {
			return err
		}
		v.Initial = r.ownedInts(v.Initial)
		r.variables = append(r.variables, v)
		r.varSegment = append(r.varSegment, r.segments)
	}
	for _, x := range seg.ScopeExits {
		// Position is one past the Leave. A later segment can otherwise
		// claim the exit while keeping the global exit table unchanged.
		if x.Position <= seg.Base || x.Position > seg.Step.End {
			return segmentError(-1, "scope %d: exit outside segment %d", x.ID, r.segments)
		}
		x.Hidden = r.ownedInts(x.Hidden)
		x.Exports = r.ownedInts(x.Exports)
		r.exits = append(r.exits, x)
	}
	step := seg.Step
	step.Values = r.ownedInts(step.Values)
	step.ResultParts = r.ownedInts(step.ResultParts)
	step.Args = r.ownedInts(step.Args)
	step.OtherArgs = r.ownedInts(step.OtherArgs)
	step.Cases = r.ownedInts(step.Cases)
	if step.Predicate != nil {
		step.Predicate = ir.RebasePredicate(step.Predicate, 0)
	}
	r.steps = append(r.steps, step)
	r.segments++
	return nil
}

// sealed seals the recorded program, as Unit's callers pass it to Lower.
func (r *segmentRecorder) sealed() (*ir.SealedProgram, error) {
	program, err := r.program()
	if err != nil {
		return nil, err
	}
	sealed, err := ir.SealOwned(program)
	if err != nil {
		return nil, invalidSource(err)
	}
	return sealed, nil
}

// program builds the recorded program, with the recorder's instruction,
// Var, scope-exit, stack-area and step tables taken or copied (recorded).
func (r *segmentRecorder) program() (*ir.Program, error) {
	p := new(ir.Program)
	if err := r.assemble(p); err != nil {
		return nil, err
	}
	if r.compact {
		p.Instructions = expandRows(r.rows, r.full)
	} else {
		p.Instructions = recorded(&r.instructions)
	}
	return p, nil
}

// assemble runs every remaining check and builds the program metadata.
// Only instruction materialization may be deferred beyond Unit.
func (r *segmentRecorder) assemble(p *ir.Program) error {
	if r.segments == 0 {
		return fmt.Errorf("function has no segments: %w", ErrInvalidFunction)
	}
	p.Variables, p.ScopeExits = recorded(&r.variables), recorded(&r.exits)
	p.Result, p.StackAreas = -1, recorded(&r.stackAreas)
	if len(r.paramTypes) != 0 {
		p.ParameterTypes = r.paramTypes
		// Typed parameters embed this process's Go layouts (segments do not
		// carry HostPointerBits; a bound Builder refuses them for a target
		// of another pointer width).
		if slices.ContainsFunc(r.paramTypes, func(t reflect.Type) bool { return t != nil }) {
			p.HostPointerBits = strconv.IntSize
		}
	}
	p.Signature = r.signature
	p.Finalizers = r.finalizers
	// Captures declared after their scope's entry segment extend its Args.
	for v := range p.Variables {
		variable := &p.Variables[v]
		if !variable.Immutable || variable.Declaration < 0 || variable.Declaration >= r.length() {
			continue
		}
		enter := r.scopeEntry(variable.Declaration)
		if enter == nil || enter.Op != ir.OpScopeEnter || r.varSegment[v] <= r.segmentOf(variable.Declaration) {
			continue
		}
		enter.Args = append(enter.Args, variable.Initial...)
	}
	if term := r.steps[len(r.steps)-1].Term; r.segments == 1 && !r.firstLabels && term != ir.TermTailCall && term != ir.TermResume {
		step := r.steps[len(r.steps)-1]
		if step.Term != ir.TermReturn {
			return segmentError(-1, "a function of one segment must return")
		}
		p.Result, p.ResultParts = step.Result, step.ResultParts
		return nil
	}
	// The synthetic entry below is private to the reconstructed Program.
	if len(r.over.entries) != 0 {
		if err := r.over.complete(&r.bindings, &r.labelScope); err != nil {
			return err
		}
	}
	bound := len(r.bindings)
	n := bound
	var steps []ir.ControlStep
	if !r.firstLabels {
		entry := n
		n++
		steps = make([]ir.ControlStep, 1, 1+len(r.steps))
		steps[0] = ir.ControlStep{IsLabel: true, Label: entry}
		steps = append(steps, r.steps...)
		r.bindings = append(r.bindings, 1)
		r.labelScope = append(r.labelScope, 0)
	} else {
		steps = recorded(&r.steps)
	}
	for l := 0; l < n; l++ {
		if r.bindings[l] == 0 {
			return fmt.Errorf("label %d is unbound: %w", l, ErrInvalidFunction)
		}
	}
	tables := make([]int, 2*n)
	control := &ir.Control{
		Labels: make([]bool, n), LabelScopes: append(tables[:0:n], r.labelScope[:n]...),
		Params: tables[n:], ParamBits: make([][]uint8, n), ParamTypes: make([][]ir.Type, n),
		Steps: steps,
	}
	for l := range control.Labels {
		control.Labels[l] = true
	}
	// Parameter counts and types: OpLabelParam reads first, edge arguments
	// for parameters the block never reads.
	for len(r.known) < n {
		r.known = append(r.known, nil)
	}
	known := r.known[:n]
	for len(r.types) < n {
		r.types = append(r.types, nil)
	}
	types := r.types[:n]
	setType := func(l, i int, t ir.Type, force bool) {
		for len(types[l]) <= i {
			types[l] = append(types[l], ir.Type{})
			known[l] = append(known[l], false)
		}
		if force || !known[l][i] {
			types[l][i], known[l][i] = t, true
		}
	}
	var blockLabels []int
	for i := range steps {
		step := &steps[i]
		if step.IsLabel {
			blockLabels = append(blockLabels, step.Label)
			continue
		}
		for pos := step.Start; pos < step.End && pos < r.length(); pos++ {
			if r.compact && r.rows[pos].op != ir.OpLabelParam {
				continue
			}
			ins := r.at(pos)
			if ins.Op != ir.OpLabelParam || ins.Imm > 1<<20 {
				continue
			}
			for _, l := range blockLabels {
				setType(l, int(ins.Imm), ins.ValueType(), true)
			}
		}
		blockLabels = blockLabels[:0]
	}
	edge := func(step int, role string, l int, args []int) error {
		if l < 0 || l >= bound {
			return segmentError(-1, "step %d: %s target %d out of range", step, role, l)
		}
		for i, a := range args {
			if a >= 0 && a < r.length() {
				setType(l, i, r.at(a).ValueType(), false)
			}
		}
		if len(args) > len(types[l]) {
			for i := len(types[l]); i < len(args); i++ {
				setType(l, i, ir.Scalar(64), false)
			}
		}
		return nil
	}
	for i := range steps {
		step := &steps[i]
		if step.IsLabel {
			continue
		}
		switch step.Term {
		case ir.TermJump, ir.TermBranch, ir.TermAccess, ir.TermSwitch:
			if err := edge(i, "jump", step.To, step.Args); err != nil {
				return err
			}
		default:
			continue
		}
		switch step.Term {
		case ir.TermBranch, ir.TermAccess:
			role := "false branch"
			if step.Term == ir.TermAccess {
				role = "fault"
			}
			if err := edge(i, role, step.Other, step.OtherArgs); err != nil {
				return err
			}
		case ir.TermSwitch:
			for _, l := range step.Cases {
				if err := edge(i, "switch case", l, step.Args); err != nil {
					return err
				}
			}
		}
	}
	total := 0
	for l := range types {
		total += len(types[l])
	}
	typeArena, bitArena := make([]ir.Type, 0, total), make([]uint8, 0, total)
	for l := 0; l < n; l++ {
		control.Params[l] = len(types[l])
		if len(types[l]) == 0 {
			continue
		}
		start := len(typeArena)
		typeArena = append(typeArena, types[l]...)
		control.ParamTypes[l] = typeArena[start:len(typeArena):len(typeArena)]
		for _, t := range types[l] {
			bits := t.LaneBits
			if t.Kind == ir.MaskKind {
				bits = 64
			}
			bitArena = append(bitArena, bits)
		}
		control.ParamBits[l] = bitArena[start:len(bitArena):len(bitArena)]
	}
	p.Control = control
	return nil
}

// segmentOf returns the index of the segment holding instruction pos.
func (r *segmentRecorder) segmentOf(pos int) int {
	lo, hi := 0, len(r.segmentStart)
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if r.segmentStart[mid] <= pos {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// segmentError reports a malformed segment stream as a validation error.
func segmentError(index int, format string, args ...any) error {
	return fmt.Errorf("%w: %w", ErrInvalidFunction, &ir.ValidationError{Index: index, Rule: fmt.Sprintf(format, args...)})
}
