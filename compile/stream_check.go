package compile

import (
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
	"github.com/nyanjit/nyanjit/ir"
)

// streamChecker checks the segments a TierBaseline Stream receives with
// Func.CheckSegments, and a TierOptimized Stream while its engine lowers
// them, against the rules ir.Seal applies to their concatenation
// (docs/ir.md), as they arrive, so that the Stream rejects what Seal would
// without sealing the function. The engine calls it for
// each instruction it records; the checker reads the engine's records for
// the operands, and checks what the engine does not (the engine checks
// that operands precede their use and are values, and dominance at Unit).
// It keeps the few tables the rules that span segments need, which Unit
// checks (finish).
//
// It follows the Segment contract where ir has no segments: a mutable Var
// arrives no later than the segment that declares it (ProgramSegments lists
// every Var on the first segment, a Builder on the declaring one, and a
// capture on a later one), and a scope's exit arrives in the segment that
// leaves it. The labels and their parameter types are those the recorder of
// a TierOptimized Stream derives (segmentRecorder.program).
type streamChecker struct {
	// vals holds each value's type, or, while e is set, e's records do:
	// before the engine scalarizes vectors, they have the source's IDs, and
	// every value is a scalar of its record's width.
	vals        []checkValue
	e           *baselineEngine
	n           int // values so far
	segments    int
	firstLabels bool
	entryLabel  int
	params      int
	paramTypes  int // ParameterTypes entries on the first segment
	// sig is the first segment's Signature, which every return matches.
	sig abi.Signature
	// deferred is a step error of the first segment, which a function of
	// that one returning segment does not have: it has no control, and its
	// step gives only the Result and ResultParts kept here.
	deferred error
	result   int
	parts    []int
	// projCall is a call of several result words whose OpCallResult
	// projNext must come next (projResults are its result words), or -1.
	projCall    int
	projNext    int
	projResults []abi.Word

	over      labelOverflow[int32]
	binding   []int32 // label: its block + 1, or 0 while unbound
	bindScope []int32 // label: the innermost scope where it is bound
	blocks    []checkBlock
	edges     []checkEdge
	lparams   []checkLabelParam
	ints      []int32
	uses      []checkUse
	// noResult lists the calls whose Signature lists no result, whose
	// values no instruction or step may use.
	noResult []int32

	vars    []checkVar
	scopes  []checkScope  // entered scopes in order; 0 is the root
	scopeOf map[int]int32 // scope ID: index in scopes, for IDs past dense
	// unmarkedExits holds the exits without OpScopeEnter and OpScopeLeave,
	// in order, and unmarked their indices by ID. They hold no Var and no
	// blocks, so scopes leaves them out.
	unmarkedExits []checkScope
	unmarked      map[int]int32
	dense         []int32 // scope ID: index in scopes + 1, or 0
	stack         []int32
	left          []int32 // scopes the current segment leaves
	waiting       []int32 // Vars whose declaration is yet to come, by Declaration
	exitPos       int     // the Position of the last ScopeExit
	exits         int
	pending       []checkSet

	cur       int32 // the current segment's block
	segParams int   // its OpParams

	predicates  int
	state       map[*ir.PredicateExpr]uint8
	sizes       map[*ir.PredicateExpr]int
	returnCount int // the values every return returns
	// returnNative marks the result words that are native in the first
	// return, which every return matches.
	returnNative     []bool
	tails            bool
	areas, areaBytes int
	inputs           [4]int
	// err is the first error next or end returned: one the engine passes
	// on, which a TierOptimized Stream must not take for the engine's.
	err error

	// accesses are the TermAccess steps; faultReads the blocks with an
	// OpFaultAddress. They come last, so that the fields before them keep
	// their offsets.
	accesses   []checkAccess
	faultReads []int32
}

type checkValue struct {
	typ   ir.Type // the instruction's Type field
	width uint8   // Bits, or 64 for 0
	op    ir.Opcode
}

// value reports whether the instruction produces a value.
func (v checkValue) value() bool { return checkValues[v.op] }

var checkValues = func() (t [256]bool) {
	for o := range t {
		t[o] = ir.Opcode(o).ProducesValue()
	}
	return
}()

// val returns value id's type. The engine records a native value at the
// pointer width and marks it native (native.go).
func (c *streamChecker) val(id int) checkValue {
	if c.e != nil {
		r := &c.e.recs[id]
		if r.lane == laneNative {
			return checkValue{width: ir.NativeWidth, op: r.op}
		}
		return checkValue{width: r.resultBits(), op: r.op}
	}
	return c.vals[id]
}

// own moves the value types from the engine's records to vals, before the
// engine records scalarized code. The checker has checked what the engine
// recorded.
func (c *streamChecker) own() {
	if c.e == nil {
		return
	}
	c.vals = slices.Grow(c.vals[:0], c.n)
	for i := range c.e.recs[:c.n] {
		c.vals = append(c.vals, c.val(i))
	}
	c.e = nil
}

// valueType is ir.Instruction.ValueType.
func (v checkValue) valueType() ir.Type {
	if v.typ != (ir.Type{}) {
		return v.typ
	}
	return ir.Scalar(v.width)
}

type checkBlock struct {
	start, end int32
	endScope   int32 // the innermost scope at the block's end
	labels     int32 // the block's labels are ints[labels:labels+nLabels]
	nLabels    int32
	term       ir.ControlTerm
}

// checkEdge is an edge to label from block, passing ints[args:args+n].
type checkEdge struct {
	label, block, args, n int32
}

// checkAccess is the TermAccess step of block, whose access is value: its
// continuation label to and its fault label other.
type checkAccess struct {
	block, value, to, other int32
}

// checkLabelParam is an OpLabelParam of block: parameter imm of type typ.
type checkLabelParam struct {
	block int32
	imm   int32
	typ   ir.Type
}

// checkUse is a use, by instruction at (or a step when at < 0) of block,
// of value, defined in an earlier block.
type checkUse struct {
	value, at, block int32
}

type checkVar struct {
	v                 ir.Variable // without Initial, which is ints[initial:initial+nInitial]
	initial, nInitial int32
	segment           int32
}

type checkScope struct {
	id, parent      int // parent is the enclosing scope's ID
	enter, position int // position is -1 until the scope is left
	firstTerm       int
	block           int32
	args, nArgs     int32 // the OpScopeEnter's Args in ints
	exited          bool
}

// checkSet is a declaration's Set the checker has yet to see.
type checkSet struct {
	pos, variable, part, value int
}

var streamCheckers = sync.Pool{New: func() any { return &streamChecker{scopeOf: map[int]int32{}} }}

func getStreamChecker() *streamChecker {
	c := streamCheckers.Get().(*streamChecker)
	c.projCall = -1
	c.scopes = append(c.scopes[:0], checkScope{enter: -1, position: -1, firstTerm: -1})
	c.stack = append(c.stack[:0], 0)
	return c
}

func putStreamChecker(c *streamChecker) {
	if cap(c.vals) > 1<<20 || bufferBytes(c.binding) > scratchBufferLimit || bufferBytes(c.bindScope) > scratchBufferLimit {
		return
	}
	c.vals, c.blocks, c.edges, c.lparams, c.ints, c.uses = c.vals[:0], c.blocks[:0], c.edges[:0], c.lparams[:0], c.ints[:0], c.uses[:0]
	c.noResult = c.noResult[:0]
	c.accesses, c.faultReads = c.accesses[:0], c.faultReads[:0]
	c.over.reset()
	c.binding, c.bindScope, c.pending, c.left, c.waiting = c.binding[:0], c.bindScope[:0], c.pending[:0], c.left[:0], c.waiting[:0]
	clear(c.vars)
	c.vars = c.vars[:0]
	clear(c.scopeOf)
	clear(c.unmarked)
	c.unmarkedExits = c.unmarkedExits[:0]
	clear(c.dense)
	c.dense = c.dense[:0]
	clear(c.state)
	clear(c.sizes)
	c.segments, c.firstLabels, c.entryLabel, c.params, c.paramTypes = 0, false, 0, 0, 0
	c.sig = abi.Signature{}
	c.e, c.n, c.err = nil, 0, nil
	c.deferred, c.result, c.parts = nil, 0, c.parts[:0]
	c.projCall, c.projNext, c.projResults = -1, 0, nil
	c.exitPos, c.exits, c.predicates = 0, 0, 0
	c.returnCount, c.tails, c.returnNative = 0, false, c.returnNative[:0]
	c.areas, c.areaBytes = 0, 0
	streamCheckers.Put(c)
}

// checkInvalid reports a rule violation as Stream reports one.
func checkInvalid(index int, o ir.Opcode, format string, args ...any) error {
	return fmt.Errorf("%w: %w", ErrInvalidFunction, &ir.ValidationError{Index: index, Op: o, Rule: fmt.Sprintf(format, args...)})
}

// Field permissions of ir's instruction rules (ir.instructionFieldRules).
type checkFields uint32

const (
	cfA checkFields = 1 << iota
	cfB
	cfC
	cfImm
	cfContract
	cfEntryReg
	cfVariable
	cfData
	cfSymbol
	cfEffect
	cfSignature
	cfArgs
	cfOrder
	cfAligned
	cfScope
	cfConstant
	cfLoad64
	cfLoad8
	cfVarAccess
	cfBlock
	cfParam
)

// checkSimple marks the integer operations of two same-width operands and
// no other rule, which instruction checks inline.
var checkSimple = func() (t [256]bool) {
	for _, o := range []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor} {
		t[o] = true
	}
	return
}()

// checkFieldRule is ir's validateInstructionFields: the field it returns
// is set where the opcode does not use it.
func checkFieldRule(i *ir.Instruction, fields checkFields) string {
	switch {
	case i.A != 0 && fields&cfA == 0 || i.B != 0 && fields&cfB == 0 || i.C != 0 && fields&cfC == 0 || i.Imm != 0 && fields&cfImm == 0:
		return "operand/immediate"
	case i.Contract && fields&cfContract == 0:
		return "Contract"
	case i.EntryReg != 0 && (fields&cfEntryReg == 0 || i.EntryReg != -1):
		return "EntryReg"
	case i.Variable != 0 && fields&cfVariable == 0:
		return "Variable"
	case len(i.Data) != 0 && fields&cfData == 0:
		return "Data"
	case i.Symbol != "" && fields&cfSymbol == 0:
		return "Symbol"
	case i.Effect != nil && fields&cfEffect == 0:
		return "Effect"
	case i.Signature != nil && fields&cfSignature == 0:
		return "Signature"
	case len(i.Args) != 0 && fields&cfArgs == 0:
		return "Args"
	case i.Aligned && fields&cfAligned == 0:
		return "Aligned"
	case !i.ByteOrder.Valid() || i.ByteOrder != ir.ByteOrderNative && fields&cfOrder == 0:
		return "ByteOrder"
	case fields&cfScope != 0 && (i.Type != (ir.Type{}) || i.Bits != 0):
		return "scope marker shape"
	}
	return ""
}

// checkInputs returns the instruction's semantic inputs (ir's
// ruleInputsInto), in dst.
func checkInputs(fields checkFields, i *ir.Instruction, dst []int) []int {
	if fields&cfArgs != 0 {
		return i.Args
	}
	switch fields & (cfA | cfB | cfC) {
	case cfA | cfB | cfC:
		return append(dst, i.A, i.B, i.C)
	case cfA | cfB:
		return append(dst, i.A, i.B)
	case cfA:
		return append(dst, i.A)
	}
	return nil
}

// segment checks seg, the function's next segment.
func (c *streamChecker) segment(seg *ir.Segment) error {
	if err := c.begin(seg); err != nil {
		return err
	}
	if err := c.code(seg, 0); err != nil {
		return err
	}
	return c.end(seg)
}

// code checks seg's code from instruction from on.
func (c *streamChecker) code(seg *ir.Segment, from int) error {
	for i := from; i < len(seg.Code); i++ {
		if err := c.next(seg.Base+i, &seg.Code[i]); err != nil {
			return err
		}
	}
	return nil
}

