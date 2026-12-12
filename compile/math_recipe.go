package compile

import (
	"fmt"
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
type mathPlanCache [intrinsic.FHypot - intrinsic.FSin + 1]struct {
	once sync.Once
	rows []mathRow
	err  error
}

func (c *mathPlanCache) get(id intrinsic.ID) ([]mathRow, error) {
	index := id - intrinsic.FSin
	if index >= intrinsic.ID(len(c)) {
		return nil, ErrInvalidFunction
	}
	slot := &c[index]
	slot.once.Do(func() {
		recipe := mathRecipes[id]
		// Generated leaf rows already use the caller-independent numbering.
		if len(recipe) > 0 && len(recipe) <= maxMathRows-mathArity(id)-1 && !slices.ContainsFunc(recipe, func(i mathRow) bool { return i.op == ir.OpIntrinsic }) {
			slot.rows = recipe
			return
		}
		slot.rows, slot.err = mathRecipes.flatten(id)
	})
	return slot.rows, slot.err
}

var mathPlans mathPlanCache

func isMath(i *ir.Instruction) bool {
	return i.Op == ir.OpIntrinsic && intrinsic.ID(i.Imm) >= intrinsic.FSin && intrinsic.ID(i.Imm) <= intrinsic.FHypot
}

func scalarMath(i *ir.Instruction) bool {
	return isMath(i) || i.Op == ir.OpIntrinsic && intrinsic.ID(i.Imm) >= intrinsic.FAdd && intrinsic.ID(i.Imm) <= intrinsic.FCompare(ir.FloatUnorderedEqual)
}

// primitiveMath restores the ordinary scalar form before selection. The
// caller has validated arity and types. Never mutate borrowed Args.
func primitiveMath(i ir.Instruction) ir.Instruction {
	if i.Op == ir.OpIntrinsic && intrinsic.ID(i.Imm) >= intrinsic.FConvert {
		if row, ok := scalarConversion(&i); ok {
			return row
		}
	}
	k := intrinsic.ID(i.Imm) - intrinsic.FAdd
	if i.Op != ir.OpIntrinsic || k >= intrinsic.ID(len(scalarPrimitives)) {
		return i
	}
	i.Op = scalarPrimitives[k]
	i.Imm = 0
	i.Type = ir.Type{}
	i.A = i.Args[0]
	if len(i.Args) > 1 {
		i.B = i.Args[1]
	}
	if len(i.Args) > 2 {
		i.C = i.Args[2]
	}
	i.Args = nil
	return i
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
	rows, err := mathPlans.get(intrinsic.ID(i.Imm))
	if err != nil {
		return err
	}

	if len(rows) == 0 {
		return ErrInvalidFunction
	}
	start := len(l.out.Instructions)
	appendMath(l.out, rows, args[:len(i.Args)], i.Bits)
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

// expandMathSource runs on an owned, validated program. Compute boundaries
// before rewriting uses so even a non-layout-order edge maps correctly.
func expandMathSource(p *ir.Program) error {
	code := p.Instructions
	boundary := make([]int, len(code)+1)
	for k := range code {
		n := 1
		if isMath(&code[k]) {
			rows, err := mathPlans.get(intrinsic.ID(code[k].Imm))
			if err != nil {
				return err
			}
			n = len(rows)
			if n == 0 {
				return ErrInvalidFunction
			}
			if code[k].Bits == 32 {
				n += len(code[k].Args) + 1
			}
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
		if isMath(&i) {
			rows, _ := mathPlans.get(intrinsic.ID(i.Imm)) // checked in the boundary pass
			appendMath(p, rows, i.Args, i.Bits)
		} else {
			p.Instructions = append(p.Instructions, i)
		}
	}
	return nil
}

// Scalar min/max follow the same whole-function policy as the core forms.
func mathMinMax(i *ir.Instruction) bool {
	return i.Op == ir.OpIntrinsic && (intrinsic.ID(i.Imm) == intrinsic.FMin || intrinsic.ID(i.Imm) == intrinsic.FMax)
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
