package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/abi"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/ir"
)

// The stackifier places a function's blocks in Wasm's structured control
// flow (.agents/docs/wasm-target-design.md, section 2, item 4). A reducible
// graph is nested blocks and loops after Ramsey's "Beyond Relooper" (2022),
// as nyanheft's wasmgen does: a block's dominator tree children that are
// entered from more than one place (merges) follow the ends of Wasm blocks
// opened around it, a loop header opens a Wasm loop, and every other child
// is emitted where its one edge leaves. An irreducible graph is one loop
// around a br_table on a state local, which every edge sets.

// wasmFrame is an open Wasm block, loop or if: what a branch to it goes to.
type wasmFrame struct {
	kind   targetwasm.Opcode // Block (ends before target), Loop (starts target), If
	target int               // the block it leads to, -1 for none
}

func (e *wasmEmitter) open(kind targetwasm.Opcode, target int) {
	e.body.code = append(e.body.code, wasmInsn{kind: wasmBlock, op: kind})
	e.frames = append(e.frames, wasmFrame{kind: kind, target: target})
}

func (e *wasmEmitter) close() {
	e.op(targetwasm.End)
	e.frames = e.frames[:len(e.frames)-1]
}

// depth returns the branch depth of the innermost frame of kind leading to
// target.
func (e *wasmEmitter) depth(kind targetwasm.Opcode, target int) (int, error) {
	for i := len(e.frames) - 1; i >= 0; i-- {
		if e.frames[i].kind == kind && e.frames[i].target == target {
			return len(e.frames) - 1 - i, nil
		}
	}
	return 0, fmt.Errorf("wasm: no frame for an edge to block %d: %w", target, ErrInvalidFunction)
}

// structured emits the reducible graph g.
func (e *wasmEmitter) structured(g *wasmGraph) error {
	var tree func(x int) error
	// within emits x inside the Wasm blocks that end before each of merges,
	// the last of which is outermost.
	var within func(x int, merges []int) error
	edge := func(from int, out wasmEdge) error {
		to := out.to
		if err := e.copyArgs(from, out); err != nil {
			return err
		}
		kind := targetwasm.Opcode(0)
		switch {
		case g.blocks[to].order <= g.blocks[from].order:
			kind = targetwasm.Loop
		case g.blocks[to].merge:
			kind = targetwasm.Block
		default:
			return tree(to)
		}
		d, err := e.depth(kind, to)
		if err != nil {
			return err
		}
		e.br(targetwasm.Br, d)
		return nil
	}
	within = func(x int, merges []int) error {
		if n := len(merges); n != 0 {
			y := merges[n-1]
			e.open(targetwasm.Block, y)
			if err := within(x, merges[:n-1]); err != nil {
				return err
			}
			e.close()
			return tree(y)
		}
		return e.emitBlock(x, edge, func(x int, cases []int, otherwise int) ([]uint32, uint32, error) {
			// Every target of a br_table is a merge (wasmNode.merge) or a
			// loop header, so a frame leads to it.
			depth := func(to int) (uint32, error) {
				kind := targetwasm.Block
				if g.blocks[to].order <= g.blocks[x].order {
					kind = targetwasm.Loop
				}
				d, err := e.depth(kind, to)
				return uint32(d), err
			}
			table := make([]uint32, len(cases))
			for i, to := range cases {
				d, err := depth(to)
				if err != nil {
					return nil, 0, err
				}
				table[i] = d
			}
			d, err := depth(otherwise)
			return table, d, err
		})
	}
	tree = func(x int) error {
		var merges []int
		for _, c := range g.blocks[x].children { // in reverse postorder
			if g.blocks[c].merge {
				merges = append(merges, c)
			}
		}
		if !g.blocks[x].loop {
			return within(x, merges)
		}
		e.open(targetwasm.Loop, x)
		if err := within(x, merges); err != nil {
			return err
		}
		e.close()
		return nil
	}
	return tree(0)
}

// dispatch emits g as a loop around a br_table of the next block's order,
// which every edge sets in e.next before it branches back.
func (e *wasmEmitter) dispatch(g *wasmGraph) error {
	e.next = e.newLocal(targetwasm.I32)
	n := len(g.rpo)
	e.open(targetwasm.Loop, -2)
	for range n {
		e.open(targetwasm.Block, -1)
	}
	e.get(e.next)
	table := make([]uint32, n)
	for i := range table {
		table[i] = uint32(i)
	}
	e.body.code = append(e.body.code, wasmInsn{kind: wasmTable, table: table, value: 0})
	edge := func(from int, out wasmEdge) error {
		if err := e.copyArgs(from, out); err != nil {
			return err
		}
		e.i32(uint32(g.blocks[out.to].order))
		e.set(e.next)
		d, err := e.depth(targetwasm.Loop, -2)
		if err != nil {
			return err
		}
		e.br(targetwasm.Br, d)
		return nil
	}
	for _, x := range g.rpo {
		e.close()
		if err := e.emitBlock(x, edge, nil); err != nil {
			return err
		}
	}
	e.close()
	return nil
}

