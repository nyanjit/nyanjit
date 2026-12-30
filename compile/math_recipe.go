package compile

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// Recipes are straight-line binary64 IR. The first IDs name the
// arguments in order and the last row produces the result. Flatten the closed graph
// once, before calling the legalizer, so a child cannot restart a budget.
const maxMathRows = 512 // FPow needs 399 rows plus conversions.

type mathGraph map[intrinsic.ID][]mathRow

func mathArity(id intrinsic.ID) int {
	if id == intrinsic.FPow || id == intrinsic.FHypot || id == intrinsic.FAtan2 {
		return 2
	}
	return 1
}

func (g mathGraph) flatten(root intrinsic.ID) ([]mathRow, error) {
	var out []mathRow
	var active []intrinsic.ID
	arity := mathArity(root)
	work := maxMathRows - arity - 1 // input widening and result narrowing
	var visit func(intrinsic.ID, []int) (int, error)
	visit = func(id intrinsic.ID, args []int) (int, error) {
		if len(args) != mathArity(id) {
			return 0, ErrInvalidFunction
		}
		for _, parent := range active {
			if id == parent {
				return 0, fmt.Errorf("math recipe cycle %v -> %v: %w", active, id, ErrInvalidFunction)
			}
		}
		recipe := g[id]
		if len(recipe) == 0 {
			return 0, fmt.Errorf("missing math recipe %v: %w", id, ErrInvalidFunction)
		}
		if len(recipe) > work || len(active) >= 16 {
			return 0, ErrBackendLimit
		}
		work -= len(recipe)
		active = append(active, id)
		values := make([]int, len(args), len(recipe)+len(args))
		copy(values, args)
		for _, row := range recipe {
			n := int(row.flags & 3)
			var inputs [3]int
			for k, x := range [3]uint16{row.a, row.b, row.c} {
				if k >= n {
					break
				}
				if int(x) >= len(values) {
					return 0, ErrInvalidFunction
				}
				inputs[k] = values[x]
			}
			if row.op == ir.OpIntrinsic {
				child, err := visit(intrinsic.ID(row.imm), inputs[:n])
				if err != nil {
					return 0, err
				}
				values = append(values, child)
				continue
			}
			if !row.op.ProducesValue() {
				return 0, ErrInvalidFunction
			}
			row.a, row.b, row.c = uint16(inputs[0]), uint16(inputs[1]), uint16(inputs[2])
			out = append(out, row)
			values = append(values, arity+len(out)-1)
		}
		active = active[:len(active)-1]
		return values[len(values)-1], nil
	}
	_, err := visit(root, []int{0, 1}[:arity])
	if err != nil {
		return nil, err
	}
	return out, nil
}

// A first call prepares only its own dependency tree. Child visits stay
// inside flatten so cycles cannot reenter a sync.Once or reset the budget.
type mathPlanCache struct {
	graph func() mathGraph
	slots [intrinsic.FHypot - intrinsic.FSin + 1]struct {
		once sync.Once
		rows []mathRow
		err  error
	}
}

func (c *mathPlanCache) get(id intrinsic.ID) ([]mathRow, error) {
	index := id - intrinsic.FSin
	if index >= intrinsic.ID(len(c.slots)) {
		return nil, ErrInvalidFunction
	}
	slot := &c.slots[index]
	slot.once.Do(func() {
		g := c.graph()
		recipe := g[id]
		// Generated leaf rows already use the caller-independent numbering.
		if len(recipe) > 0 && len(recipe) <= maxMathRows-mathArity(id)-1 && !slices.ContainsFunc(recipe, func(i mathRow) bool { return i.op == ir.OpIntrinsic }) {
			slot.rows = recipe
			return
		}
		slot.rows, slot.err = g.flatten(id)
	})
	return slot.rows, slot.err
}

var (
	mathPlans = mathPlanCache{graph: func() mathGraph { return mathRecipes }}
	// mathQuietPlans use the MathNaNQuiet variants, children included.
	mathQuietPlans = mathPlanCache{graph: sync.OnceValue(func() mathGraph {
		g := maps.Clone(mathRecipes)
		maps.Copy(g, mathQuietRecipes)
		return g
	})}
)

// mathPlan returns the rows expanding a math call of width bits under the
// NaN rules mode. A binary32 input widens to a quiet NaN, so only binary64
// calls need the quiet variants.
func mathPlan(id intrinsic.ID, bits uint8, mode MathNaN) ([]mathRow, error) {
	if mode == MathNaNQuiet && bits == 64 {
		return mathQuietPlans.get(id)
	}
	return mathPlans.get(id)
}