// next checks instruction index of the current segment.
func (c *streamChecker) next(index int, ins *ir.Instruction) error {
	if ins.Op == ir.OpParam {
		if c.cur != 0 {
			return checkInvalid(index, ins.Op, "OpParam outside entry segment")
		}
		c.segParams++
	}
	if err := c.instruction(index, ins, c.cur); err != nil {
		c.err = err
		return err
	}
	return nil
}

// begin checks seg's structure, labels, stack areas and Vars, before its
// code.
func (c *streamChecker) begin(seg *ir.Segment) error {
	base := c.n
	step := &seg.Step
	if err := checkSegmentCoordinates(seg, c.segments, base, c.exits); err != nil {
		return err
	}
	if c.deferred != nil {
		return c.deferred
	}
	b := int32(len(c.blocks))
	if b == 0 {
		c.firstLabels = len(seg.Labels) != 0
		if c.firstLabels {
			c.entryLabel = int(seg.Labels[0])
		}
		c.paramTypes = len(seg.ParameterTypes)
		for _, t := range seg.ParameterTypes {
			if t != nil && t.Kind() != reflect.Struct && t.Kind() != reflect.Array && t.Kind() != reflect.Slice && t.Kind() != reflect.Pointer {
				return checkInvalid(-1, 0, "parameter type %s is not a struct, array, slice or pointer", t)
			}
		}
		if err := checkSegmentSignature(seg); err != nil {
			return err
		}
		c.sig = seg.Signature.Clone()
	} else if err := checkLaterSegment(seg, c.segments); err != nil {
		return err
	}
	scope := int32(c.scopes[c.stack[len(c.stack)-1]].id)
	labels := int32(len(c.ints))
	denseEnd := len(c.binding) + len(seg.Labels)
	for _, l := range seg.Labels {
		if err := checkStreamBinding(l); err != nil {
			return err
		}
		if int(l) == len(c.binding) && len(c.over.entries) == 0 {
			c.binding = append(c.binding, b+1)
			c.bindScope = append(c.bindScope, scope)
		} else if sparseLabel(l, len(c.binding), denseEnd, len(c.over.entries) != 0) {
			if err := c.over.add(l, b+1, scope); err != nil {
				return err
			}
		} else {
			for int(l) >= len(c.binding) {
				c.binding = append(c.binding, 0)
				c.bindScope = append(c.bindScope, 0)
			}
			if c.binding[l] != 0 {
				return segmentError(-1, "label %d bound twice", l)
			}
			c.binding[l], c.bindScope[l] = b+1, scope
		}
		c.ints = append(c.ints, int32(l))
	}
	if c.over.bound += len(seg.Labels); len(c.over.entries) != 0 {
		c.over.settle(&c.binding, &c.bindScope, 0)
	}
	c.blocks = append(c.blocks, checkBlock{start: int32(base), end: int32(step.End), labels: labels, nLabels: int32(len(seg.Labels)), term: step.Term})
	for _, a := range seg.StackAreas {
		if a.Bytes < 1 || a.Bytes > 1<<16 {
			return checkInvalid(-1, 0, "stack area %d: size %d is not 1 to %d bytes", c.areas, a.Bytes, 1<<16)
		}
		if a.Align < 1 || a.Align > 1<<16 || a.Align&(a.Align-1) != 0 {
			return checkInvalid(-1, 0, "stack area %d: alignment %d is not a power of two from 1 to %d", c.areas, a.Align, 1<<16)
		}
		c.areas++
		if c.areaBytes += a.Bytes; c.areaBytes > 1<<16 {
			return checkInvalid(-1, 0, "stack areas need %d bytes, more than %d", c.areaBytes, 1<<16)
		}
	}
	for i := range seg.Variables {
		if err := c.declare(&seg.Variables[i], base); err != nil {
			return err
		}
	}
	if free := cap(c.vals) - len(c.vals); c.e == nil && free < len(seg.Code) {
		c.vals = slices.Grow(c.vals, len(seg.Code))
	}
	c.cur, c.segParams = b, 0
	return nil
}

// end checks the rest of seg once its code is checked.
func (c *streamChecker) end(seg *ir.Segment) error {
	err := c.segmentEnd(seg)
	if err != nil {
		c.err = err
	}
	return err
}

func (c *streamChecker) segmentEnd(seg *ir.Segment) error {
	b, step, segmentParameters := c.cur, &seg.Step, c.segParams
	if c.projCall >= 0 {
		k, call := c.projNext, c.projCall
		c.projCall = -1
		return checkInvalid(call, 0, "call result %d has no OpCallResult at %d, directly after the call and its earlier results", k, call+k)
	}
	c.params += segmentParameters
	// A Var may arrive before the segment that declares it (ProgramSegments
	// lists every Var on the first segment).
	for len(c.waiting) != 0 && c.vars[c.waiting[0]].v.Declaration < c.n {
		k := int(c.waiting[0])
		c.waiting = c.waiting[1:]
		if err := c.declared(k); err != nil {
			return err
		}
	}
	c.blocks[b].endScope = int32(c.scopes[c.stack[len(c.stack)-1]].id)
	if err := c.leaves(seg, b); err != nil {
		return err
	}
	// Field errors still apply when finishSingle discards the step.
	if rule := stepRule(step); rule != "" {
		return checkInvalid(-1, 0, "segment %d: %s", b, rule)
	}
	c.firstTerm(b, step)
	c.segments++
	if step.Term == ir.TermAccess {
		// ir's validateAccessStep.
		if len(seg.Code) == 0 || !checkFaultingAccess(seg.Code[len(seg.Code)-1].Op) {
			return checkInvalid(-1, 0, "segment %d: an access step's segment must end with a load, store or atomic operation", b)
		}
		if slices.Contains(step.OtherArgs, step.End-1) {
			return checkInvalid(-1, 0, "segment %d: the access's value is not defined on its fault edge", b)
		}
	}
	err := c.step(step, b, segmentParameters)
	if b == 0 && !c.firstLabels && step.Term == ir.TermReturn {
		// A second segment makes these errors its.
		c.deferred, c.result = err, step.Result
		c.parts = append(c.parts[:0], step.ResultParts...)
		return nil
	}
	return err
}

// declare records Var v, listed in the segment at base.
func (c *streamChecker) declare(v *ir.Variable, base int) error {
	k := len(c.vars)
	if err := checkVariableSegment(v, k, base); err != nil {
		return err
	}
	c.vars = append(c.vars, checkVar{v: *v, initial: int32(len(c.ints)), nInitial: int32(len(v.Initial)), segment: int32(c.segments)})
	c.vars[k].v.Initial = nil
	for _, x := range v.Initial {
		c.ints = append(c.ints, int32(x))
	}
	if !v.Immutable {
		for n, x := range v.Initial {
			p := checkSet{pos: v.Declaration + n, variable: k, part: n, value: x}
			at := len(c.pending)
			for at > 0 && c.pending[at-1].pos > p.pos {
				at--
			}
			c.pending = slices.Insert(c.pending, at, p)
		}
	}
	at := len(c.waiting)
	for at > 0 && c.vars[c.waiting[at-1]].v.Declaration > v.Declaration {
		at--
	}
	c.waiting = slices.Insert(c.waiting, at, int32(k))
	return nil
}

// initial returns Var k's initial values.
func (c *streamChecker) initial(k int) []int32 {
	v := &c.vars[k]
	return c.ints[v.initial : v.initial+v.nInitial]
}

// declared checks Var k once the code up to its declaration is known.
func (c *streamChecker) declared(k int) error {
	cv := &c.vars[k]
	v := &cv.v
	n := c.n
	s := c.scope(v.Region)
	if !v.Type.Valid() || v.Declaration < 0 || v.Declaration >= n || s == nil || !c.inside(s, v.Declaration) || cv.nInitial == 0 {
		return checkInvalid(-1, 0, "Var %d has invalid declaration or region", k)
	}
	if v.Immutable {
		if v.Scope != s.parent || v.Region == 0 || v.Declaration != s.enter {
			return checkInvalid(-1, 0, "Var %d: an immutable capture must belong to its region's parent scope and be declared at the scope entry", k)
		}
	} else if v.Scope != v.Region {
		return checkInvalid(-1, 0, "Var %d: Scope %d differs from Region %d", k, v.Scope, v.Region)
	}
	expected := [2]ir.Type{v.Type}
	parts := 1
	if v.Type == ir.Scalar(128) {
		expected, parts = [2]ir.Type{ir.Scalar(64), ir.Scalar(64)}, 2
	}
	if parts != int(cv.nInitial) {
		return checkInvalid(-1, 0, "Var %d: %d initial values for type %+v", k, cv.nInitial, v.Type)
	}
	for i, x32 := range c.initial(k) {
		x := int(x32)
		if x < 0 || x >= v.Declaration || x >= n || c.val(x).valueType() != expected[i] || !c.val(x).value() {
			return checkInvalid(-1, 0, "Var %d: initial value %d is not a preceding value of the Var's type", k, x)
		}
	}
	if !v.Immutable {
		if s.firstTerm >= 0 && s.firstTerm <= v.Declaration {
			return checkInvalid(v.Declaration, 0, "Var %d must be declared in its scope entry sequence", k)
		}
	} else if enter := c.scope(v.Region); int(cv.segment) > c.blockOf(enter.enter) {
		// A capture a later segment declares extends its scope entry's
		// Args: the values are its inputs.
		for _, x := range c.initial(k) {
			if err := c.input(int(x), enter.enter, enter.block); err != nil {
				return err
			}
		}
	}
	return nil
}

// scope returns the entered scope id, or nil.
func (c *streamChecker) scope(id int) *checkScope {
	if k := c.scopeIndex(id); k >= 0 {
		return &c.scopes[k]
	}
	return nil
}

// checkDenseScopes bounds the scope IDs the dense table holds.
const checkDenseScopes = 1 << 16

// scopeIndex returns the index of the entered scope id, or -1.
func (c *streamChecker) scopeIndex(id int) int {
	switch {
	case id == 0:
		return 0
	case id > 0 && id < len(c.dense):
		return int(c.dense[id]) - 1
	case id >= checkDenseScopes:
		if k, ok := c.scopeOf[id]; ok {
			return int(k)
		}
	}
	return -1
}

// enterScope records scope id as entered, at index k of scopes.
func (c *streamChecker) enterScope(id int, k int32) {
	if id >= checkDenseScopes {
		c.scopeOf[id] = k
		return
	}
	for id >= len(c.dense) {
		c.dense = append(c.dense, 0)
	}
	c.dense[id] = k + 1
}

// inside reports whether pos lies within scope s (ir's inside).
func (c *streamChecker) inside(s *checkScope, pos int) bool {
	if s.id == 0 {
		return pos >= 0
	}
	return pos >= s.enter && (s.position < 0 || pos < s.position)
}

