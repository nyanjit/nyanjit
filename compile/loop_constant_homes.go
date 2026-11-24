package compile

import (
	"math/bits"
	"os"
	"slices"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

type loopConstantKey struct {
	bits uint8
	imm  uint64
}

type loopConstantHome struct {
	key loopConstantKey
	reg physReg
}

type loopConstantHomes struct {
	mask  [4]uint64
	homes []loopConstantHome
}

func (h *loopConstantHomes) reserves(reg physReg) bool {
	return h != nil && h.mask[int(reg)/64]&(uint64(1)<<(uint(reg)%64)) != 0
}

func (h *loopConstantHomes) write(e machineEmitter, target machineTarget) {
	if h != nil {
		for _, home := range h.homes {
			emitTypedHomeConstant(e, target, home.key.bits, home.reg, home.key.imm)
		}
	}
}

type loopConstantUse struct {
	last  int
	count int // negative if any use reads an integer value
	fp    bool
}

func loopScalarOperands(op ir.Opcode) int {
	switch op {
	case ir.OpFSqrt, ir.OpFConvert, ir.OpFToSigned, ir.OpFToUnsigned:
		return 1
	case ir.OpFAdd, ir.OpFSub, ir.OpFMul, ir.OpFDiv, ir.OpFProductError, ir.OpFCompare:
		return 2
	case ir.OpFMA:
		return 3
	}
	return 0
}

func loopConstantOperandCount(i *ir.Instruction, b *loweringInput) int {
	if i.Op == ir.OpSet && b.homes != nil && b.homes.FloatHomes[i.Variable] {
		return 1
	}
	return loopScalarOperands(i.Op)
}

func loopConstKey(i *ir.Instruction) (loopConstantKey, bool) {
	bits := i.Bits
	if bits == 0 {
		bits = 64
	}
	return loopConstantKey{bits, i.Imm}, i.Op == ir.OpConst && i.Symbol == "" && (bits == 32 || bits == 64)
}

// loopHomesOn enables constant homes. NYANJIT_INTERNAL_LOOP_HOMES=0
// disables them, to compare listings against lowering without them.
var loopHomesOn = os.Getenv("NYANJIT_INTERNAL_LOOP_HOMES") != "0"

func loopHomesEnabled(options compileOptions) bool {
	return loopHomesOn && !options.Harden && !onlineAllocation && targetArchitecture(options) == "arm64"
}

// loopHomeGraph returns the control-flow graph that plans constant homes, or
// nil when no loop can hold one. The opcode screen runs first: a program
// with no FP operand read from a constant pays one pass over its
// instructions and builds no graph. Nor does one whose every cycle calls.
// The graph itself finds the loops; the program's loop metadata would cost
// more than the graph.
func loopHomeGraph(b *loweringInput, options compileOptions) *variablePromoter {
	if !loopHomesEnabled(options) || b.facts == nil || b.control == nil {
		return nil
	}
	// Only FP operations, calls and Sets of FP Var homes can read an FP
	// constant; test the opcode before the operands.
	floatSets := b.homes != nil && len(b.homes.FloatHomes) != 0
	possible := false
	for i := range b.code {
		op := b.code[i].Op
		if loopScalarOperands(op) == 0 && op != ir.OpCallC && op != ir.OpCallGo && (op != ir.OpSet || !floatSets) {
			continue
		}
		if readsFPConstant(b, &b.code[i]) {
			possible = true
			break
		}
	}
	if !possible {
		return nil
	}
	for i := range b.control.Steps {
		if b.control.Steps[i].Term == ir.TermSwitch {
			return nil // the promotion CFG describes jump and branch edges only
		}
	}
	if !callFreeCycle(b) {
		return nil
	}
	pr := newVariablePromoter(b.source, b.facts, promotionPolicy{})
	pr.buildBlocks()
	if len(pr.headers) == 0 {
		pr.release()
		return nil
	}
	return pr
}

// callFreeCycle reports whether the blocks without calls form a cycle. An
// admitted loop iterates through one, so a program where every cycle calls
// is rejected without the graph. The blocks are those buildBlocks makes; a
// program with more than 64 blocks or 256 labels reports true.
func callFreeCycle(b *loweringInput) bool {
	control := b.source.Control
	var labelBlock [256]uint8
	var succ [64]uint64
	if control == nil || len(control.Labels) > len(labelBlock) {
		return true
	}
	free, n := uint64(0), 0
	for i := range control.Steps {
		step := &control.Steps[i]
		if step.IsLabel {
			labelBlock[step.Label] = uint8(n)
			continue
		}
		if n == len(succ) {
			return true
		}
		free |= 1 << n
		for pos := step.Start; pos < step.End; pos++ {
			switch b.code[pos].Op {
			case ir.OpCallC, ir.OpCallGo, ir.OpSyscall:
				free &^= 1 << n
			}
		}
		n++
	}
	n = 0
	for i := range control.Steps {
		step := &control.Steps[i]
		if step.IsLabel {
			continue
		}
		switch step.Term {
		case ir.TermJump:
			succ[n] = 1 << labelBlock[step.To]
		case ir.TermBranch:
			succ[n] = 1<<labelBlock[step.To] | 1<<labelBlock[step.Other]
		}
		n++
	}
	// Drop blocks with no successor left among the call-free blocks until
	// none drops. Every block that remains has one, so they hold a cycle.
	for changed := true; changed; {
		changed = false
		for m := free; m != 0; m &= m - 1 {
			if k := bits.TrailingZeros64(m); succ[k]&free == 0 {
				free &^= 1 << k
				changed = true
			}
		}
	}
	return free != 0
}

type loopConstantGroup struct {
	key  loopConstantKey
	uses int
}

type loopConstantBudget struct {
	peak, labels int
	first        int // block index plus one
}

// Scratch belongs to the live CFG and is released after emission, so none
// of the plan pointers can outlive it. Rejected loops need only the flags
// and the graph's existing traversal queue.
type loopHomeScratch struct {
	uses       []loopConstantUse
	demand     []int
	budgets    []loopConstantBudget
	next       []int
	groups     []loopConstantGroup
	groupIndex map[loopConstantKey]int
	plans      []loopConstantHomes
	registers  []loopConstantHome
	blocks     []*loopConstantHomes
	labels     []*loopConstantHomes
}

func (s *loopHomeScratch) release() {
	if s.uses == nil {
		return
	}
	clear(s.plans)
	clear(s.blocks)
	clear(s.labels)
	if bufferBytes(s.uses)+bufferBytes(s.demand)+bufferBytes(s.budgets)+
		bufferBytes(s.next)+bufferBytes(s.groups)+bufferBytes(s.plans)+bufferBytes(s.registers)+
		bufferBytes(s.blocks)+bufferBytes(s.labels) > scratchBufferLimit {
		*s = loopHomeScratch{}
	}
}

func (pr *variablePromoter) screenLoopConstants(b *loweringInput) []loopBlockFlags {
	if len(pr.headers) == 0 {
		return nil
	}
	// Predecessor counts and postorder are dead after building the graph.
	// Their buffers already have space for every block the gate can visit.
	flags := pr.scratch.counts[:len(pr.blocks)]
	clear(flags)
	queue := pr.scratch.post[:0]
	for _, parent := range pr.loopParent {
		if parent >= 0 {
			flags[parent] |= loopOuter
		}
	}
	for n, block := range pr.blocks {
		h := pr.loopOf[n]
		if h < 0 || flags[h]&loopOuter != 0 {
			continue
		}
		for i := block.start; i < block.end; i++ {
			switch b.code[i].Op {
			case ir.OpConst:
				flags[h] |= loopHasConstant
			case ir.OpCallC, ir.OpCallGo, ir.OpSyscall:
				flags[n] |= loopHasCall
				flags[h] |= loopContainsCall
			}
		}
	}
	for _, h := range pr.headers {
		if flags[h]&loopHasConstant != 0 && (flags[h]&loopContainsCall == 0 || pr.callFreeLatch(h, flags, &queue)) {
			flags[h] |= loopAdmitted
		}
	}
	return flags
}

func (pr *variablePromoter) loopHomePlan(b *loweringInput, fpBank []physReg, labelBlock []int) []*loopConstantHomes {
	flags := pr.screenLoopConstants(b)
	p := b.source
	// Check the FP input operands only after the per-loop constant and call
	// tests. This avoids initializing the full use analysis for integer loops
	// or loops where none of their FP operands is an in-loop constant.
	found := false
	for n, block := range pr.blocks {
		h := pr.loopOf[n]
		if h < 0 || flags[h]&loopAdmitted == 0 {
			continue
		}
		if blockHasLoopFPConstant(b, block) {
			flags[h] |= loopHasFPConstant
			found = true
		}
	}
	if !found {
		return nil
	}
	s := &pr.scratch.loopHomes
	clear(s.plans)
	s.plans, s.blocks, s.registers = s.plans[:0], s.blocks[:0], s.registers[:0]
	info := resetBuffer(&s.uses, len(p.Instructions))
	var operandBuffer [4]int
	for n := range p.Instructions {
		i := &p.Instructions[n]
		fpInputs := loopConstantOperandCount(i, b)
		if fpInputs > 0 && i.Op != ir.OpSet && i.Op != ir.OpFCompare && i.Op != ir.OpFToSigned && i.Op != ir.OpFToUnsigned ||
			i.Op == ir.OpFFromSigned || i.Op == ir.OpFFromUnsigned || i.Type.Kind == ir.VectorKind ||
			i.Op == ir.OpGet && b.homes != nil && b.homes.FloatHomes[i.Variable] {
			info[n].fp = true
		}
		for a, id := range i.InputsInto(operandBuffer[:0]) {
			u := &info[id]
			u.last = n
			fp := a < fpInputs || a > 0 && (i.Op == ir.OpCallC || i.Op == ir.OpCallGo) && abi.FloatPassing(i.Imm).Argument(a-1)
			if fp {
				u.fp = true
				if u.count >= 0 {
					u.count++
				}
			} else {
				u.count = -1
			}
		}
	}
	reject := func(ids []int) {
		for _, id := range ids {
			info[id].count = -1
		}
	}
	for i := range p.Control.Steps {
		s := &p.Control.Steps[i]
		if s.IsLabel {
			continue
		}
		reject(s.Values)
		reject(s.Args)
		reject(s.OtherArgs)
		reject(s.ResultParts)
		if (s.Term == ir.TermBranch || s.Term == ir.TermReturn) && s.Result >= 0 {
			info[s.Result].count = -1
		}
	}
	if p.Result >= 0 {
		info[p.Result].count = -1
	}
	reject(p.ResultParts)
	for _, v := range p.Variables {
		reject(v.Initial)
	}
	for _, s := range p.ScopeExits {
		reject(s.Exports)
		reject(s.Hidden)
	}

	budgets := resetBuffer(&s.budgets, len(pr.blocks))
	next := resetBuffer(&s.next, len(pr.blocks))
	demand := resetBuffer(&s.demand, len(p.Instructions)+1)
	for label, block := range labelBlock {
		h := pr.loopOf[block]
		if h < 0 || flags[h]&loopHasFPConstant == 0 {
			continue
		}
		nfp := 0
		for _, fp := range b.facts.LabelFloating(label) {
			if fp {
				nfp++
			}
		}
		budgets[h].labels = max(budgets[h].labels, nfp)
	}
	for n := len(pr.blocks) - 1; n >= 0; n-- {
		h := pr.loopOf[n]
		if h < 0 || flags[h]&loopHasFPConstant == 0 {
			continue
		}
		block, row := &pr.blocks[n], &budgets[h]
		demand[block.end] = 0
		next[n], row.first = row.first, n+1
		for pos := block.start; pos < block.end; pos++ {
			use := info[pos]
			if use.fp && use.last >= pos && p.Instructions[pos].Op != ir.OpLabelParam {
				demand[pos]++
				demand[min(use.last+1, block.end)]--
			}
		}
		live := 0
		for pos := block.start; pos < block.end; pos++ {
			live += demand[pos]
			row.peak = max(row.peak, live)
		}
	}
	for i, h := range pr.headers {
		row := &budgets[h]
		if row.first == 0 {
			continue
		}
		free := len(fpBank) - row.labels
		limit := min(free-4, free-row.peak-2)
		if limit <= 0 {
			continue
		}
		groups := s.constantGroups(pr.blocks, row.first, next, p.Instructions, info)
		if len(groups) == 0 {
			continue
		}
		if len(s.plans) == 0 {
			resetBuffer(&s.plans, len(pr.headers))
			resetBuffer(&s.blocks, len(pr.blocks))
		}
		home := &s.plans[i]
		start := len(s.registers)
		for r := len(fpBank) - 1; r >= 0 && len(s.registers)-start < min(limit, len(groups)); r-- {
			reg := fpBank[r]
			// Fixed FP call operands and results use V0–V7.
			if flags[h]&loopContainsCall != 0 && reg < backend.VectorRegister(8) {
				continue
			}
			home.mask[int(reg)/64] |= uint64(1) << (uint(reg) % 64)
			s.registers = append(s.registers, loopConstantHome{groups[len(s.registers)-start].key, reg})
		}
		if start != len(s.registers) {
			home.homes = s.registers[start:len(s.registers):len(s.registers)]
			for id := row.first; id != 0; id = next[id-1] {
				s.blocks[id-1] = home
			}
		}
	}
	return s.blocks
}

func blockHasLoopFPConstant(b *loweringInput, block promotionBlock) bool {
	for n := block.start; n < block.end; n++ {
		if readsFPConstant(b, &b.code[n]) {
			return true
		}
	}
	return false
}

// readsFPConstant reports whether i reads a constant that could take a home
// as one of its FP operands.
func readsFPConstant(b *loweringInput, i *ir.Instruction) bool {
	code := b.code
	if i.Op == ir.OpSet {
		// Most Sets store no constant; test that before the FloatHomes lookup.
		if _, ok := loopConstKey(&code[i.A]); !ok {
			return false
		}
	}
	switch loopConstantOperandCount(i, b) {
	case 3:
		if _, ok := loopConstKey(&code[i.C]); ok {
			return true
		}
		fallthrough
	case 2:
		if _, ok := loopConstKey(&code[i.B]); ok {
			return true
		}
		fallthrough
	case 1:
		_, ok := loopConstKey(&code[i.A])
		return ok
	}
	if i.Op == ir.OpCallC || i.Op == ir.OpCallGo {
		for a, id := range i.Args[1:] {
			if abi.FloatPassing(i.Imm).Argument(a) {
				if _, ok := loopConstKey(&code[id]); ok {
					return true
				}
			}
		}
	}
	return false
}

func (s *loopHomeScratch) constantGroups(blocks []promotionBlock, first int, next []int, code []instruction, uses []loopConstantUse) []loopConstantGroup {
	groups := s.groups[:0]
	if s.groupIndex == nil {
		s.groupIndex = make(map[loopConstantKey]int)
	}
	clear(s.groupIndex)
	for id := first; id != 0; id = next[id-1] {
		b := &blocks[id-1]
		for pos := b.start; pos < b.end; pos++ {
			if uses[pos].count <= 0 {
				continue
			}
			key, ok := loopConstKey(&code[pos])
			if !ok {
				continue
			}
			if at, ok := s.groupIndex[key]; ok {
				groups[at].uses += uses[pos].count
			} else {
				s.groupIndex[key] = len(groups)
				groups = append(groups, loopConstantGroup{key, uses[pos].count})
			}
		}
	}
	slices.SortStableFunc(groups, func(a, b loopConstantGroup) int { return b.uses - a.uses })
	s.groups = groups
	return groups
}

// loopBlockFlags are the per-block marks of the loop screen.
type loopBlockFlags = int

const (
	loopHasCall loopBlockFlags = 1 << iota
	loopVisited
	loopOuter
	loopHasConstant
	loopContainsCall
	loopAdmitted
	loopHasFPConstant
)

// callFreeLatch reports whether some latch of header's innermost loop is
// reachable from it through blocks without calls. The walk stays within the
// loop. Reaching the header again witnesses an iteration that executes no
// call, even when another latch calls.
func (pr *variablePromoter) callFreeLatch(header int, flags []loopBlockFlags, work *[]int) bool {
	if flags[header]&loopHasCall != 0 {
		return false
	}
	pending := append((*work)[:0], header)
	flags[header] |= loopVisited
	for at := 0; at < len(pending); at++ {
		block := &pr.blocks[pending[at]]
		for _, next := range block.succ[:block.nsucc] {
			if next == header {
				*work = pending[:0]
				return true
			}
			if pr.loopOf[next] == header && flags[next]&(loopHasCall|loopVisited) == 0 {
				flags[next] |= loopVisited
				pending = append(pending, next)
			}
		}
	}
	*work = pending[:0]
	return false
}
