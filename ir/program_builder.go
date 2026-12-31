package ir

import (
	"errors"
	"fmt"
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

// Block identifies a block of a ProgramBuilder.
type Block int

// ProgramBuilder appends IR for front ends that emit it directly, in SSA
// style. Blocks take parameters, which incoming edges supply, and a value is
// usable in every block its definition dominates. Instructions can be
// appended to any unterminated block in any order.
//
// Every appended instruction gets an ID, which its operands, edge arguments
// and predicates use. IDs are the builder's own: Seal lays the reachable
// blocks out in reverse postorder and renumbers the instructions, so the
// SealedProgram's indices differ. A *ValidationError from Seal carries the
// builder's ID in Index.
//
// Methods check their arguments as they go. The first error is kept and
// returned by Seal; methods called after it do nothing and return -1 where
// they return an ID. A ProgramBuilder is not safe for concurrent use.
type ProgramBuilder struct {
	blocks []builderBlock
	owner  []instructionRef // the block and position of each ID
	err    error
	sealed bool
	vars   []builderVar
	// sig collects the parameter words Param declares and the result words
	// Results declares (nil until it is called).
	sig abi.Signature
}

// builderVar is a root-scope Var: its type, the ID of its first
// declaration set, and its initial values.
type builderVar struct {
	t           Type
	declaration int
	initial     []int
}

type instructionRef struct{ block, index int }

type builderBlock struct {
	params []int // IDs of the block's parameters
	code   []Instruction
	ids    []int // ID of each instruction in code
	term   ControlTerm
	done   bool
	to     [2]Block
	args   [2][]int
	pred   *PredicateExpr
	result []int
	// selector and cases are a TermSwitch's; to[0] is its default.
	selector int
	cases    []Block
}

// NewProgramBuilder returns a builder holding an empty entry block.
func NewProgramBuilder() *ProgramBuilder {
	return &ProgramBuilder{blocks: make([]builderBlock, 1)}
}

// Entry returns the entry block, where execution starts. It takes no block
// parameters; Param declares the function's parameters there.
func (pb *ProgramBuilder) Entry() Block { return 0 }

func (pb *ProgramBuilder) fail(format string, args ...any) {
	if pb.err == nil {
		pb.err = fmt.Errorf("ProgramBuilder: "+format+": %w", append(args, ErrInvalidProgram)...)
	}
}

func (pb *ProgramBuilder) open(b Block) *builderBlock {
	switch {
	case pb.err != nil:
		return nil
	case pb.sealed:
		pb.fail("already sealed")
	case b < 0 || int(b) >= len(pb.blocks):
		pb.fail("unknown block %d", b)
	case pb.blocks[b].done:
		pb.fail("block %d is already terminated", b)
	default:
		return &pb.blocks[b]
	}
	return nil
}

func (pb *ProgramBuilder) add(b Block, block *builderBlock, ins Instruction) int {
	id := len(pb.owner)
	pb.owner = append(pb.owner, instructionRef{int(b), len(block.code)})
	block.code = append(block.code, ins)
	block.ids = append(block.ids, id)
	return id
}

// value reports whether id names an instruction that produces a value.
func (pb *ProgramBuilder) value(id int) bool {
	if id < 0 || id >= len(pb.owner) {
		return false
	}
	ref := pb.owner[id]
	return pb.blocks[ref.block].code[ref.index].Op.ProducesValue()
}

func (pb *ProgramBuilder) checkValues(what string, ids []int) bool {
	for _, id := range ids {
		if !pb.value(id) {
			pb.fail("%s: %d is not a value", what, id)
			return false
		}
	}
	return true
}

// Param appends a function parameter described by w to the entry block and
// returns its ID, a w.Bits-wide scalar. Parameters are numbered in the order
// Param declares them; the program's Signature lists their words.
func (pb *ProgramBuilder) Param(entry Block, w abi.Word) int {
	block := pb.open(entry)
	if block == nil {
		return -1
	}
	if entry != pb.Entry() || !validWord(w) {
		pb.fail("Param needs the entry block and a valid word")
		return -1
	}
	pb.sig.Params = append(pb.sig.Params, w)
	return pb.add(entry, block, Instruction{Op: OpParam, Bits: w.Bits})
}

// Results declares the words every return of the program returns. Without
// it, each returned value is a WordUnsigned word of its width. With no
// words, the function has no result: each Return names no value.
func (pb *ProgramBuilder) Results(words ...abi.Word) {
	switch {
	case pb.err != nil:
	case pb.sealed:
		pb.fail("already sealed")
	default:
		pb.sig.Results = append([]abi.Word{}, words...)
	}
}

// NewBlock returns a new block whose parameters have the given types.
func (pb *ProgramBuilder) NewBlock(params ...Type) Block {
	if pb.err != nil || pb.sealed {
		pb.fail("already sealed")
		return -1
	}
	b := Block(len(pb.blocks))
	pb.blocks = append(pb.blocks, builderBlock{})
	block := &pb.blocks[b]
	for i, t := range params {
		ins := Instruction{Op: OpLabelParam, Imm: uint64(i), Bits: t.LaneBits}
		switch {
		case !t.Valid() || t.Kind == ScalarKind && t.LaneBits > 64 && t != Native():
			pb.fail("block parameter %d has invalid type %+v", i, t)
			return -1
		case t.Kind == MaskKind:
			ins.Type, ins.Bits = t, 64
		case t.Kind == VectorKind:
			ins.Type = t
		}
		block.params = append(block.params, pb.add(b, block, ins))
	}
	return b
}

// BlockParam returns the ID of block b's parameter i.
func (pb *ProgramBuilder) BlockParam(b Block, i int) int {
	if pb.err != nil {
		return -1
	}
	if b < 0 || int(b) >= len(pb.blocks) || i < 0 || i >= len(pb.blocks[b].params) {
		pb.fail("block %d has no parameter %d", b, i)
		return -1
	}
	return pb.blocks[b].params[i]
}

// Append appends ins to block b and returns its ID. Its operands (A, B, C
// and Args, as the opcode uses them) are IDs of earlier instructions that
// produce values. Use Param and NewBlock for parameters, and Var to declare
// the Vars that OpGet and OpSet name. Scopes (OpScopeEnter, OpScopeLeave) are
// not available here. Append
// does not copy ins.Args, ins.Data or ins.Effect; Seal does, so the caller may
// reuse them once the program is sealed.
func (pb *ProgramBuilder) Append(b Block, ins Instruction) int {
	block := pb.open(b)
	if block == nil {
		return -1
	}
	switch ins.Op {
	case OpParam, OpLabelParam, OpScopeEnter, OpScopeLeave:
		pb.fail("Append cannot add %s", ins.Op)
		return -1
	case OpGet, OpSet:
		if ins.Variable < 0 || ins.Variable >= len(pb.vars) {
			pb.fail("%s of undeclared Var %d", ins.Op, ins.Variable)
			return -1
		}
	}
	if ins.Op >= opcodeEnd || ins.Op == op.OpVCarrylessMul {
		pb.fail("unknown opcode %d", ins.Op)
		return -1
	}
	var buffer [4]int
	if !pb.checkValues(ins.Op.String()+" operand", ins.InputsInto(buffer[:0])) {
		return -1
	}
	return pb.add(b, block, ins)
}

func (pb *ProgramBuilder) terminate(from Block, term ControlTerm, edges [2]Block, args [2][]int, pred *PredicateExpr, result []int) {
	block := pb.open(from)
	if block == nil {
		return
	}
	targets := 0
	switch term {
	case TermJump, TermSwitch:
		targets = 1
	case TermBranch, TermAccess:
		targets = 2
	}
	if term == TermTailCall && !pb.checkValues("tail call operand", args[0]) ||
		term == TermResume && !pb.checkValues("resume operand", args[0]) {
		return
	}
	for i := range targets {
		to := edges[i]
		if to < 0 || int(to) >= len(pb.blocks) {
			pb.fail("unknown block %d", to)
			return
		}
		if to == pb.Entry() && len(args[i]) != 0 || len(args[i]) != len(pb.blocks[to].params) {
			pb.fail("edge to block %d passes %d arguments for %d parameters", to, len(args[i]), len(pb.blocks[to].params))
			return
		}
		if !pb.checkValues("edge argument", args[i]) {
			return
		}
	}
	if !pb.checkValues("result", result) {
		return
	}
	block.term, block.done, block.to, block.args, block.pred, block.result = term, true, edges, args, pred, result
}

// Var declares a mutable Var of type t in the root scope and returns its
// index. Its declaration sets it to initial, one value ID per part (two
// 64-bit halves for a 128-bit scalar), at the current end of the entry
// block, which must not be terminated yet. Append then accepts OpGet and
// OpSet on the Var, with Variable, Imm (the part), Bits and Type filled in as
// for any Var.
func (pb *ProgramBuilder) Var(entry Block, t Type, initial ...int) int {
	if pb.err == nil && entry != pb.Entry() {
		pb.fail("Var: block %d is not the entry block", entry)
	}
	block := pb.open(entry)
	if block == nil {
		return -1
	}
	if !t.Valid() {
		pb.fail("Var: invalid type %v", t)
		return -1
	}
	part, parts := t, 1
	if t == Scalar(128) {
		part, parts = Scalar(64), 2
	} else if t.Kind != ScalarKind {
		parts = int(t.Bits() / part.Bits())
	}
	if len(initial) != parts {
		pb.fail("Var: %v takes %d initial values, not %d", t, parts, len(initial))
		return -1
	}
	if !pb.checkValues("Var initial value", initial) {
		return -1
	}
	v := len(pb.vars)
	declaration := -1
	for i, x := range initial {
		id := pb.add(entry, block, Instruction{Op: OpSet, Type: part, Bits: part.LaneBits, Variable: v, A: x, Imm: uint64(i)})
		if i == 0 {
			declaration = id
		}
	}
	pb.vars = append(pb.vars, builderVar{t: t, declaration: declaration, initial: slices.Clone(initial)})
	return v
}

// Jump ends block from with a jump to block to, passing args to its
// parameters.
func (pb *ProgramBuilder) Jump(from, to Block, args ...int) {
	pb.terminate(from, TermJump, [2]Block{to}, [2][]int{args}, nil, nil)
}

// Branch ends block from with a conditional branch: to ifTrue with trueArgs
// when predicate holds, otherwise to ifFalse with falseArgs. The predicate's
// operands are IDs; Branch does not copy it, and Seal does not modify it.
func (pb *ProgramBuilder) Branch(from Block, predicate *PredicateExpr, ifTrue Block, trueArgs []int, ifFalse Block, falseArgs []int) {
	if pb.err == nil {
		values, err := predicateValues(predicate)
		if err != nil {
			pb.fail("Branch: %v", err)
			return
		}
		if !pb.checkValues("predicate operand", values) {
			return
		}
	}
	pb.terminate(from, TermBranch, [2]Block{ifTrue, ifFalse}, [2][]int{trueArgs, falseArgs}, predicate, nil)
}

// Switch ends from with a TermSwitch: selector below len(cases) continues at
// cases[selector] and any other value at otherwise; args go to every edge, so
// every destination must declare the same parameter types.
func (pb *ProgramBuilder) Switch(from Block, selector int, cases []Block, otherwise Block, args ...int) {
	if pb.err == nil && len(cases) == 0 {
		pb.fail("Switch needs at least one case")
		return
	}
	if pb.err == nil && !pb.value(selector) {
		pb.fail("Switch selector: %d is not a value", selector)
		return
	}
	for _, to := range cases {
		if pb.err == nil && (to < 0 || int(to) >= len(pb.blocks) || to == pb.Entry() && len(args) != 0 || len(args) != len(pb.blocks[to].params)) {
			pb.fail("Switch case block %d is unknown or does not take %d arguments", to, len(args))
			return
		}
	}
	pb.terminate(from, TermSwitch, [2]Block{otherwise}, [2][]int{args}, nil, nil)
	if pb.err == nil {
		block := &pb.blocks[from]
		block.selector, block.cases = selector, append([]Block(nil), cases...)
	}
}

// Return ends block from by returning values, 1 to 32 of them, which match
// the declared Results. One value is a scalar result; two 64-bit values are
// a 128-bit result's low and high halves, or in a Go-ABI function two
// results, and a Go-ABI function may return more. After Results with no
// words, the function has no result and Return takes no values.
func (pb *ProgramBuilder) Return(from Block, values ...int) {
	resultless := pb.sig.Results != nil && len(pb.sig.Results) == 0
	if pb.err == nil && (len(values) == 0 && !resultless || len(values) > maxResultWords) {
		pb.fail("Return takes 1 to %d values, not %d", maxResultWords, len(values))
		return
	}
	pb.terminate(from, TermReturn, [2]Block{}, [2][]int{}, nil, values)
}

// TailCall ends block from with a TermTailCall: it calls the native address
// target through the C ABI with args, and the callee's result becomes the
// function's own (unspecified when the callee returns nothing). The callee
// reuses the caller's frame.
func (pb *ProgramBuilder) TailCall(from Block, target int, args ...int) {
	pb.terminate(from, TermTailCall, [2]Block{}, [2][]int{append([]int{target}, args...)}, nil, nil)
}

// Resume ends block with a TermResume: it resumes the resume record at
// address record, which an OpCheckpoint or OpCheckpointStart filled with the
// same key, delivering value. It never falls through.
func (pb *ProgramBuilder) Resume(block Block, record, value, key int) {
	pb.terminate(block, TermResume, [2]Block{}, [2][]int{{record, value, key}}, nil, nil)
}

// Access ends from, whose last instruction must be a load, store or atomic
// operation other than a fence, with a
// TermAccess: next (with nextArgs) when the access completes, onFault (with
// faultArgs) when it faults. next must have no other incoming edge.
func (pb *ProgramBuilder) Access(from, next Block, nextArgs []int, onFault Block, faultArgs []int) {
	pb.terminate(from, TermAccess, [2]Block{next, onFault}, [2][]int{nextArgs, faultArgs}, nil, nil)
}

// predicateValues returns the operands of predicate in first-use order,
// without duplicates.
func predicateValues(root *PredicateExpr) ([]int, error) {
	var values []int
	seenValue := map[int]bool{}
	seen := map[*PredicateExpr]bool{}
	work := []*PredicateExpr{root}
	for len(work) != 0 {
		node := work[len(work)-1]
		work = work[:len(work)-1]
		if node == nil {
			return nil, errors.New("missing predicate node")
		}
		if seen[node] {
			continue
		}
		seen[node] = true
		switch node.Kind {
		case PredicateCompare:
			for i, id := range [3]int{node.Value, node.Other, node.Anchor} {
				if i == 1 && !node.WithValue || i == 2 && !node.HasAnchor || seenValue[id] {
					continue
				}
				seenValue[id] = true
				values = append(values, id)
			}
		case PredicateNot:
			work = append(work, node.Left)
		case PredicateAnd, PredicateOr:
			work = append(work, node.Right, node.Left)
		default:
			return nil, fmt.Errorf("unknown predicate kind %d", node.Kind)
		}
	}
	return values, nil
}

// Seal lays out the blocks reachable from the entry in reverse postorder,
// so that every dominating block precedes the blocks it dominates, and seals
// the result (see Seal). Every reachable block must be terminated; blocks
// unreachable from the entry are dropped. A *ValidationError's Index is the
// builder's instruction ID. The builder cannot be used afterwards.
func (pb *ProgramBuilder) Seal() (*SealedProgram, error) {
	if pb.err != nil {
		return nil, pb.err
	}
	if pb.sealed {
		return nil, fmt.Errorf("ProgramBuilder: already sealed: %w", ErrInvalidProgram)
	}
	pb.sealed = true
	// Reverse postorder of the reachable blocks.
	n := len(pb.blocks)
	visited := make([]bool, n)
	post := make([]int, 0, n)
	type frame struct{ block, next int }
	visited[0] = true
	stack := []frame{{0, 0}}
	for len(stack) != 0 {
		top := &stack[len(stack)-1]
		block := &pb.blocks[top.block]
		if !block.done {
			return nil, fmt.Errorf("ProgramBuilder: block %d is reachable but not terminated: %w", top.block, ErrInvalidProgram)
		}
		targets := 0
		switch block.term {
		case TermJump:
			targets = 1
		case TermBranch, TermAccess:
			targets = 2
		case TermSwitch:
			targets = 1 + len(block.cases)
		}
		if top.next == targets {
			post = append(post, top.block)
			stack = stack[:len(stack)-1]
			continue
		}
		var next int
		if top.next == 0 || block.term != TermSwitch {
			next = int(block.to[top.next])
		} else {
			next = int(block.cases[top.next-1])
		}
		top.next++
		if !visited[next] {
			visited[next] = true
			stack = append(stack, frame{next, 0})
		}
	}
	order := make([]int, len(post))
	label := make([]int, n) // layout position, or -1 when dropped
	for i := range label {
		label[i] = -1
	}
	for i, b := range post {
		order[len(post)-1-i] = b
	}
	for position, b := range order {
		label[b] = position
	}
	// Number the laid-out instructions.
	index := make([]int, len(pb.owner))
	for i := range index {
		index[i] = -1
	}
	handle := make([]int, 0, len(pb.owner))
	for _, b := range order {
		for _, id := range pb.blocks[b].ids {
			index[id] = len(handle)
			handle = append(handle, id)
		}
	}
	remapErr := error(nil)
	remap := func(id int) int {
		if index[id] < 0 && remapErr == nil {
			remapErr = &ValidationError{Index: id, Op: pb.blocks[pb.owner[id].block].code[pb.owner[id].index].Op,
				Rule: "value is defined in a block unreachable from the entry"}
		}
		return index[id]
	}
	remapAll := func(ids []int) []int {
		if len(ids) == 0 {
			return nil
		}
		out := make([]int, len(ids))
		for i, id := range ids {
			out[i] = remap(id)
		}
		return out
	}
	p := &Program{Instructions: make([]Instruction, 0, len(handle)), Result: -1, Signature: pb.sig.Clone()}
	control := &Control{
		Labels: make([]bool, len(order)), LabelScopes: make([]int, len(order)),
		Params: make([]int, len(order)), ParamBits: make([][]uint8, len(order)),
	}
	typed := false
	for position, b := range order {
		control.Labels[position] = true
		for _, id := range pb.blocks[b].params {
			ins := &pb.blocks[b].code[pb.owner[id].index]
			control.Params[position]++
			control.ParamBits[position] = append(control.ParamBits[position], ins.Bits)
			typed = typed || ins.Type.Kind == VectorKind || ins.Type.Kind == MaskKind
		}
	}
	if typed {
		control.ParamTypes = make([][]Type, len(order))
		for position, b := range order {
			for _, id := range pb.blocks[b].params {
				control.ParamTypes[position] = append(control.ParamTypes[position], pb.blocks[b].code[pb.owner[id].index].ValueType())
			}
		}
	}
	var buffer [4]int
	for position, b := range order {
		block := &pb.blocks[b]
		start := len(p.Instructions)
		arity := 0
		for _, ins := range block.code {
			// The sealed program owns its storage: Append kept the caller's
			// Args, Data and Effect, which the caller may reuse.
			ins = ins.Clone()
			if ins.Op == OpParam {
				arity++
			}
			switch {
			case instructionFieldRules[ins.Op]&fieldArgs != 0:
				ins.Args = remapAll(ins.Args)
			default:
				switch len(ins.InputsInto(buffer[:0])) {
				case 3:
					ins.C = remap(ins.C)
					fallthrough
				case 2:
					ins.B = remap(ins.B)
					fallthrough
				case 1:
					ins.A = remap(ins.A)
				}
			}
			p.Instructions = append(p.Instructions, ins)
		}
		step := ControlStep{Start: start, End: len(p.Instructions), Term: block.term, Arity: arity, To: -1, Other: -1}
		switch block.term {
		case TermJump:
			step.To, step.Args = label[block.to[0]], remapAll(block.args[0])
		case TermBranch:
			step.To, step.Args = label[block.to[0]], remapAll(block.args[0])
			step.Other, step.OtherArgs = label[block.to[1]], remapAll(block.args[1])
			values, _ := predicateValues(block.pred)
			step.Values = remapAll(values)
			step.Result = step.Values[0]
			step.Predicate = copyPredicateWith(block.pred, remap)
		case TermAccess:
			step.To, step.Args = label[block.to[0]], remapAll(block.args[0])
			step.Other, step.OtherArgs = label[block.to[1]], remapAll(block.args[1])
		case TermSwitch:
			step.To, step.Args, step.Result = label[block.to[0]], remapAll(block.args[0]), 0
			step.Selector = remap(block.selector)
			step.Cases = make([]int, len(block.cases))
			for i, to := range block.cases {
				step.Cases[i] = label[to]
			}
		case TermTailCall, TermResume:
			step.Args = remapAll(block.args[0])
		case TermReturn:
			step.Result = -1
			if len(block.result) != 0 {
				step.Result = remap(block.result[0])
			}
			if len(block.result) > 1 {
				step.ResultParts = remapAll(block.result)
			}
		}
		control.Steps = append(control.Steps, ControlStep{IsLabel: true, Label: position}, step)
	}
	if len(pb.vars) != 0 {
		p.Variables = make([]Variable, len(pb.vars))
		for v, decl := range pb.vars {
			p.Variables[v] = Variable{Type: decl.t, Declaration: remap(decl.declaration), Initial: remapAll(decl.initial)}
		}
	}
	if remapErr != nil {
		return nil, remapErr
	}
	p.Control = control
	sealed, err := SealOwned(p)
	if err != nil {
		var invalid *ValidationError
		if errors.As(err, &invalid) && invalid.Index >= 0 && invalid.Index < len(handle) {
			located := *invalid
			located.Index = handle[invalid.Index]
			return nil, &located
		}
		return nil, err
	}
	return sealed, nil
}

// copyPredicateWith copies a predicate tree, preserving shared nodes, with
// each operand replaced by remap(operand).
func copyPredicateWith(root *PredicateExpr, remap func(int) int) *PredicateExpr {
	memo := make(map[*PredicateExpr]*PredicateExpr)
	var work []*PredicateExpr
	copyRef := func(n *PredicateExpr) *PredicateExpr {
		if n == nil {
			return nil
		}
		if c := memo[n]; c != nil {
			return c
		}
		c := *n
		memo[n] = &c
		work = append(work, n)
		return &c
	}
	out := copyRef(root)
	for len(work) != 0 {
		n := work[len(work)-1]
		work = work[:len(work)-1]
		c := memo[n]
		c.Left, c.Right = copyRef(n.Left), copyRef(n.Right)
		if c.Kind == PredicateCompare {
			c.Value = remap(c.Value)
			if c.WithValue {
				c.Other = remap(c.Other)
			}
			if c.HasAnchor {
				c.Anchor = remap(c.Anchor)
			}
		}
	}
	return out
}