// emitBlock emits block x's body and terminator, with edge emitting each
// way out. table gives a switch's br_table depths; without it, a switch
// branches through one Wasm block per distinct target, whose end each edge
// follows.
func (e *wasmEmitter) emitBlock(x int, edge func(from int, out wasmEdge) error, table func(x int, cases []int, otherwise int) ([]uint32, uint32, error)) error {
	b := &e.blocks[x]
	if err := e.emitBody(x); err != nil {
		return err
	}
	e.releaseBlock(x)
	// Every way out starts from the definitions at the block's end: an
	// earlier way's code may reuse a released local, and a later way's
	// reads of that local name the block's definition, not the earlier
	// way's, which RegStackify would otherwise count as read instead.
	mark, way := -1, edge
	edge = func(from int, out wasmEdge) error {
		if mark < 0 {
			mark = len(e.undo)
		} else {
			e.restoreDefs(mark)
		}
		return way(from, out)
	}
	switch b.step.Term {
	case ir.TermReturn:
		return e.emitReturn(x)
	case ir.TermJump:
		return edge(x, b.edges[0])
	case ir.TermBranch:
		if err := e.emitPredicate(x, b.predicate); err != nil {
			return err
		}
		e.open(targetwasm.If, -1)
		if err := edge(x, b.edges[0]); err != nil {
			return err
		}
		e.op(targetwasm.Else)
		if err := edge(x, b.edges[1]); err != nil {
			return err
		}
		e.close()
		return nil
	case ir.TermSwitch:
		return e.emitSwitch(x, edge, table)
	case ir.TermTailCall:
		// The body ends with the return_call, or in a function without a
		// result the call, its dropped results and the return (emitCall).
		return nil
	}
	return wasmUnsupported("terminator %d", b.step.Term)
}

// pushSelector pushes the switch selector of block x as br_table's i32: a
// 64-bit selector at or above 2^32 becomes len(cases), the default.
func (e *wasmEmitter) pushSelector(x int, cases int) error {
	b := &e.blocks[x]
	sel := b.segment.result
	if b.valueBits(sel) <= 32 {
		return e.push(x, sel, targetwasm.I32)
	}
	if err := e.push(x, sel, targetwasm.I32); err != nil {
		return err
	}
	e.i32(uint32(cases))
	if err := e.push(x, sel, targetwasm.I64); err != nil {
		return err
	}
	e.i64(0xffffffff)
	e.op(targetwasm.I64LeU, targetwasm.Select)
	return nil
}

func (e *wasmEmitter) emitSwitch(x int, edge func(from int, out wasmEdge) error, table func(x int, cases []int, otherwise int) ([]uint32, uint32, error)) error {
	b := &e.blocks[x]
	args := b.edges[0].args
	cases := make([]int, len(b.edges)-1)
	for i := range cases {
		cases[i] = b.edges[i].to
	}
	otherwise := b.edges[len(b.edges)-1].to
	if uint64(len(cases)) > 1<<32-1 {
		return limitf("a switch of %d cases on wasm", len(cases))
	}
	copies := false
	for _, edge := range b.edges {
		copies = copies || e.copies(x, edge)
	}
	if table != nil && !copies {
		targets, d, err := table(x, cases, otherwise)
		if err != nil {
			return err
		}
		if err := e.pushSelector(x, len(cases)); err != nil {
			return err
		}
		e.body.code = append(e.body.code, wasmInsn{kind: wasmTable, table: targets, value: uint64(d)})
		return nil
	}
	// One Wasm block per distinct target, the default's outermost; the
	// br_table leaves the innermost ones, and the edge after each block's
	// end passes the arguments to that target's parameters.
	var distinct []int
	index := map[int]int{}
	for _, to := range append(append([]int(nil), cases...), otherwise) {
		if _, ok := index[to]; !ok {
			index[to] = len(distinct)
			distinct = append(distinct, to)
		}
	}
	for range distinct {
		e.open(targetwasm.Block, -1)
	}
	targets := make([]uint32, len(cases))
	for i, to := range cases {
		targets[i] = uint32(index[to])
	}
	if err := e.pushSelector(x, len(cases)); err != nil {
		return err
	}
	e.body.code = append(e.body.code, wasmInsn{kind: wasmTable, table: targets, value: uint64(index[otherwise])})
	for _, to := range distinct {
		e.close()
		if err := edge(x, wasmEdge{to: to, args: args}); err != nil {
			return err
		}
	}
	return nil
}