// mathGuarded reports whether a call ends with the signaling-NaN guard of
// appendMathGuard: under MathNaNQuiet, Pow and Hypot have results that
// ignore a quiet NaN operand, and a widened binary32 operand is quiet.
func mathGuarded(id intrinsic.ID, mode MathNaN) bool {
	return mode == MathNaNQuiet && (id == intrinsic.FPow || id == intrinsic.FHypot)
}

// mathGuardRows is the length of appendMathGuard's code for two operands.
const mathGuardRows = 11

// mathCallRows is the number of instructions appendMath emits for a call.
func mathCallRows(id intrinsic.ID, rows []mathRow, args int, bits uint8, mode MathNaN) int {
	n := len(rows)
	if bits == 32 {
		n += args + 1
	}
	if mathGuarded(id, mode) {
		n += mathGuardRows
	}
	return n
}

func isMath(i *ir.Instruction) bool {
	return i.Op == ir.OpIntrinsic && intrinsic.ID(i.Imm) >= intrinsic.FSin && intrinsic.ID(i.Imm) <= intrinsic.FHypot
}

func scalarMath(i *ir.Instruction) bool {
	return isMath(i) || isSign(i)
}

func containsMath(code []ir.Instruction) bool {
	for j := range code {
		if isMath(&code[j]) {
			return true
		}
	}
	return false
}

func (l *vectorLegalizer) mathOperation(id int, i ir.Instruction) error {
	if len(i.Args) != mathArity(intrinsic.ID(i.Imm)) {
		return ErrInvalidFunction
	}
	var args [2]int
	for k, x := range i.Args {
		if len(l.values[x].lanes) != 1 {
			return ErrInvalidFunction
		}
		args[k] = l.values[x].lanes[0]
	}
	rows, err := mathPlan(intrinsic.ID(i.Imm), i.Bits, l.mathNaN)
	if err != nil {
		return err
	}

	if len(rows) == 0 {
		return ErrInvalidFunction
	}
	start := len(l.out.Instructions)
	appendMath(l.out, rows, args[:len(i.Args)], i.Bits)
	if mathGuarded(intrinsic.ID(i.Imm), l.mathNaN) {
		appendMathGuard(l.out, args[:len(i.Args)], i.Bits)
	}
	result := len(l.out.Instructions) - 1
	l.values[id] = legalizedValue{lanes: l.lane(result)}
	// Keep the original vector limit for unrelated operations. Each math
	// node has already paid for 64 rows in legalizedBudget.
	l.mathExtra += max(0, len(l.out.Instructions)-start-64)
	return nil
}

// appendMath appends a straight-line recipe to the surrounding block. The
// last emitted instruction defines the source value, including narrowing.
func appendMath(out *ir.Program, rows []mathRow, args []int, bits uint8) {
	n := len(rows)
	if bits == 32 {
		n += len(args) + 1
	}
	out.Instructions = slices.Grow(out.Instructions, n)
	emit := func(row ir.Instruction) int {
		out.Instructions = append(out.Instructions, row)
		return len(out.Instructions) - 1
	}
	var params [2]int
	for k, arg := range args {
		if bits == 32 {
			arg = emit(ir.Instruction{Op: ir.OpFConvert, Bits: 64, A: arg})
		}
		params[k] = arg
	}
	base := len(out.Instructions) - len(args)
	remap := func(x int) int {
		if x < len(args) {
			return params[x]
		}
		return base + x
	}
	start := len(out.Instructions)
	out.Instructions = out.Instructions[:start+len(rows)]
	for j, compact := range rows {
		row := &out.Instructions[start+j]
		compact.decodeInto(row)
		switch compact.flags & 3 {
		case 3:
			row.C = remap(row.C)
			fallthrough
		case 2:
			row.B = remap(row.B)
			fallthrough
		case 1:
			row.A = remap(row.A)
		}
	}
	result := len(out.Instructions) - 1
	if bits == 32 {
		emit(ir.Instruction{Op: ir.OpFConvert, Bits: 32, A: result})
	}
}