// blockOf returns the block holding value id, which precedes the current
// segment's end.
func (c *streamChecker) blockOf(id int) int {
	lo, hi := 0, len(c.blocks)
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if int(c.blocks[mid].start) <= id {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// A call without a result still has an instruction ID. Its signature
// rules out using that ID as a value, even on paths that skip input.
func (c *streamChecker) checkResult(id int) error {
	if len(c.noResult) != 0 && uint(id) < uint(c.n) {
		// Calls are recorded in increasing instruction order.
		if _, found := slices.BinarySearch(c.noResult, int32(id)); found {
			return checkInvalid(id, c.val(id).op, "the call's Signature lists no result, but its value is used")
		}
	}
	return nil
}

// input checks that value id is available to the instruction at (a step
// for at < 0) of block b: earlier in b, or in an earlier block, which Unit
// checks dominates b.
func (c *streamChecker) input(id, at int, b int32) error {
	if err := c.checkResult(id); err != nil {
		return err
	}
	return c.available(id, at, b)
}

// available checks the definition and records cross-block uses. Returns
// defer the call-result check until after entry signature validation.
func (c *streamChecker) available(id, at int, b int32) error {
	blk := &c.blocks[b]
	if id >= int(blk.start) && id < int(blk.end) {
		return nil
	}
	if id < 0 || id >= int(blk.start) {
		if at >= 0 {
			return checkInvalid(at, 0, "input %d is not defined before block %d..%d or in it", id, blk.start, blk.end)
		}
		return checkInvalid(-1, 0, "operand %d is not defined before the segment's end", id)
	}
	c.uses = append(c.uses, checkUse{value: int32(id), at: int32(at), block: b})
	return nil
}

// instruction checks instruction index of block b.
func (c *streamChecker) instruction(index int, ins *ir.Instruction, b int32) error {
	o := ins.Op
	if o >= checkOpcodeEnd || o == op.OpVCarrylessMul {
		return checkInvalid(index, o, "unused or invalid opcode")
	}
	fields := checkFieldRules[o]
	if ins.EntryReg|ins.Variable|len(ins.Data)|len(ins.Symbol)|len(ins.Args) != 0 ||
		ins.ByteOrder != ir.ByteOrderNative || ins.Effect != nil || ins.Signature != nil || ins.Contract || ins.Aligned || fields&cfScope != 0 {
		if field := checkFieldRule(ins, fields); field != "" {
			return checkInvalid(index, o, "unused or invalid %s", field)
		}
	} else if ins.A != 0 && fields&cfA == 0 || ins.B != 0 && fields&cfB == 0 || ins.C != 0 && fields&cfC == 0 || ins.Imm != 0 && fields&cfImm == 0 {
		return checkInvalid(index, o, "unused or invalid operand/immediate")
	}
	width := ins.Bits
	if width == 0 {
		width = 64
	}
	if c.projCall >= 0 || o == ir.OpCallResult {
		if err := c.callResult(index, ins, width); err != nil {
			return err
		}
	}
	if c.e == nil {
		c.vals = append(c.vals, checkValue{typ: ins.Type, width: width, op: o})
	}
	c.n++
	// Both the simple arithmetic path and the recorder can skip the
	// ordinary input walk. The recorder checks IDs, not call signatures.
	if len(c.noResult) != 0 && fields&cfA != 0 && (c.e != nil || checkSimple[o]) {
		for _, id := range checkInputs(fields, ins, c.inputs[:0]) {
			if err := c.checkResult(id); err != nil {
				return err
			}
		}
	}
	if checkSimple[o] && ins.Type == (ir.Type{}) && (ins.Bits == 0 || ins.Bits == 8 || ins.Bits == 16 || ins.Bits == 32 || ins.Bits == 64 || ins.Bits == ir.NativeWidth) && len(c.pending) == 0 {
		// Plain integer arithmetic, which accepts native widths: two
		// preceding scalar values of its width, the rules scalar applies
		// to it.
		a, bv := ins.A, ins.B
		blk := &c.blocks[b]
		if uint(a) < uint(index) && uint(bv) < uint(index) {
			va, vb := c.val(a), c.val(bv)
			if checkValues[va.op] && checkValues[vb.op] && va.width == width && vb.width == width &&
				(va.typ == (ir.Type{}) || va.typ.Kind == ir.ScalarKind) && (vb.typ == (ir.Type{}) || vb.typ.Kind == ir.ScalarKind) &&
				(c.e != nil || a >= int(blk.start) && bv >= int(blk.start)) {
				return nil
			}
		}
	}
	// While e records the function, it has checked A, B and C, and it
	// checks dominance at Unit.
	var inputs []int
	if c.e == nil || fields&cfArgs != 0 {
		inputs = checkInputs(fields, ins, c.inputs[:0])
		for _, id := range inputs {
			if id < 0 || id >= index || !c.val(id).value() {
				return checkInvalid(index, o, "uses non-value %d", id)
			}
			if err := c.input(id, index, b); err != nil {
				return err
			}
		}
	}
	if len(c.pending) != 0 && c.pending[0].pos == index {
		if err := c.declaration(index, ins); err != nil {
			return err
		}
	}
	switch {
	case fields&cfBlock != 0:
		if o == ir.OpFaultAddress {
			return c.faultAddress(index, ins, width, b)
		}
		if b == 0 {
			// Outside control flow, or a parameter of the entry label.
			return checkInvalid(index, o, "label parameter in the entry block")
		}
		if ins.Imm > 1<<20 {
			return checkInvalid(index, o, "label parameter index %d out of range", ins.Imm)
		}
		c.lparams = append(c.lparams, checkLabelParam{block: b, imm: int32(ins.Imm), typ: ins.ValueType()})
	case fields&cfConstant != 0:
		if ins.Imm&^checkWidthMask(width) != 0 {
			return checkInvalid(index, o, "constant exceeds width")
		}
	case fields&cfLoad64 != 0 && width != 64 || fields&cfLoad8 != 0 && width != 64 && width != 8:
		return checkInvalid(index, o, "inconsistent load width")
	case fields&cfVarAccess != 0:
		return c.access(index, ins)
	}
	if (o == ir.OpVZeroUpper || o == ir.OpVZeroAll) && (ins.Bits != 0 || ins.Type != (ir.Type{})) {
		return checkInvalid(index, o, "register clear has no result")
	}
	if o == ir.OpHint && (ins.Bits != 0 || ins.Type != (ir.Type{}) || ins.Imm > 0xff || !ir.HintKind(ins.Imm).Valid()) {
		return checkInvalid(index, o, "Hint needs Bits 0 and a HintKind")
	}
	if isIntrinsic(o) {
		if !validIntrinsic(ins, func(id int) ir.Type { return c.val(id).valueType() }) {
			return checkInvalid(index, o, "invalid intrinsic ID, arguments or result")
		}
		return nil
	}
	vector := ins.IsVector()
	if !vector && c.e == nil {
		for _, id := range inputs {
			if k := c.val(id).typ.Kind; k != ir.InvalidKind && k != ir.ScalarKind {
				return checkInvalid(index, o, "scalar operation cannot consume vector/mask value %d", id)
			}
		}
	}
	if vector {
		return c.vector(index, ins)
	}
	return c.scalar(index, ins, width)
}

func checkWidthMask(bits uint8) uint64 {
	if bits >= 64 {
		return ^uint64(0)
	}
	return uint64(1)<<bits - 1
}

// declaration checks the mutable Vars' declaring Sets at index.
func (c *streamChecker) declaration(index int, ins *ir.Instruction) error {
	for len(c.pending) != 0 && c.pending[0].pos == index {
		p := c.pending[0]
		if ins.Op != ir.OpSet || ins.Variable != p.variable || ins.A != p.value || ins.Imm != uint64(p.part) {
			return checkInvalid(index, ins.Op, "declaration of Var %d must Set part %d to initial value %d", p.variable, p.part, p.value)
		}
		c.pending = c.pending[1:]
	}
	return nil
}

// access checks OpGet, OpSet, OpScopeEnter and OpScopeLeave (ir's
// validateVariables), whose other rules ir does not apply.
func (c *streamChecker) access(index int, ins *ir.Instruction) error {
	switch ins.Op {
	case ir.OpScopeEnter:
		id := int(ins.Imm)
		if id <= 0 {
			return checkInvalid(index, ins.Op, "scope %d entry does not match its ScopeExit or the enclosing scope", ins.Imm)
		}
		if c.scopeIndex(id) >= 0 || len(c.unmarkedExits) != 0 && c.unmarkedEntered(id) {
			return checkInvalid(index, ins.Op, "scope %d entry does not match its ScopeExit or the enclosing scope", ins.Imm)
		}
		parent := c.scopes[c.stack[len(c.stack)-1]].id
		c.enterScope(id, int32(len(c.scopes)))
		c.stack = append(c.stack, int32(len(c.scopes)))
		args := int32(len(c.ints))
		for _, x := range ins.Args {
			c.ints = append(c.ints, int32(x))
		}
		c.scopes = append(c.scopes, checkScope{id: id, parent: parent, enter: index, position: -1, firstTerm: -1,
			block: int32(len(c.blocks) - 1), args: args, nArgs: int32(len(ins.Args))})
	case ir.OpScopeLeave:
		top := c.stack[len(c.stack)-1]
		if top == 0 || c.scopes[top].id != int(ins.Imm) {
			return checkInvalid(index, ins.Op, "leave of scope %d does not close the innermost scope at its exit position", ins.Imm)
		}
		c.scopes[top].position = index + 1
		c.stack = c.stack[:len(c.stack)-1]
		c.left = append(c.left, top)
	default:
		if ins.Variable < 0 || ins.Variable >= len(c.vars) {
			return checkInvalid(index, ins.Op, "Var %d out of range", ins.Variable)
		}
		v := &c.vars[ins.Variable].v
		s := c.scope(v.Region)
		if s == nil || s.id != 0 && (s.position >= 0 || s.enter > index) {
			return checkInvalid(index, ins.Op, "Var %d accessed while its scope is not active", ins.Variable)
		}
		if index < v.Declaration {
			return checkInvalid(index, ins.Op, "Var %d is out of scope", ins.Variable)
		}
		typ := v.Type
		if typ == ir.Scalar(128) {
			typ = ir.Scalar(64)
			if ins.Imm > 1 {
				return checkInvalid(index, ins.Op, "part %d of 128-bit Var %d", ins.Imm, ins.Variable)
			}
		} else if ins.Imm != 0 {
			return checkInvalid(index, ins.Op, "part %d of single-part Var %d", ins.Imm, ins.Variable)
		}
		if ins.ValueType() != typ || ins.Bits != typ.LaneBits || ins.ByteOrder != ir.ByteOrderNative || ins.Contract || ins.Effect != nil || ins.Symbol != "" {
			return checkInvalid(index, ins.Op, "access shape disagrees with Var %d's type, or carries unused fields", ins.Variable)
		}
		if ins.Op == ir.OpSet {
			if index == v.Declaration+int(ins.Imm) && c.scopes[c.stack[len(c.stack)-1]].id != v.Scope {
				return checkInvalid(index, ins.Op, "declaration of Var %d outside its scope", ins.Variable)
			}
			if v.Immutable || ins.A < 0 || ins.A >= index || c.val(ins.A).valueType() != typ {
				return checkInvalid(index, ins.Op, "Set of Var %d needs a mutable Var and a preceding value of its type", ins.Variable)
			}
		}
	}
	return nil
}

// leaves checks the scope exits of segment seg, block b: one for each
// scope its code leaves, in order (ir's ScopeExit rules).
func (c *streamChecker) leaves(seg *ir.Segment, b int32) error {
	for i := range seg.ScopeExits {
		x := &seg.ScopeExits[i]
		c.exits++
		if x.Enter < 0 || x.Enter > x.Position || x.Position > c.n || x.ID <= 0 || x.Parent < 0 || x.Parent >= x.ID || x.Position < c.exitPos {
			return checkInvalid(-1, 0, "scope %d: invalid ID, parent, bounds or exit order", x.ID)
		}
		c.exitPos = x.Position
		s := c.scope(x.ID)
		if s == nil || s.exited || s.enter != x.Enter || s.position != x.Position || s.parent != x.Parent || x.Position <= int(c.blocks[b].start) {
			if err := c.unmarkedExit(x, s, b); err != nil {
				return err
			}
		} else {
			s.exited = true
		}
		for f, ids := range [2][]int{x.Hidden, x.Exports} {
			for _, id := range ids {
				if id < 0 || id >= x.Position {
					return checkInvalid(-1, 0, "scope %d: %s operand %d outside scope", x.ID, [2]string{"Hidden", "Exports"}[f], id)
				}
				if !c.val(id).value() {
					return checkInvalid(-1, 0, "scope %d: %s operand %d cannot export/hide %s", x.ID, [2]string{"Hidden", "Exports"}[f], id, c.val(id).op)
				}
			}
		}
		for _, id := range x.Exports {
			if err := c.input(id, -1, b); err != nil {
				return err
			}
		}
	}
	// Every scope this segment left has its exit here.
	for _, k := range c.left {
		if s := &c.scopes[k]; !s.exited {
			return checkInvalid(-1, 0, "scope %d: no ScopeExit in the segment that leaves it", s.id)
		}
	}
	c.left = c.left[:0]
	return nil
}

// unmarkedEntered reports whether an unmarked exit has used scope id.
func (c *streamChecker) unmarkedEntered(id int) bool {
	_, ok := c.unmarked[id]
	return ok
}

// unmarkedExit records an exit without OpScopeEnter and OpScopeLeave in
// block b, which must hold its Position (ir's ScopeExit rules). s is the
// entered scope of x's ID, whose exit does not match.
func (c *streamChecker) unmarkedExit(x *ir.ScopeExit, s *checkScope, b int32) error {
	if s != nil {
		return checkInvalid(-1, 0, "scope %d: its exit does not match its entry and leave in this segment", x.ID)
	}
	if _, dup := c.unmarked[x.ID]; dup {
		return checkInvalid(-1, 0, "scope %d: duplicate ID", x.ID)
	}
	if x.Enter >= x.Position {
		return checkInvalid(-1, 0, "scope %d has invalid instruction bounds", x.ID)
	}
	if x.AsyncSafe {
		return checkInvalid(-1, 0, "scope %d: an AsyncSafe scope needs its OpScopeEnter at Enter and its OpScopeLeave before Position", x.ID)
	}
	if x.Position <= int(c.blocks[b].start) {
		return checkInvalid(-1, 0, "scope %d: its exit does not match its entry and leave in this segment", x.ID)
	}
	if c.unmarked == nil {
		c.unmarked = make(map[int]int32)
	}
	c.unmarked[x.ID] = int32(len(c.unmarkedExits))
	c.unmarkedExits = append(c.unmarkedExits, checkScope{id: x.ID, parent: x.Parent, enter: x.Enter, position: x.Position, exited: true})
	return nil
}

// unmarkedParents checks, in exit order, that each unmarked exit nests in
// its parent, which may arrive after it.
func (c *streamChecker) unmarkedParents() error {
	for _, x := range c.unmarkedExits {
		if x.parent == 0 {
			continue
		}
		var p checkScope
		k, ok := c.unmarked[x.parent]
		if ok {
			p = c.unmarkedExits[k]
		} else if s := c.scope(x.parent); s != nil {
			p, ok = *s, true
		}
		if !ok || x.enter < p.enter || x.position > p.position {
			return checkInvalid(-1, 0, "scope %d: not nested in parent scope %d", x.id, x.parent)
		}
	}
	return nil
}

// firstTerm records the first block end in each scope, which ends its
// entry sequence (ir's validateVariables).
func (c *streamChecker) firstTerm(b int32, step *ir.ControlStep) {
	blk := &c.blocks[b]
	s := c.scope(int(blk.endScope))
	end := int(blk.end)
	if s == nil || end <= s.enter {
		return
	}
	if s.id != 0 && step.Term == ir.TermJump && end == s.enter+1 {
		return
	}
	if s.firstTerm < 0 {
		s.firstTerm = end
	}
}

// scalar checks the rules of a scalar instruction (ir's validateProgram).
// Fixed input IDs already precede index. The recording engine checks them
// before next, or instruction checks them itself when c.e is nil.
func (c *streamChecker) scalar(index int, ins *ir.Instruction, width uint8) error {
	o := ins.Op
	bad := func(format string, args ...any) error { return checkInvalid(index, o, format, args...) }
	if ins.Type != (ir.Type{}) && ins.Type != (ir.Type{Kind: ir.ScalarKind, Lanes: 1, LaneBits: width}) {
		return bad("Type disagrees with the scalar width")
	}
	if ins.Bits != 0 && ins.Bits != 8 && ins.Bits != 16 && ins.Bits != 32 && ins.Bits != 64 && (ins.Bits != ir.NativeWidth || !checkNative[o]) {
		return bad("scalar width %d is not 8, 16, 32 or 64, or NativeWidth on an integer operation", ins.Bits)
	}
	in := func(id int) bool { return id >= 0 && id < index }
	w := func(id int) uint8 { return c.val(id).width }
	float := ins.Bits == 32 || ins.Bits == 64
	switch o {
	case ir.OpFSqrt:
		if !float || !in(ins.A) || w(ins.A) != ins.Bits {
			return bad("FSqrt needs one %d-bit input", ins.Bits)
		}
	case ir.OpFConvert:
		if !float || !in(ins.A) || w(ins.A) != 96-ins.Bits {
			return bad("FConvert needs a %d-bit input", 96-ins.Bits)
		}
	case ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		if !float || !in(ins.A) || w(ins.A) != 32 && w(ins.A) != 64 {
			return bad("%v needs Bits 32 or 64 and a 32- or 64-bit input", o)
		}
		if (o == ir.OpFToSigned || o == ir.OpFToUnsigned) && (ins.Imm > 0xff || !ir.ConversionSemantics(ins.Imm).Valid()) {
			return bad("conversion semantics %d is not defined", ins.Imm)
		}
	case ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned:
		if ins.Imm > 0xff || !ir.DivisionSemantics(ins.Imm).Valid() {
			return bad("division semantics %d is not defined", ins.Imm)
		}
	}
	if o >= ir.OpAtomicLoad && o <= ir.OpFence {
		if err := c.atomic(index, ins, width); err != nil {
			return err
		}
	}
	if checkFieldRules[o]&cfOrder != 0 {
		if !in(ins.A) {
			return bad("memory operation needs a preceding address")
		}
		if !checkAddressWidth(w(ins.A)) {
			return bad("memory operation needs a 32-bit, 64-bit or native address")
		}
	}
	if o == ir.OpStore64 && (!in(ins.B) || w(ins.B) != 64) {
		return bad("Store64 needs a 64-bit value")
	}
	if bits := ins.NarrowMemoryBits(); bits != 0 {
		if ins.Bits != bits || !in(ins.A) {
			return bad("narrow memory operation needs Bits %d and a preceding address", bits)
		}
		if o == ir.OpStore16 || o == ir.OpStore32 {
			if !in(ins.B) {
				return bad("narrow store needs a preceding value")
			}
			if d := w(ins.B); d != bits && d != 64 {
				return bad("narrow store value has %d bits; want %d or 64", d, bits)
			}
		}
	} else if ins.Aligned {
		return bad("Aligned on a non-narrow memory operation")
	}
	if o == ir.OpPrefetch {
		if ins.Bits != 0 || !in(ins.A) || ins.Imm > 0xff || !ir.PrefetchKind(ins.Imm).Valid() {
			return bad("Prefetch needs Bits 0, a preceding address and a PrefetchKind")
		}
		if !checkAddressWidth(w(ins.A)) {
			return bad("Prefetch needs a 32-bit, 64-bit or native address")
		}
	}
	switch o {
	case ir.OpVReinterpret, ir.OpVFCompare, ir.OpVMaskVector, ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		return bad("%v needs a vector or mask Type", o)
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMA, ir.OpFProductError, ir.OpFMin, ir.OpFMax:
		if !float || !in(ins.A) || !in(ins.B) || w(ins.A) != ins.Bits || w(ins.B) != ins.Bits {
			return bad("floating operation needs two %d-bit inputs", ins.Bits)
		}
	case ir.OpFCompare:
		if !float || !in(ins.A) || !in(ins.B) || w(ins.A) != ins.Bits || w(ins.B) != ins.Bits {
			return bad("float comparison needs two %d-bit inputs", ins.Bits)
		}
		if ins.Imm > uint64(ir.FloatUnorderedEqual) {
			return bad("float condition %d is not defined", ins.Imm)
		}
	case ir.OpStackAddress:
		if !checkAddressWidth(width) || ins.Imm >= uint64(c.areas) {
			return bad("StackAddress needs Bits 32, 64 or NativeWidth and a declared stack area")
		}
	}
	if ins.Contract && c.val(ins.A).op != ir.OpFMul && c.val(ins.B).op != ir.OpFMul {
		return bad("FAdd permits contraction without an FMul input")
	}
	if (o == ir.OpFMA || o == ir.OpFProductError) && (!in(ins.C) || w(ins.C) != ins.Bits) {
		return bad("FMA needs a third %d-bit input", ins.Bits)
	}
	if o == ir.OpFProductError && ins.Bits != 64 {
		return bad("FProductError needs 64-bit operands")
	}
	two := func() bool { return in(ins.A) && in(ins.B) && w(ins.A) == width && w(ins.B) == width }
	switch o {
	case ir.OpCompare:
		if !two() {
			return bad("comparison needs two %d-bit inputs", width)
		}
		if ins.Imm > uint64(ir.BranchAbove) {
			return bad("branch condition %d is not defined", ins.Imm)
		}
	case ir.OpReverseBytes:
		if width != 16 && width != 32 && width != 64 && width != ir.NativeWidth || !in(ins.A) || w(ins.A) != width {
			return bad("ReverseBytes needs a 16-bit, 32-bit, 64-bit or native input of its width")
		}
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		limit := width
		if width == ir.NativeWidth {
			limit = 32
		}
		if ins.Imm >= uint64(limit) {
			return bad("shift or rotate count %d is not below the width %d", ins.Imm, limit)
		}
	case ir.OpSignExtend:
		switch {
		case ins.Imm == uint64(ir.NativeWidth):
			if width != 64 || !in(ins.A) || w(ins.A) != ir.NativeWidth {
				return bad("SignExtend from NativeWidth needs a native input and a 64-bit result")
			}
		case ins.Imm != 8 && ins.Imm != 16 && ins.Imm != 32:
			return bad("SignExtend source width %d is not 8, 16, 32 or NativeWidth", ins.Imm)
		case ins.Imm > uint64(width) || ins.Imm > uint64(w(ins.A)):
			return bad("SignExtend source width %d exceeds the result or input width", ins.Imm)
		}
	case ir.OpAddWithCarry, ir.OpSubWithBorrow, ir.OpCarryAdd, ir.OpBorrowSub:
		if !two() || (o == ir.OpAddWithCarry || o == ir.OpSubWithBorrow) && (!in(ins.C) || w(ins.C) != width) {
			return bad("word carry operation needs matching %d-bit inputs", width)
		}
	case ir.OpLeadingZeros, ir.OpTrailingZeros, ir.OpOnesCount:
		if !in(ins.A) || w(ins.A) != width {
			return bad("bit count needs a matching scalar width")
		}
	case ir.OpMulHigh, ir.OpMulHighSigned:
		if !two() {
			return bad("high multiply needs two %d-bit inputs", width)
		}
	case ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned:
		if !two() {
			return bad("division needs two %d-bit inputs", width)
		}
	}
	if _, by := op.ShiftByOperation(o); by && (!in(ins.A) || !in(ins.B) || w(ins.A) != width || w(ins.B) > 64 && w(ins.B) != ir.NativeWidth) {
		return bad("variable shift needs a %d-bit input and a scalar unsigned count", width)
	}
	switch o {
	case ir.OpCheckpoint, ir.OpCheckpointStart:
		return c.checkpoint(index, ins, width)
	case ir.OpReturnAddress, ir.OpFrameAddress:
		// ir's validateFrameValue.
		if !checkAddressWidth(width) {
			return bad("%v needs the pointer width, native, 32 or 64 bits, not %d", o, width)
		}
	case ir.OpStorePointer:
		return c.storePointer(index, ins, width)
	case ir.OpSyscall, ir.OpCallC, ir.OpCallGo:
		if len(ins.Args) == 0 {
			return bad("call needs at least one argument")
		}
		results := 1
		if ins.Signature != nil {
			results = len(ins.Signature.Results)
		}
		if err := checkCallEffect(o, ins.Effect, results); err != nil {
			return err
		}
		if o != ir.OpSyscall {
			if err := c.callSignature(index, ins, width); err != nil {
				return err
			}
		}
	}
	// Ordinary integer arithmetic and immediate shifts do not implicitly
	// truncate an operand of a different width.
	var same [2]int
	n := 0
	switch o {
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpAddScaled, ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		same, n = [2]int{ins.A, ins.B}, 2
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		same, n = [2]int{ins.A}, 1
	case ir.OpSelect:
		same, n = [2]int{ins.B, ins.C}, 2
	}
	for _, id := range same[:n] {
		if got := w(id); got != width {
			return bad("scalar operation needs %d-bit operands; value %d has %d bits", width, id, got)
		}
	}
	return nil
}

// atomic is ir's validateAtomic.
func (c *streamChecker) atomic(index int, ins *ir.Instruction, width uint8) error {
	bad := func(format string, args ...any) error { return checkInvalid(index, ins.Op, format, args...) }
	if ins.Imm > 0xff || !ir.MemoryOrder(ins.Imm).Valid() {
		return bad("memory order %d is not defined", ins.Imm)
	}
	if !memoryOrderAllowed(ins.Op, ins.Imm) {
		return bad("%v does not take memory order %d", ins.Op, ins.Imm)
	}
	if ins.Op == ir.OpFence {
		if ins.Bits != 0 || ins.Type != (ir.Type{}) {
			return bad("Fence has no width or type")
		}
		return nil
	}
	if ins.A < 0 || ins.A >= index {
		return bad("atomic operation needs a preceding address")
	}
	if !checkAddressWidth(c.val(ins.A).width) {
		return bad("atomic operation needs a 32-bit, 64-bit or native address")
	}
	if ins.Op == ir.OpAtomicStore && ins.Type != (ir.Type{}) {
		return bad("AtomicStore defines no value")
	}
	operands := [2]int{ins.B, ins.C}
	count := 1
	switch ins.Op {
	case ir.OpAtomicLoad:
		count = 0
	case ir.OpAtomicCompareSwap:
		count = 2
	}
	for _, id := range operands[:count] {
		if id < 0 || id >= index || c.val(id).width != width {
			return bad("atomic operation needs %d-bit operands", width)
		}
	}
	return nil
}

// callSignature is ir's validateCallSignature.
func (c *streamChecker) callSignature(index int, ins *ir.Instruction, width uint8) error {
	bad := func(format string, args ...any) error { return checkInvalid(index, ins.Op, format, args...) }
	if sig := ins.Signature; sig != nil {
		if len(sig.Params) != len(ins.Args)-1 {
			return bad("Signature lists %d argument words for %d arguments", len(sig.Params), len(ins.Args)-1)
		}
		for n, w := range sig.Params {
			if a := c.val(ins.Args[n+1]).width; !validIRWord(w) || w.Bits != a {
				return bad("Signature argument %d (kind %d, %d bits) does not describe a %d-bit argument", n, w.Kind, w.Bits, a)
			}
		}
		for n, w := range sig.Results {
			if !validIRWord(w) {
				return bad("call Signature result %d (kind %d, %d bits) is not a valid word", n, w.Kind, w.Bits)
			}
		}
		switch {
		case len(sig.Results) > 32:
			return bad("call Signature lists %d result words; a call returns at most 32", len(sig.Results))
		case ins.Op == ir.OpCallC && len(sig.Results) > 1 && !integerPairWords(sig.Results):
			return bad("C call Signature lists %d result words; a C call returns one word or a 128-bit integer's two 64-bit WordUnsigned halves", len(sig.Results))
		case len(sig.Results) != 0 && sig.Results[0].Bits != width:
			return bad("call Signature result (kind %d, %d bits) differs from the call's %d bits", sig.Results[0].Kind, sig.Results[0].Bits, width)
		}
		if len(sig.Results) > 1 {
			// Its further results' OpCallResults come next (callResult).
			c.projCall, c.projNext, c.projResults = index, 1, sig.Results
		}
		if ins.Op == ir.OpCallC {
			for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
				for _, w := range words {
					if w.Kind == abi.WordPointer {
						return bad("C call passes or returns a WordPointer")
					}
				}
			}
		}
		if len(sig.Results) == 0 {
			c.noResult = append(c.noResult, int32(index))
		}
	}
	if effect := ins.Effect; effect != nil {
		listed := len(effect.Signature.Params) != 0 || len(effect.Signature.Results) != 0
		var equal bool
		if sig := ins.Signature; sig != nil {
			equal = effect.Signature.Equal(*sig)
		} else {
			equal = len(effect.Signature.Params) == len(ins.Args)-1 && len(effect.Signature.Results) == 1 && effect.Signature.Results[0] == abi.Word{Bits: width}
			for n, w := range effect.Signature.Params {
				equal = equal && n+1 < len(ins.Args) && w == abi.Word{Bits: c.val(ins.Args[n+1]).width}
			}
		}
		if listed && !equal || !listed && (callFloats(ins) != 0 || ins.Signature != nil && len(ins.Signature.Results) > 1) {
			return bad("call Effect's Signature differs from the call's")
		}
	}
	return nil
}

// validIRWord is ir's validWord.
func validIRWord(w abi.Word) bool {
	switch w.Kind {
	case abi.WordUnsigned, abi.WordSigned:
		return w.Bits == 8 || w.Bits == 16 || w.Bits == 32 || w.Bits == 64 || w.Bits == ir.NativeWidth
	case abi.WordFloat:
		return w.Bits == 32 || w.Bits == 64
	case abi.WordPointer:
		return checkAddressWidth(w.Bits)
	}
	return false
}

// checkAddressWidth is ir's addressWidth: native, 32 or 64 bits.
func checkAddressWidth(bits uint8) bool { return bits == 32 || bits == 64 || bits == ir.NativeWidth }

// checkIntegerScalar is ir's integerScalar: a scalar of at most 64 bits,
// or native.
func checkIntegerScalar(t ir.Type) bool {
	return t.Kind == ir.ScalarKind && (t.LaneBits <= 64 || t.LaneBits == ir.NativeWidth)
}

// checkNative is ir's nativeOperations: the opcodes whose Bits may be
// NativeWidth.
var checkNative = func() (t [256]bool) {
	for _, o := range []ir.Opcode{
		ir.OpParam, ir.OpConst, ir.OpLabelParam, ir.OpGet, ir.OpSet,
		ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpSelect, ir.OpAddScaled,
		ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight,
		ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy,
		ir.OpCastUnsigned, ir.OpSignExtend, ir.OpCompare,
		ir.OpMulHigh, ir.OpMulHighSigned, ir.OpCarryAdd, ir.OpBorrowSub, ir.OpAddWithCarry, ir.OpSubWithBorrow,
		ir.OpLeadingZeros, ir.OpTrailingZeros, ir.OpOnesCount, ir.OpReverseBytes,
		ir.OpDiv, ir.OpDivSigned, ir.OpRem, ir.OpRemSigned,
		ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned,
		ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap,
		ir.OpStackAddress, ir.OpReturnAddress, ir.OpFrameAddress, ir.OpFaultAddress, ir.OpCheckpoint,
		ir.OpSyscall, ir.OpCallC, ir.OpCallGo, ir.OpCallResult,
	} {
		t[o] = true
	}
	return
}()

// checkCallEffect is ir's validateCallEffect.
func checkCallEffect(o ir.Opcode, effect *abi.CallEffect, results int) error {
	if effect == nil {
		return nil
	}
	bad := func(rule string) error { return checkInvalid(-1, 0, "%s effect %s", o, rule) }
	switch {
	case o == ir.OpSyscall:
		return bad("is only supported on function calls")
	case effect.Kind != abi.FunctionCall:
		return bad("must describe a function call")
	case o == ir.OpCallC && effect.ABI != abi.C, o == ir.OpCallGo && effect.ABI != abi.Go:
		return bad("names a different ABI")
	case effect.Architecture == "":
		return bad("has no architecture")
	case effect.NumberRegister != "":
		return bad("has a system call number register")
	case results == 0:
		return nil
	case len(effect.ResultLocations) < results:
		return bad("describes fewer results than the call returns")
	}
	for k := range results {
		if len(effect.ResultLocations[k].Words) == 0 {
			return bad("describes no result")
		}
		result := abi.SingleRegister(effect.ResultLocations[k])
		float := k < len(effect.Signature.Results) && effect.Signature.Results[k].Kind == abi.WordFloat
		if result == "" || float && result == "ST0" {
			// A 386 cdecl float result arrives in x87 ST0, which no
			// clobber list names; a stack result needs none.
			continue
		}
		if !slices.Contains(effect.ClobberedRegisters, result) && !(float && slices.Contains(effect.ClobberedFPRegisters, result)) {
			return bad("does not clobber its result register")
		}
	}
	return nil
}

// vector is ir's validateVectorInstruction.
func (c *streamChecker) vector(index int, ins *ir.Instruction) error {
	bad := func() error { return checkInvalid(index, ins.Op, "vector operation has invalid shape or operands") }
	t := ins.ValueType()
	if !t.Valid() || !ins.ByteOrder.Valid() || ins.ByteOrder != ir.ByteOrderNative && ins.Op != ir.OpVLoad && ins.Op != ir.OpVStore {
		return bad()
	}
	for _, id := range ins.InputsInto(c.inputs[:0]) {
		if id < 0 || id >= index {
			return bad()
		}
	}
	expected := t.LaneBits
	if ins.Op == ir.OpLabelParam && t.Kind == ir.MaskKind {
		expected = 64
	}
	if ins.Op != ir.OpVCompare && ins.Op != ir.OpVFCompare && ins.Bits != expected {
		return checkInvalid(index, ins.Op, "vector operation has Bits=%d, expected %d for type %+v", ins.Bits, expected, t)
	}
	input := func(id int) ir.Type { return c.val(id).valueType() }
	address := func(id int) bool {
		a := input(id)
		return a.Kind == ir.ScalarKind && checkAddressWidth(a.LaneBits)
	}
	ok := true
	switch ins.Op {
	case ir.OpLabelParam:
		ok = t.Kind == ir.VectorKind || t.Kind == ir.MaskKind
	case ir.OpVLoad:
		ok = t.Kind == ir.VectorKind && address(ins.A)
	case ir.OpVStore:
		ok = t.Kind == ir.VectorKind && input(ins.B) == t && address(ins.A)
	case ir.OpVSplat:
		ok = t.Kind == ir.VectorKind && input(ins.A) == ir.Scalar(t.LaneBits)
	case ir.OpVConst:
		ok = t.Kind == ir.VectorKind && len(ins.Data) == int(t.Bits()/8)
	case ir.OpVZero:
		ok = t.Kind == ir.VectorKind
	case ir.OpVExtract:
		a := input(ins.A)
		ok = a.Kind == ir.VectorKind && t == ir.Scalar(a.LaneBits) && ins.Imm < uint64(a.Lanes)
	case ir.OpVInsert, ir.OpVInsertZero:
		ok = t.Kind == ir.VectorKind && input(ins.A) == t && input(ins.B) == ir.Scalar(t.LaneBits) && ins.Imm < uint64(t.Lanes)
	case ir.OpVCompare:
		a := input(ins.A)
		ok = a.Kind == ir.VectorKind && a == input(ins.B) && t == ir.Mask(a.Lanes) && ins.Bits == a.LaneBits && ins.Imm <= uint64(ir.BranchAbove)
	case ir.OpVMaskBits:
		a := input(ins.A)
		ok = a.Kind == ir.MaskKind && t.Kind == ir.ScalarKind && t.LaneBits <= 64 && uint16(t.LaneBits) >= a.Lanes
	case ir.OpVShuffle:
		ok = t.Kind == ir.VectorKind && input(ins.A) == t && input(ins.B) == t && len(ins.Data) == int(t.Lanes)
		for _, lane := range ins.Data {
			ok = ok && uint16(lane) < 2*t.Lanes
		}
	case ir.OpVExtendUnsigned, ir.OpVExtendSigned:
		a := input(ins.A)
		ok = t.Kind == ir.VectorKind && a.Kind == ir.VectorKind && 2*a.LaneBits == t.LaneBits &&
			(a.Lanes == t.Lanes && ins.Imm == 0 || a.Lanes == 2*t.Lanes && ins.Imm <= 1)
	case ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpAnd, ir.OpOr, ir.OpXor, ir.OpMinSigned, ir.OpMinUnsigned, ir.OpMaxSigned, ir.OpMaxUnsigned:
		ok = t.Kind == ir.VectorKind && input(ins.A) == t && input(ins.B) == t
	case ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight:
		ok = t.Kind == ir.VectorKind && input(ins.A) == t
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFMin, ir.OpFMax:
		ok = floatLanes(t) && input(ins.A) == t && input(ins.B) == t
	case ir.OpFSqrt:
		ok = floatLanes(t) && input(ins.A) == t
	case ir.OpFFromSigned, ir.OpFFromUnsigned, ir.OpFToSigned, ir.OpFToUnsigned:
		ok = floatLanes(t) && input(ins.A) == t &&
			(ins.Op != ir.OpFToSigned && ins.Op != ir.OpFToUnsigned || ins.Imm <= 0xff && ir.ConversionSemantics(ins.Imm).Valid())
	case ir.OpSelect:
		ok = t.Kind == ir.VectorKind && input(ins.A) == ir.Mask(t.Lanes) && input(ins.B) == t && input(ins.C) == t
	case ir.OpVFCompare:
		a := input(ins.A)
		ok = floatLanes(a) && a == input(ins.B) && t == ir.Mask(a.Lanes) && ins.Bits == a.LaneBits && ins.Imm <= uint64(ir.FloatUnorderedEqual)
	case ir.OpVMaskVector:
		ok = t.Kind == ir.VectorKind && input(ins.A) == ir.Mask(t.Lanes)
	case ir.OpVReinterpret:
		a := input(ins.A)
		ok = t.Kind == ir.VectorKind && a.Kind == ir.VectorKind && a.Bits() == t.Bits()
	case ir.OpVNarrowSigned, ir.OpVNarrowUnsigned:
		a := input(ins.A)
		ok = t.Kind == ir.VectorKind && t.LaneBits <= 32 && t.Lanes%2 == 0 && a == ir.Vec(t.Lanes/2, 2*t.LaneBits) && input(ins.B) == a
	case ir.OpShiftLeftBy, ir.OpShiftRightBy, ir.OpShiftRightArithmeticBy, ir.OpRotateLeftBy, ir.OpRotateRightBy:
		b := input(ins.B)
		ok = t.Kind == ir.VectorKind && input(ins.A) == t && (b == t || checkIntegerScalar(b))
	default:
		ok = false
	}
	if !ok {
		return bad()
	}
	return nil
}

// stepRule is ir's controlStepFieldRule for a segment's step.
func stepRule(step *ir.ControlStep) string {
	unset := func(label int) bool { return label == 0 || label == -1 }
	switch {
	case step.Term != ir.TermSwitch && (step.Selector != 0 || len(step.Cases) != 0):
		return "switch-only fields on non-switch terminator"
	case step.Term == ir.TermSwitch && !unset(step.Result):
		return "Result on switch"
	case step.Term != ir.TermBranch && step.Term != ir.TermAccess && (step.Predicate != nil || len(step.Values) != 0 || len(step.OtherArgs) != 0 || !unset(step.Other)):
		return "branch-only fields on non-branch terminator"
	case step.Term == ir.TermReturn && (len(step.Args) != 0 || !unset(step.To)):
		return "edge fields on return"
	case step.Term == ir.TermTailCall && (len(step.Args) == 0 || !unset(step.To)):
		return "tail call without a target, or with an edge"
	case step.Term == ir.TermResume && (len(step.Args) != 3 || !unset(step.To) || !unset(step.Result)):
		return "resume without exactly a record, a value and a key, or with an edge or a Result"
	case step.Term != ir.TermReturn && len(step.ResultParts) != 0:
		return "ResultParts on non-return terminator"
	case step.Term == ir.TermAccess && (step.Predicate != nil || len(step.Values) != 0 || !unset(step.Result)):
		return "predicate or Result on an access step"
	}
	return ""
}

// step checks the step of block b, whose code has parameters OpParams.
func (c *streamChecker) step(step *ir.ControlStep, b int32, parameters int) error {
	if step.Term > ir.TermAccess {
		return checkInvalid(-1, 0, "segment %d does not end with a jump, branch, return, switch, tail call, resume or access", b)
	}
	work, err := c.predicateWork(step.Predicate)
	if err != nil {
		return err
	}
	if c.predicates += work + len(step.Cases); c.predicates > ir.MaxPredicateNodes {
		return predicateLimitError("program")
	}
	if step.Arity != parameters {
		return checkInvalid(-1, 0, "segment %d: arity %d differs from segment parameter count %d", b, step.Arity, parameters)
	}
	value := func(id int, what string) error {
		if step.Term != ir.TermReturn {
			if err := c.checkResult(id); err != nil {
				return err
			}
		}
		if err := c.available(id, -1, b); err != nil {
			return err
		}
		if !c.val(id).value() {
			return checkInvalid(-1, 0, "segment %d: %s %d references non-value opcode %s", b, what, id, c.val(id).op)
		}
		return nil
	}
	switch step.Term {
	case ir.TermBranch:
		if step.Predicate == nil {
			return checkInvalid(-1, 0, "segment %d: predicate node 0: missing predicate", b)
		}
		if err := c.predicate(step, b); err != nil {
			return err
		}
	case ir.TermSwitch:
		if len(step.Cases) == 0 {
			return checkInvalid(-1, 0, "segment %d: switch has no cases", b)
		}
		if err := value(step.Selector, "Selector"); err != nil {
			return err
		}
		if t := c.val(step.Selector).valueType(); !checkIntegerScalar(t) {
			return checkInvalid(step.Selector, 0, "segment %d: switch selector must be a scalar of at most 64 bits or native", b)
		}
	}
	if step.Term == ir.TermReturn && c.resultless() {
		if step.Result != -1 || len(step.ResultParts) != 0 {
			return checkInvalid(-1, 0, "segment %d: a return of value %d does not match the 0 result words of Signature (a function without a result)", b, step.Result)
		}
	} else if step.Term == ir.TermBranch || step.Term == ir.TermReturn {
		if err := value(step.Result, "Result"); err != nil {
			return err
		}
	}
	if len(step.ResultParts) != 0 {
		if step.Term != ir.TermReturn || len(step.ResultParts) < 2 || len(step.ResultParts) > 32 || step.ResultParts[0] != step.Result {
			return checkInvalid(-1, 0, "segment %d: ResultParts must be 2 to 32 values starting with Result on a return", b)
		}
		for _, id := range step.ResultParts {
			if err := value(id, "ResultParts operand"); err != nil {
				return err
			}
			if t := c.val(id).valueType(); !checkIntegerScalar(t) {
				return checkInvalid(-1, 0, "segment %d: ResultParts operand %d must be a scalar of at most 64 bits or native", b, id)
			}
		}
	}
	for f, ids := range [3][]int{step.Values, step.Args, step.OtherArgs} {
		for _, id := range ids {
			if err := value(id, [3]string{"Values", "Args", "OtherArgs"}[f]); err != nil {
				return err
			}
		}
	}
	edge := func(label int, args []int) error {
		if label < 0 || label > maxStreamLabel {
			return checkInvalid(-1, 0, "segment %d: jump target %d out of range", b, label)
		}
		start := int32(len(c.ints))
		for _, a := range args {
			c.ints = append(c.ints, int32(a))
		}
		c.edges = append(c.edges, checkEdge{label: int32(label), block: b, args: start, n: int32(len(args))})
		return nil
	}
	switch step.Term {
	case ir.TermReturn:
		if c.resultless() {
			break
		}
		if c.val(step.Result).valueType().Kind != ir.ScalarKind {
			return checkInvalid(step.Result, 0, "segment %d: returned value must be a scalar", b)
		}
		values := step.ResultParts
		if len(values) == 0 {
			values = []int{step.Result}
		}
		if err := c.checkReturnedValues(values); err != nil {
			return err
		}
		if c.returnCount != 0 && len(values) != c.returnCount {
			return checkInvalid(-1, 0, "segment %d: returns %d values where an earlier return returns %d; every return returns as many", b, len(values), c.returnCount)
		}
		// A result word is native in every return or in none.
		first := c.returnCount == 0
		for k, id := range values {
			native := c.val(id).width == ir.NativeWidth
			if first {
				c.returnNative = append(c.returnNative, native)
			} else if c.returnNative[k] != native {
				return checkInvalid(-1, 0, "segment %d: result %d is native in one return and of a fixed width in another", b, k)
			}
		}
		c.returnCount = len(values)
	case ir.TermTailCall:
		if t := c.val(step.Args[0]).valueType(); t.Kind != ir.ScalarKind || !checkAddressWidth(t.LaneBits) {
			return checkInvalid(-1, 0, "segment %d: tail call target %d must be a 32-bit, 64-bit or native scalar", b, step.Args[0])
		}
		for _, id := range step.Args[1:] {
			if t := c.val(id).valueType(); !checkIntegerScalar(t) {
				return checkInvalid(-1, 0, "segment %d: tail call argument %d must be a scalar of at most 64 bits or native", b, id)
			}
		}
		c.tails = true
	case ir.TermResume:
		if err := c.resume(step, b); err != nil {
			return err
		}
	case ir.TermJump:
		return edge(step.To, step.Args)
	case ir.TermBranch, ir.TermAccess:
		if err := edge(step.To, step.Args); err != nil {
			return err
		}
		if err := edge(step.Other, step.OtherArgs); err != nil {
			return err
		}
		if step.Term == ir.TermAccess {
			c.accesses = append(c.accesses, checkAccess{block: b, value: int32(step.End - 1), to: int32(step.To), other: int32(step.Other)})
		}
	case ir.TermSwitch:
		if err := edge(step.To, step.Args); err != nil {
			return err
		}
		for _, l := range step.Cases {
			if err := edge(l, step.Args); err != nil {
				return err
			}
		}
	}
	return nil
}

// predicateWork is ir's predicateWork: it rejects malformed predicates and
// returns the expanded work.
func (c *streamChecker) predicateWork(root *ir.PredicateExpr) (int, error) {
	bad := func(index int, rule string) (int, error) {
		return 0, checkInvalid(-1, 0, "predicate node %d: %s", index, rule)
	}
	if root == nil {
		return 0, nil
	}
	if root.Kind == ir.PredicateCompare {
		if root.Left != nil || root.Right != nil {
			return bad(0, "comparison has children")
		}
		return 1, nil
	}
	if c.state == nil {
		c.state, c.sizes = map[*ir.PredicateExpr]uint8{}, map[*ir.PredicateExpr]int{}
	}
	clear(c.state)
	clear(c.sizes)
	type frame struct {
		node  *ir.PredicateExpr
		done  bool
		index int
	}
	work := []frame{{node: root}}
	next := 0
	for len(work) != 0 {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		n := f.node
		if !f.done && n != nil && c.state[n] == 2 {
			continue
		}
		if !f.done {
			f.index = next
			next++
		}
		if n == nil {
			return bad(f.index, "missing child")
		}
		if f.done {
			nodes := 1
			if n.Kind != ir.PredicateCompare {
				nodes += c.sizes[n.Left]
				if n.Kind != ir.PredicateNot {
					nodes += c.sizes[n.Right]
				}
			}
			if nodes > ir.MaxPredicateNodes {
				return 0, predicateLimitError("program")
			}
			c.sizes[n], c.state[n] = nodes, 2
			continue
		}
		if c.state[n] == 1 {
			return bad(f.index, "cycle")
		}
		if c.state[n] == 2 {
			continue
		}
		c.state[n] = 1
		work = append(work, frame{node: n, done: true, index: f.index})
		switch n.Kind {
		case ir.PredicateCompare:
			if n.Left != nil || n.Right != nil {
				return bad(f.index, "comparison has children")
			}
		case ir.PredicateNot:
			if n.Right != nil {
				return bad(f.index, "not has a right child")
			}
			work = append(work, frame{node: n.Left})
		case ir.PredicateAnd, ir.PredicateOr:
			work = append(work, frame{node: n.Right}, frame{node: n.Left})
		default:
			return bad(f.index, "unknown predicate kind")
		}
	}
	return c.sizes[root], nil
}

// predicate is ir's validatePredicate for the branch of block b, whose
// predicate predicateWork accepted.
func (c *streamChecker) predicate(step *ir.ControlStep, b int32) error {
	listed := func(id int) bool { return slices.Contains(step.Values, id) }
	var members map[int]bool
	if len(step.Values) > 8 {
		members = make(map[int]bool, len(step.Values))
		for _, id := range step.Values {
			members[id] = true
		}
		listed = func(id int) bool { return members[id] }
	}
	compare := func(node *ir.PredicateExpr) error {
		bad := func(rule string) error { return checkInvalid(-1, 0, "segment %d: predicate: %s", b, rule) }
		if node.Condition > ir.BranchAbove {
			return bad("unknown comparison condition")
		}
		operands := [3]int{node.Value, node.Other, node.Anchor}
		for i, id := range operands {
			if i == 1 && !node.WithValue || i == 2 && !node.HasAnchor {
				continue
			}
			if err := c.input(id, -1, b); err != nil {
				return err
			}
			if !listed(id) {
				return bad(fmt.Sprintf("operand %d missing from step.Values", id))
			}
			if !c.val(id).value() {
				return bad(fmt.Sprintf("operand %d references non-value opcode %s", id, c.val(id).op))
			}
		}
		left := c.val(node.Value).valueType()
		if !checkIntegerScalar(left) || node.WithValue && c.val(node.Other).valueType() != left || node.HasAnchor && c.val(node.Anchor).valueType().Kind != ir.ScalarKind {
			return bad("incompatible operand types")
		}
		unsigned := node.Condition == ir.BranchEqual || node.Condition == ir.BranchNotEqual || node.Condition >= ir.BranchBelow
		if !node.WithValue && unsigned && left.LaneBits < 64 && uint64(node.Immediate) >= uint64(1)<<left.LaneBits {
			return bad(fmt.Sprintf("immediate %d is outside the %d-bit operand's range", node.Immediate, left.LaneBits))
		}
		return nil
	}
	root := step.Predicate
	if root.Kind == ir.PredicateCompare {
		return compare(root)
	}
	// predicateWork left every node of the DAG in state.
	for node := range c.state {
		if node.Kind == ir.PredicateCompare {
			if err := compare(node); err != nil {
				return err
			}
		}
	}
	return nil
}

// finish checks the rules that span segments once the function is
// complete.
func (c *streamChecker) finish() error {
	n := c.n
	if c.segments == 0 || n == 0 {
		return checkInvalid(-1, 0, "program needs a nonnegative arity, instructions, and a Result in range")
	}
	if c.paramTypes != 0 && c.paramTypes != c.params {
		return checkInvalid(-1, 0, "ParameterTypes has %d entries for arity %d", c.paramTypes, c.params)
	}
	for _, k := range c.waiting {
		if err := c.declared(int(k)); err != nil {
			return err
		}
	}
	if len(c.pending) != 0 {
		return checkInvalid(-1, 0, "Var %d: declaration runs past the program", c.pending[0].variable)
	}
	if len(c.stack) != 1 {
		return checkInvalid(-1, 0, "scope entered without a matching leave")
	}
	if len(c.unmarkedExits) != 0 {
		if err := c.unmarkedParents(); err != nil {
			return err
		}
	}
	if err := c.captures(); err != nil {
		return err
	}
	if c.segments == 1 && !c.firstLabels {
		switch c.blocks[0].term {
		case ir.TermReturn:
			return c.finishSingle()
		case ir.TermTailCall, ir.TermResume:
		default:
			return checkInvalid(-1, 0, "a function of one segment must return")
		}
	}
	// Only explicit labels can be targeted by incoming edges.
	if len(c.over.entries) != 0 {
		if err := c.over.complete(&c.binding, &c.bindScope); err != nil {
			return err
		}
	}
	bound := len(c.binding)
	labels := bound
	entry := c.entryLabel
	if !c.firstLabels {
		entry = labels
		labels++
		c.binding = append(c.binding, 1)
		c.bindScope = append(c.bindScope, 0)
	}
	for l := 0; l < labels; l++ {
		if c.binding[l] == 0 {
			return fmt.Errorf("label %d is unbound: %w", l, ErrInvalidFunction)
		}
	}
	types, err := c.labelTypes(labels)
	if err != nil {
		return err
	}
	// Labels of one block share its parameters; OpLabelParam reads them.
	for b := range c.blocks {
		blk := &c.blocks[b]
		ls := c.ints[blk.labels : blk.labels+blk.nLabels]
		if b == 0 && !c.firstLabels {
			ls = []int32{int32(entry)}
		}
		for k := 1; k < len(ls); k++ {
			if !slices.Equal(types[ls[k]], types[ls[k-1]]) {
				return checkInvalid(-1, 0, "label %d is bound to the same block as an earlier label with different parameters", ls[k])
			}
		}
	}
	for _, p := range c.lparams {
		blk := &c.blocks[p.block]
		t := types[c.ints[blk.labels+blk.nLabels-1]]
		if int(p.imm) >= len(t) || t[p.imm] != p.typ {
			return checkInvalid(-1, ir.OpLabelParam, "label parameter %d disagrees with the label's ParamTypes", p.imm)
		}
	}
	block := func(l int32) int32 { return c.binding[l] - 1 }
	incoming := make([]int, len(c.blocks))
	for _, e := range c.edges {
		l := e.label
		if l < 0 || int(l) >= bound {
			return checkInvalid(-1, 0, "segment %d: jump target %d out of range", e.block, l)
		}
		if len(c.vars) > 0 && c.bindScope[l] != c.blocks[e.block].endScope {
			return checkInvalid(-1, 0, "segment %d: branch to label %d leaves its scope", e.block, l)
		}
		if int(e.n) != len(types[l]) {
			return checkInvalid(-1, 0, "segment %d: edge to label %d passes %d arguments for %d parameters", e.block, l, e.n, len(types[l]))
		}
		for i, a := range c.ints[e.args : e.args+e.n] {
			if c.val(int(a)).valueType() != types[l][i] {
				return checkInvalid(-1, 0, "segment %d: edge to label %d parameter %d has incompatible Type", e.block, l, i)
			}
		}
		incoming[block(l)]++
	}
	if c.tails && c.returnCount > 1 {
		return checkInvalid(-1, 0, "a program with a tail call returns a scalar, not ResultParts")
	}
	for l := 0; l < labels; l++ {
		if len(types[l]) > 0 && l == entry {
			return checkInvalid(-1, 0, "entry label %d cannot take %d incoming parameters", l, len(types[l]))
		}
		if len(types[l]) > 0 && incoming[block(int32(l))] == 0 {
			return checkInvalid(-1, 0, "label %d has %d parameters but no incoming edge", l, len(types[l]))
		}
	}
	if c.params > 0 && incoming[0] != 0 {
		return checkInvalid(-1, 0, "an edge enters the entry block, which reads the %d entry parameters", c.params)
	}
	if err := c.faultEdges(block, incoming); err != nil {
		return err
	}
	return c.dominance(labels)
}

// checkFaultingAccess is ir's faultingAccess: o may end a TermAccess
// segment.
func checkFaultingAccess(o ir.Opcode) bool {
	switch o {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64, ir.OpVLoad, ir.OpVStore,
		ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
		return true
	}
	return false
}

// faultEdges checks, as ir's Validate, that each access step's
// continuation is entered by that step alone and is not the entry, and
// that only fault edges enter a block that reads OpFaultAddress; incoming
// counts the edges into each block.
func (c *streamChecker) faultEdges(block func(int32) int32, incoming []int) error {
	for _, a := range c.accesses {
		if to := block(a.to); incoming[to] != 1 || to == block(a.other) || to == 0 {
			return checkInvalid(-1, 0, "segment %d: an access step's continuation label %d must have no other incoming edge and not be the entry", a.block, a.to)
		}
	}
	if len(c.faultReads) == 0 {
		return nil
	}
	faults := make([]int, len(incoming))
	for _, a := range c.accesses {
		faults[block(a.other)]++
	}
	for _, b := range c.faultReads {
		if incoming[b] != faults[b] {
			return checkInvalid(-1, 0, "block %d reads OpFaultAddress but an edge other than a fault edge enters it", b)
		}
	}
	return nil
}

// resultless reports whether the entry Signature lists empty Results: the
// function has no result, and its returns name no value.
func (c *streamChecker) resultless() bool {
	return c.sig.Results != nil && len(c.sig.Results) == 0
}

// checkReturnSignature compares validated result IDs with the entry signature.
// A nil result list leaves the signature implicit. An empty list is explicit.
func (c *streamChecker) checkReturnSignature(values []int) error {
	results := c.sig.Results
	if results == nil {
		return nil
	}
	if len(values) != len(results) {
		return checkInvalid(-1, 0, "a return of %d values does not match the %d result words of Signature", len(values), len(results))
	}
	for k, id := range values {
		if c.val(id).width != results[k].Bits {
			return checkInvalid(-1, 0, "returned value %d's width differs from the %d-bit result word %d of Signature", id, results[k].Bits, k)
		}
	}
	return nil
}

// finishSingle checks a function of one returning segment, which has no
// control: its step gives only the Result.
func (c *streamChecker) finishSingle() error {
	n := c.n
	r := c.result
	if c.resultless() {
		// step checked that the return names no value.
		return nil
	}
	if r < 0 || r >= n || !c.val(r).value() {
		return checkInvalid(-1, 0, "Result %d must produce a value", r)
	}
	if parts := c.parts; len(parts) != 0 {
		if len(parts) < 2 || len(parts) > 32 || parts[0] != r {
			return checkInvalid(-1, 0, "ResultParts must be 2 to 32 values starting with Result, outside control flow")
		}
		for _, id := range parts {
			if id < 0 || id >= n || !c.val(id).value() {
				return checkInvalid(-1, 0, "ResultParts operand %d must be a value in range", id)
			}
			if t := c.val(id).valueType(); !checkIntegerScalar(t) {
				return checkInvalid(id, 0, "ResultParts operand must be a scalar of at most 64 bits or native")
			}
		}
	}
	if c.val(r).valueType().Kind != ir.ScalarKind {
		return checkInvalid(r, 0, "program Result must be a scalar")
	}
	values := c.parts
	if len(values) == 0 {
		values = []int{r}
	}
	return c.checkReturnedValues(values)
}

func (c *streamChecker) checkReturnedValues(values []int) error {
	if err := c.checkReturnSignature(values); err != nil {
		return err
	}
	for _, id := range values {
		if err := c.checkResult(id); err != nil {
			return err
		}
	}
	return nil
}

// labelTypes derives each label's parameter types as the recorder does
// (segmentRecorder.program) and checks them as ir checks Control's tables.
func (c *streamChecker) labelTypes(labels int) ([][]ir.Type, error) {
	types := make([][]ir.Type, labels)
	known := make([][]bool, labels)
	set := func(l, i int, t ir.Type, force bool) {
		for len(types[l]) <= i {
			types[l] = append(types[l], ir.Type{})
			known[l] = append(known[l], false)
		}
		if force || !known[l][i] {
			types[l][i], known[l][i] = t, true
		}
	}
	for _, p := range c.lparams {
		blk := &c.blocks[p.block]
		for _, l := range c.ints[blk.labels : blk.labels+blk.nLabels] {
			set(int(l), int(p.imm), p.typ, true)
		}
	}
	for _, e := range c.edges {
		l := int(e.label)
		if l < 0 || l >= labels {
			continue
		}
		for i, a := range c.ints[e.args : e.args+e.n] {
			set(l, i, c.val(int(a)).valueType(), false)
		}
	}
	for l := range types {
		for i, t := range types[l] {
			bits := t.LaneBits
			if t.Kind == ir.MaskKind {
				bits = 64
			}
			if bits != 8 && bits != 16 && bits != 32 && bits != 64 && bits != ir.NativeWidth {
				return nil, checkInvalid(-1, 0, "label %d: parameter width %d is not 8, 16, 32, 64 or NativeWidth", l, bits)
			}
			if !t.Valid() {
				return nil, checkInvalid(-1, 0, "label %d parameter %d: ParamBits disagrees with ParamTypes", l, i)
			}
		}
	}
	return types, nil
}

// captures checks each scope entry's Args against its immutable Vars, with
// those a later segment declares appended, as the recorder appends them.
func (c *streamChecker) captures() error {
	if len(c.scopes) == 1 {
		return nil
	}
	// want[k] lists the initial values of scope k's immutable Vars, and
	// extra[k] those the recorder appends to its entry, in Var order.
	want := make([][]int32, len(c.scopes))
	extra := make([][]int32, len(c.scopes))
	for v := range c.vars {
		cv := &c.vars[v]
		if !cv.v.Immutable {
			continue
		}
		if k := c.scopeIndex(cv.v.Region); k > 0 {
			want[k] = append(want[k], c.initial(v)...)
		}
		// The scope entered at the Var's declaration, if any.
		k, found := slices.BinarySearchFunc(c.scopes[1:], cv.v.Declaration, func(s checkScope, pos int) int { return s.enter - pos })
		if found && int(cv.segment) > c.blockOf(cv.v.Declaration) {
			extra[k+1] = append(extra[k+1], c.initial(v)...)
		}
	}
	for k := 1; k < len(c.scopes); k++ {
		s := &c.scopes[k]
		args := c.ints[s.args : s.args+s.nArgs]
		if len(args)+len(extra[k]) != len(want[k]) {
			return checkInvalid(s.enter, ir.OpScopeEnter, "scope entry captures %d values; its immutable Vars need %d", len(args)+len(extra[k]), len(want[k]))
		}
		for i, x := range want[k] {
			g := int32(-1)
			if i < len(args) {
				g = args[i]
			} else {
				g = extra[k][i-len(args)]
			}
			if g != x {
				return checkInvalid(s.enter, ir.OpScopeEnter, "scope entry capture %d is %d; its immutable Var needs %d", i, g, x)
			}
		}
	}
	return nil
}

// dominance checks that each use of a value from an earlier block is in a
// block the definition's block dominates (unreachable blocks are dominated
// by every block).
func (c *streamChecker) dominance(labels int) error {
	if len(c.uses) == 0 {
		return nil
	}
	nb := len(c.blocks)
	succ := make([][]int32, nb)
	for _, e := range c.edges {
		succ[e.block] = append(succ[e.block], c.binding[e.label]-1)
	}
	// Reverse postorder from the entry.
	order := make([]int32, 0, nb)
	rpo := make([]int32, nb)
	for i := range rpo {
		rpo[i] = -1
	}
	type frame struct{ b, next int32 }
	seen := make([]bool, nb)
	stack := []frame{{0, 0}}
	seen[0] = true
	for len(stack) != 0 {
		f := &stack[len(stack)-1]
		if int(f.next) < len(succ[f.b]) {
			s := succ[f.b][f.next]
			f.next++
			if !seen[s] {
				seen[s] = true
				stack = append(stack, frame{s, 0})
			}
			continue
		}
		order = append(order, f.b)
		stack = stack[:len(stack)-1]
	}
	slices.Reverse(order)
	for i, b := range order {
		rpo[b] = int32(i)
	}
	preds := make([][]int32, nb)
	for b := range succ {
		for _, s := range succ[b] {
			preds[s] = append(preds[s], int32(b))
		}
	}
	idom := make([]int32, nb)
	for i := range idom {
		idom[i] = -1
	}
	idom[0] = 0
	for changed := true; changed; {
		changed = false
		for _, b := range order[1:] {
			d := int32(-1)
			for _, p := range preds[b] {
				if idom[p] < 0 {
					continue
				}
				if d < 0 {
					d = p
					continue
				}
				x, y := p, d
				for x != y {
					for rpo[x] > rpo[y] {
						x = idom[x]
					}
					for rpo[y] > rpo[x] {
						y = idom[y]
					}
				}
				d = x
			}
			if d != idom[b] {
				idom[b], changed = d, true
			}
		}
	}
	dominates := func(a, b int32) bool {
		if a == b || rpo[b] < 0 {
			return true
		}
		if rpo[a] < 0 {
			return false
		}
		for b != 0 && b != a {
			b = idom[b]
		}
		return b == a
	}
	// An access's value is defined on its normal edge, at the start of
	// its continuation's block.
	var accessTo map[int32]int32
	for _, a := range c.accesses {
		if accessTo == nil {
			accessTo = make(map[int32]int32, len(c.accesses))
		}
		accessTo[a.value] = c.binding[a.to] - 1
	}
	for _, u := range c.uses {
		def := int32(c.blockOf(int(u.value)))
		if accessTo != nil {
			if to, ok := accessTo[u.value]; ok {
				def = to
			}
		}
		if dominates(def, u.block) {
			continue
		}
		if u.at >= 0 {
			return checkInvalid(int(u.at), 0, "input %d is defined in a block that does not dominate this one", u.value)
		}
		return checkInvalid(-1, 0, "segment %d: operand %d is defined in a block that does not dominate this one", u.block, u.value)
	}
	return nil
}

// checkpoint is ir's validateCheckpoint: OpCheckpoint takes the record in A
// and the key in B and returns a value of their width; OpCheckpointStart
// takes the record, the stack top, the entry and the key in Args and has no
// width or type. Every operand is a scalar of one width, 32 or 64 bits, and
// the key is not an OpConst.
func (c *streamChecker) checkpoint(index int, ins *ir.Instruction, width uint8) error {
	o := ins.Op
	operands := [2]int{ins.A, ins.B}
	ids := operands[:]
	if o == ir.OpCheckpointStart {
		if ins.Bits != 0 || ins.Type != (ir.Type{}) {
			return checkInvalid(index, o, "CheckpointStart has no width or type")
		}
		if len(ins.Args) != 4 {
			return checkInvalid(index, o, "CheckpointStart takes a record, a stack top, an entry and a key, not %d operands", len(ins.Args))
		}
		ids = ins.Args
		if id := ins.Args[0]; id >= 0 && id < index {
			width = c.val(id).width
		}
	}
	if !checkAddressWidth(width) {
		return checkInvalid(index, o, "%v needs the pointer width, native, 32 or 64 bits, not %d", o, width)
	}
	for _, id := range ids {
		if id < 0 || id >= index || !c.val(id).value() {
			return checkInvalid(index, o, "%v operand %d is not a preceding value", o, id)
		}
		if t := c.val(id).valueType(); t.Kind != ir.ScalarKind || t.LaneBits != width {
			return checkInvalid(index, o, "%v operand %d must be a %d-bit scalar, as every operand", o, id, width)
		}
	}
	if key := ids[len(ids)-1]; c.val(key).op == ir.OpConst {
		return checkInvalid(index, o, "%v key %d is a compile-time constant", o, key)
	}
	return nil
}

// storePointer is ir's validateStorePointer: a width of 64 bits and no
// Type, A a preceding 32- or 64-bit scalar address and B a preceding 64-bit
// scalar.
func (c *streamChecker) storePointer(index int, ins *ir.Instruction, width uint8) error {
	o := ins.Op
	if width != 64 || ins.Type != (ir.Type{}) {
		return checkInvalid(index, o, "StorePointer has Bits 64 and no type")
	}
	if id := ins.A; id < 0 || id >= index || !c.val(id).value() {
		return checkInvalid(index, o, "StorePointer needs a preceding address")
	}
	if t := c.val(ins.A).valueType(); t.Kind != ir.ScalarKind || !checkAddressWidth(t.LaneBits) {
		return checkInvalid(index, o, "StorePointer needs a 32- or 64-bit scalar address")
	}
	if id := ins.B; id < 0 || id >= index || !c.val(id).value() {
		return checkInvalid(index, o, "StorePointer needs a preceding value")
	}
	if t := c.val(ins.B).valueType(); t.Kind != ir.ScalarKind || t.LaneBits != 64 && t.LaneBits != ir.NativeWidth {
		return checkInvalid(index, o, "StorePointer needs a 64-bit scalar value")
	}
	return nil
}

// resume is ir's validateResume for the TermResume step of block b: the
// record, the value and the key are scalars of one width, 32 or 64 bits, and
// the key is not an OpConst.
func (c *streamChecker) resume(step *ir.ControlStep, b int32) error {
	width := c.val(step.Args[0]).valueType().LaneBits
	if !checkAddressWidth(width) {
		return checkInvalid(-1, 0, "segment %d: resume record %d must be a 32- or 64-bit scalar", b, step.Args[0])
	}
	for _, id := range step.Args {
		if t := c.val(id).valueType(); t.Kind != ir.ScalarKind || t.LaneBits != width {
			return checkInvalid(-1, 0, "segment %d: resume operand %d must be a %d-bit scalar, as the record", b, id, width)
		}
	}
	if key := step.Args[2]; c.val(key).op == ir.OpConst {
		return checkInvalid(key, 0, "segment %d: resume key is a compile-time constant", b)
	}
	return nil
}

// checkSegmentSignature is ir's validateEntrySignature for the first
// segment, which holds every OpParam, and its Signature's result words; the
// returns are checked as they arrive (step). A later segment lists no
// Signature (begin).
func checkSegmentSignature(seg *ir.Segment) error {
	sig := seg.Signature
	if sig.Params != nil {
		n := 0
		for i := range seg.Code {
			ins := &seg.Code[i]
			if ins.Op != ir.OpParam {
				continue
			}
			width := ins.Bits
			if width == 0 {
				width = 64
			}
			if ins.Type.Kind == ir.VectorKind {
				width = 0
			}
			if n >= len(sig.Params) || !validIRWord(sig.Params[n]) || sig.Params[n].Bits != width {
				return checkInvalid(-1, 0, "Signature parameter %d does not describe a %d-bit parameter", n, width)
			}
			if n < len(seg.ParameterTypes) && seg.ParameterTypes[n] != nil && sig.Params[n].Kind != abi.WordPointer {
				return checkInvalid(-1, 0, "Signature parameter %d has a ParameterTypes entry but is not a WordPointer", n)
			}
			n++
		}
		if n != len(sig.Params) {
			return checkInvalid(-1, 0, "Signature lists %d parameter words for %d parameters", len(sig.Params), n)
		}
	}
	if len(sig.Results) > 32 {
		return checkInvalid(-1, 0, "Signature lists %d result words; a function returns at most 32", len(sig.Results))
	}
	for i, w := range sig.Results {
		if !validIRWord(w) {
			return checkInvalid(-1, 0, "Signature result %d (kind %d, %d bits) is not a valid word", i, w.Kind, w.Bits)
		}
	}
	return nil
}

// callResult checks instruction index (ins, of width) where the OpCallResult
// projCall's next result needs, or an OpCallResult: ir's validateCallResult
// and the converse rule of validateCallSignature, that every further result
// of a call has its projection directly after it.
func (c *streamChecker) callResult(index int, ins *ir.Instruction, width uint8) error {
	if c.projCall < 0 {
		return checkInvalid(index, ins.Op, "call result %d does not directly follow its call %d and the call's earlier results", ins.Imm, ins.A)
	}
	call, k := c.projCall, c.projNext
	if ins.Op != ir.OpCallResult || ins.A != call || ins.Imm != uint64(k) {
		c.projCall = -1
		return checkInvalid(call, 0, "call result %d has no OpCallResult at %d, directly after the call and its earlier results", k, call+k)
	}
	if w := c.projResults[k]; w.Bits != width || ins.Type != (ir.Type{}) && ins.Type != ir.Scalar(w.Bits) {
		c.projCall = -1
		return checkInvalid(index, ins.Op, "call result %d has %d bits; the call's Signature lists %d", k, width, w.Bits)
	}
	if c.projNext++; c.projNext == len(c.projResults) {
		c.projCall, c.projResults = -1, nil
	}
	return nil
}

// integerPairWords reports whether words are the two 64-bit WordUnsigned
// halves of a 128-bit integer.
func integerPairWords(words []abi.Word) bool {
	return len(words) == 2 && words[0] == abi.Word{Bits: 64} && words[1] == abi.Word{Bits: 64}
}

// faultAddress is ir's validateFaultAddress for OpFaultAddress ins at index
// of block b; finish checks the edges into b.
func (c *streamChecker) faultAddress(index int, ins *ir.Instruction, width uint8, b int32) error {
	o := ins.Op
	if ins.Type != (ir.Type{}) && ins.Type != (ir.Type{Kind: ir.ScalarKind, Lanes: 1, LaneBits: width}) {
		return checkInvalid(index, o, "Type disagrees with the scalar width")
	}
	if !checkAddressWidth(width) {
		return checkInvalid(index, o, "OpFaultAddress needs the pointer width, native, 32 or 64 bits, not %d", width)
	}
	if b == 0 {
		return checkInvalid(index, o, "OpFaultAddress outside a block that fault edges enter")
	}
	for k := int(c.blocks[b].start); k < index; k++ {
		if c.val(k).op != ir.OpLabelParam {
			return checkInvalid(index, o, "OpFaultAddress must be its block's first instruction after its label parameters")
		}
	}
	c.faultReads = append(c.faultReads, b)
	return nil
}