// copyArgs assigns an edge's arguments to its target's parameters as a
// parallel copy: every argument is pushed first, and the parameters are set
// from the stack last first, so a cycle needs no temporary.
func (e *wasmEmitter) copyArgs(from int, out wasmEdge) error {
	if len(out.args) == 0 {
		return nil
	}
	params := e.paramLocals[out.to]
	if len(params) != len(out.args) {
		return fmt.Errorf("wasm: an edge of %d arguments to a block of %d parameters: %w", len(out.args), len(params), ErrInvalidFunction)
	}
	moved := make([]bool, len(out.args))
	for i, arg := range out.args {
		moved[i] = e.moves(from, out, i)
		if moved[i] {
			if err := e.push(from, arg, e.paramTypes[out.to][i]); err != nil {
				return err
			}
		}
	}
	for i := len(out.args) - 1; i >= 0; i-- {
		if moved[i] {
			e.set(params[i])
		}
	}
	return nil
}

// moves reports whether edge out of block from copies its argument i: not
// to a parameter that reads the value it is the same as (allocateParams),
// nor from a parameter whose local already is the target's, as around a
// loop.
func (e *wasmEmitter) moves(from int, out wasmEdge, i int) bool {
	if e.paramShared[out.to][i] {
		return false
	}
	b := &e.blocks[from]
	arg := out.args[i]
	if b.kind(arg) != wasmLabelParam {
		return true
	}
	k := int(b.segment.ops[arg].Imm)
	return e.paramLocals[from][k] != e.paramLocals[out.to][i] || e.paramTypes[from][k] != e.paramTypes[out.to][i]
}

// copies reports whether edge out of block from copies any argument.
func (e *wasmEmitter) copies(from int, out wasmEdge) bool {
	for i := range out.args {
		if e.moves(from, out, i) {
			return true
		}
	}
	return false
}

// emitReturn returns block x's result words: each in its word's Wasm type,
// a narrow WordSigned one sign-extended to 32 bits, as the word's kind says
// it travels (backend/target/wasm's canonical types).
func (e *wasmEmitter) emitReturn(x int) error {
	b := &e.blocks[x]
	values := b.segment.resultParts
	if len(values) == 0 && len(e.results) != 0 {
		values = []int{b.segment.result}
	}
	if len(values) != len(e.results) {
		return fmt.Errorf("wasm: a return of %d values from a function of %d results: %w", len(values), len(e.results), ErrInvalidFunction)
	}
	for k, v := range values {
		w := e.results[k]
		if err := e.push(x, v, wasmWordType(w)); err != nil {
			return err
		}
		if w.Kind == abi.WordSigned && !e.options.ZeroExtendedNarrow {
			switch w.Bits {
			case 8:
				e.op(targetwasm.I32Extend8S)
			case 16:
				e.op(targetwasm.I32Extend16S)
			}
		}
	}
	e.leaveFrame()
	e.op(targetwasm.Return)
	return nil
}

// emitPredicate pushes the i32 value of a branch predicate. Comparisons
// read their operands' register image, as on 386: an operand of up to 32
// bits is compared as an i32, since Wasm's native width is 32 bits, and a
// 64-bit one as an i64. Both sides of And and Or are evaluated, which is
// unobservable since comparisons are pure.
func (e *wasmEmitter) emitPredicate(x int, p *ir.PredicateExpr) error {
	if p == nil {
		return fmt.Errorf("wasm: a branch without a predicate: %w", ErrInvalidFunction)
	}
	b := &e.blocks[x]
	switch p.Kind {
	case ir.PredicateCompare:
		if int(p.Condition) >= len(wasmCompareOps) || p.Value < 0 || p.Value >= len(b.segment.ops) {
			return fmt.Errorf("wasm: predicate comparison: %w", ErrInvalidFunction)
		}
		t := wasmIntType(instructionBits(b.segment.ops[p.Value]))
		if err := e.push(x, p.Value, t); err != nil {
			return err
		}
		if p.WithValue {
			if err := e.push(x, p.Other, t); err != nil {
				return err
			}
		} else {
			e.constant(t, uint64(p.Immediate))
		}
		e.op(wasmOpFor(wasmCompareOps[p.Condition], t))
	case ir.PredicateAnd, ir.PredicateOr:
		if err := e.emitPredicate(x, p.Left); err != nil {
			return err
		}
		if err := e.emitPredicate(x, p.Right); err != nil {
			return err
		}
		if p.Kind == ir.PredicateAnd {
			e.op(targetwasm.I32And)
		} else {
			e.op(targetwasm.I32Or)
		}
	case ir.PredicateNot:
		if err := e.emitPredicate(x, p.Left); err != nil {
			return err
		}
		e.op(targetwasm.I32Eqz)
	default:
		return fmt.Errorf("wasm: predicate kind %d: %w", p.Kind, ErrInvalidFunction)
	}
	return nil
}