// appendMathGuard follows appendMath for a guarded call (mathGuarded). It
// selects x + y, a quiet NaN, over the result, the last instruction, when x
// or y is a signaling NaN, testing the operands at their source width. Without its
// sign, a signaling NaN's pattern lies between infinity's, exclusive, and
// the first quiet NaN's.
func appendMathGuard(out *ir.Program, args []int, bits uint8) {
	result := len(out.Instructions) - 1
	emit := func(row ir.Instruction) int {
		out.Instructions = append(out.Instructions, row)
		return len(out.Instructions) - 1
	}
	inf, quiet := uint64(0x7ff0000000000000), uint64(1)<<51
	if bits == 32 {
		inf, quiet = 0x7f800000, 1<<22
	}
	low := emit(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: inf<<1 + 1})
	span := emit(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: quiet<<1 - 1})
	var signaling [2]int
	for k, x := range args {
		magnitude := emit(ir.Instruction{Op: ir.OpShiftLeft, Bits: bits, A: x, Imm: 1})
		offset := emit(ir.Instruction{Op: ir.OpSub, Bits: bits, A: magnitude, B: low})
		signaling[k] = emit(ir.Instruction{Op: ir.OpCompare, Bits: bits, A: offset, B: span, Imm: uint64(ir.BranchBelow)})
	}
	either := emit(ir.Instruction{Op: ir.OpOr, Bits: bits, A: signaling[0], B: signaling[1]})
	quieted := emit(ir.Instruction{Op: ir.OpFAdd, Bits: bits, A: args[0], B: args[1]})
	emit(ir.Instruction{Op: ir.OpSelect, Bits: bits, A: either, B: quieted, C: result})
}

// expandMathSource runs on an owned, validated program. Compute boundaries
// before rewriting uses so even a non-layout-order edge maps correctly. A
// call native selects whole (floatIntrinsicTarget) stays; native is nil on
// the targets without such instructions.
func expandMathSource(p *ir.Program, mode MathNaN, native floatIntrinsicTarget) error {
	code := p.Instructions
	expands := func(i *ir.Instruction) bool { return isMath(i) && !nativeFloatIntrinsic(native, i) }
	boundary := make([]int, len(code)+1)
	for k := range code {
		n := 1
		if expands(&code[k]) {
			id := intrinsic.ID(code[k].Imm)
			rows, err := mathPlan(id, code[k].Bits, mode)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return ErrInvalidFunction
			}
			n = mathCallRows(id, rows, len(code[k].Args), code[k].Bits, mode)
		}
		boundary[k+1] = boundary[k] + n
		if boundary[k+1] < boundary[k] {
			return ErrBackendLimit
		}
	}
	value := func(x int) int {
		if x < 0 || x >= len(code) {
			return x
		}
		return boundary[x+1] - 1
	}
	remapUses(p, value, nil)
	for k := range p.Variables {
		v := &p.Variables[k]
		v.Declaration = boundary[v.Declaration]
	}
	for k := range p.ScopeExits {
		e := &p.ScopeExits[k]
		e.Enter, e.Position = boundary[e.Enter], boundary[e.Position]
		for j, x := range e.Hidden {
			e.Hidden[j] = value(x)
		}
	}
	if p.Control != nil {
		for k := range p.Control.Steps {
			s := &p.Control.Steps[k]
			if !s.IsLabel {
				s.Start, s.End = boundary[s.Start], boundary[s.End]
			}
		}
	}
	p.Instructions = make([]ir.Instruction, 0, boundary[len(code)])
	for _, i := range code {
		if expands(&i) {
			id := intrinsic.ID(i.Imm)
			rows, _ := mathPlan(id, i.Bits, mode) // checked in the boundary pass
			appendMath(p, rows, i.Args, i.Bits)
			if mathGuarded(id, mode) {
				appendMathGuard(p, i.Args, i.Bits)
			}
		} else {
			p.Instructions = append(p.Instructions, i)
		}
	}
	return nil
}

func isSign(i *ir.Instruction) bool {
	return i.Op == ir.OpIntrinsic && intrinsic.ID(i.Imm) >= intrinsic.FNeg && intrinsic.ID(i.Imm) <= intrinsic.FCopySign
}

func (l *vectorLegalizer) signOperation(id int, i ir.Instruction) error {
	for _, x := range i.Args {
		if len(l.values[x].lanes) != 1 {
			return ErrInvalidFunction
		}
	}
	x := l.values[i.Args[0]].lanes[0]
	w := i.Bits
	sign := uint64(1) << (w - 1)
	var result int
	if intrinsic.ID(i.Imm) == intrinsic.FNeg {
		result = l.binary(ir.OpXor, w, x, l.constant(w, sign))
	} else {
		result = l.binary(ir.OpAnd, w, x, l.constant(w, sign-1))
		if intrinsic.ID(i.Imm) == intrinsic.FCopySign {
			y := l.values[i.Args[1]].lanes[0]
			result = l.binary(ir.OpOr, w, result, l.binary(ir.OpAnd, w, y, l.constant(w, sign)))
		}
	}
	l.values[id] = legalizedValue{lanes: l.lane(result)}
	return nil
}
