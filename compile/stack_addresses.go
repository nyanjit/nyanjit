package compile

import (
	"fmt"
	"sort"

	"github.com/nyanjit/nyanjit/ir"
)

// Stack-address provenance (docs/ir.md §4.5).
//
// In a ContextGoManaged function every call is a Go call: C calls go
// through a Go gateway, and Go's ABI preserves no register. A callee may
// grow or shrink the goroutine stack, and copystack moves the frame's words
// verbatim: the stack areas' contents move with the frame and stay right,
// but an address of them that the frame keeps in a spill, a home or memory
// across the call still points into the old stack. Generated frames have
// no pointer maps and no synchronous safe points, and an asynchronous stop
// at an async-safe point (async_safe.go) never moves or shrinks the stack,
// so nothing moves the stack between two calls.
//
// checkStackAddresses therefore proves that, in a Go-managed function that
// calls, no value that may hold an address of the function's stack areas
// is live across a call, and that such a value never leaves the function's
// values: it is never stored, set in a Var, exported from a scope, passed
// to a call or returned, except as a pointer-wide argument of a C call,
// which then takes the area bridge (stack_bridge.go) and gives the callee
// a copy of the areas. A Go-managed function never returns one, calls
// or not: the address dangles once the function returns, and its Go
// caller could take it for a pointer. An address computed again after the call
// (OpStackAddress) is the moved one. Label parameters carry provenance as
// the values they merge, so that the address Data.Index passes to its
// in-bounds block stays checkable; their own liveness is checked as any
// value's. In every context, OpStorePointer never stores to or stores a
// stack address: areas hold no Go pointers and the collector never scans
// them.
//
// Both tiers run the check on the function as its front end wrote it: the
// SSA pipeline in preparedSource, before switch desugaring, Var promotion,
// threading and legalization, and the baseline engine on its records once
// the function is recorded. No later pass may stretch a stack-derived
// value across a call (.agents/docs/ARCHITECTURE.md).
//
// Provenance is a three-state lattice, with an internal bottom for the
// fixed point. A value is
//   - clean when it does not depend on where the stack is: anything not
//     computed from an OpStackAddress, a loaded value (memory never holds
//     a stack address in a function the check accepts), a comparison, a
//     call's result;
//   - stack (definitely this frame's stack) when it is the frame's stack
//     position plus an offset the stack's movement does not change, modulo
//     2^w: an OpStackAddress, a sum of a stack and a clean value, a stack
//     minus a clean value, a truncation of a stack value, a stack value
//     rounded down to an alignment a move keeps (an OpAnd with a constant
//     that clears only bits below stackMoveGuarantee), a Select or label
//     parameter all of whose inputs are stack;
//   - maybe when it may depend on the stack's position in any other way: a
//     mix of stack and clean through a Select or a label parameter, or any
//     other arithmetic with a stack or maybe operand.
//
// Only stack - stack is clean again: the stack position cancels and leaves
// the offset between two addresses of the frame. The one other way out is a
// stack value masked by a constant below stackMoveAlignment, the low bits a
// move never changes. Anything else that could still encode an absolute
// stack position stays tainted, because the taint is only ever lost
// through those two rules: clean - stack is the negated
// position (maybe), stack + stack is twice it (maybe), and every operation
// with a maybe operand is maybe, so maybe - stack, which is clean - stack
// on some path, is maybe too.

// stackProvenance is a value's place in the lattice.
type stackProvenance uint8

const (
	// stackPending is the fixed point's bottom: a value that depends on a
	// stack address whose inputs are not all known yet.
	stackPending stackProvenance = iota
	stackClean
	stackFrame
	stackMaybe
)

// join merges the provenance of two values a Select or a label parameter
// may give: equal states stay, different known ones are maybe.
func (s stackProvenance) join(t stackProvenance) stackProvenance {
	switch {
	case s == stackPending || s == t:
		return t
	case t == stackPending:
		return s
	}
	return stackMaybe
}

// stackValue is one value of a stackAddressSource.
type stackValue struct {
	op ir.Opcode
	// bits is the result width; 0 for an instruction without a value.
	bits     uint8
	value    bool
	imm      uint64
	variable int32
	// symbol marks an OpConst whose value a symbol supplies: imm is not
	// the value.
	symbol bool
	// The Go pointer words of a call (pointer_words.go): ptrArgs marks the
	// WordPointer arguments of a Go call (bit k for Args[k+1]), and
	// ptrResult a Go call or OpCallResult whose result word is one.
	ptrArgs   uint64
	ptrResult bool
}

// stackMoveAlignment bounds the low address bits a goroutine stack move
// leaves unchanged. copystack (runtime/stack.go) copies the used part of
// the old stack to the top of the new one and shifts every frame address
// by delta = new.hi - old.hi. stackalloc returns stack{v, v+n} with n a
// power of two of at least fixedStack (stackMin 2048, rounded up to a
// power of two), and v is either a span base (mheap allocManual, page
// aligned: stackLarge and the dedicated-span path), a span base plus a
// multiple of n (stackpoolalloc carves fixedStack<<order elements from a
// page-aligned _StackCacheSize span), or a page-aligned sysAlloc (efence,
// stackFromSystem). So lo and hi, and delta, are multiples of at least 2048
// in Go 1.26 and 1.27. The clean rule uses 16, which keeps a wide margin should the
// runtime's minimum ever shrink.
const stackMoveAlignment = 16

// stackMoveGuarantee is the alignment every goroutine stack move keeps,
// fixedStack's 2048 (see stackMoveAlignment): a move adds a multiple d of
// it to every frame address, so for a mask m that keeps every bit from
// log2(stackMoveGuarantee) up, (a+d)&m = (a&m)+d, and an address rounded
// down by m is still the stack position plus an offset. It also bounds a
// stack area's alignment (checkStackAreas), since an area aligned at run
// time must keep its offset in the frame when the stack moves.
const stackMoveGuarantee = 2048

// stackRole is what an operand does with a value.
type stackRole uint8

const (
	// stackFlow: the operation computes its result from the operand.
	stackFlow stackRole = iota
	// stackAccess: the operand is the address an access reads or writes.
	stackAccess
	// stackRead: the operand is compared or tested, and the result keeps
	// none of its bits as a number (OpCompare, Select's condition).
	stackRead
	stackStored
	stackPointerStored
	stackSet
	stackCallC
	stackCallGo
	stackSyscall
	stackReturned
	stackTailCall
	stackOther
)

// stackAddressSource exposes a function's values and blocks to
// checkStackAddresses, as goTargetSource does for the Go-target proof.
// Both adapters read validated records in their front end's numbering.
type stackAddressSource interface {
	// stackShape returns the numbers of values and blocks.
	stackShape() (values, blocks int)
	// stackValue describes value id and appends its operands to inputs in
	// ir.Instruction.InputsInto order (none for scope markers, whose
	// captures are their Vars' initial values).
	stackValue(id int, inputs []int32) (stackValue, []int32)
	// stackBlock returns block b's instructions [first, end) and records
	// its terminator through c.edge, c.edgeArg, c.read and c.escape.
	stackBlock(b int, c *stackAddressCheck) (first, end int)
	// stackFacts records each Var's initial values (c.write) and each
	// scope exit's exports (c.export).
	stackFacts(c *stackAddressCheck)
}

type stackEdge struct {
	from, to           int32
	argStart, argCount int32
}

type stackUse struct {
	value, at int32
	role      stackRole
	// block, for terminator uses; at is then the block's end.
	block int32
	// variable or scope of a write or an export.
	variable int32
}

// stackAddressCheck is checkStackAddresses' state.
type stackAddressCheck struct {
	src stackAddressSource
	// goManaged: the function is ContextGoManaged, which never returns a
	// stack address; managed: it also calls, so the whitelist and the
	// liveness rule apply.
	goManaged bool
	managed   bool
	n         int
	values    []stackValue
	inStart   []int32
	inputs    []int32
	blockOf   []int32
	first     []int32
	end       []int32
	edges     []stackEdge
	edgeArgs  []int32
	reads     []stackUse
	escapes   []stackUse
	writes    []stackUse
	exports   []stackUse
	state     []stackProvenance
	// readNode is the Var or label parameter node a Get or an
	// OpLabelParam reads, or -1.
	readNode  []int32
	block     int32
	hasCalls  bool
	hasStores bool
	// pointerBits is the width of the function's stack addresses, the
	// target's pointer width.
	pointerBits uint8
}

func (c *stackAddressCheck) edge(to int) {
	c.edges = append(c.edges, stackEdge{from: c.block, to: int32(to), argStart: int32(len(c.edgeArgs))})
}

func (c *stackAddressCheck) edgeArg(v int) {
	c.edgeArgs = append(c.edgeArgs, int32(v))
	c.edges[len(c.edges)-1].argCount++
}

// read records a value the terminator of the current block reads.
func (c *stackAddressCheck) read(v int) {
	c.reads = append(c.reads, stackUse{value: int32(v), block: c.block, role: stackRead})
}

// returned records value v that the current block's return returns as result
// word k.
func (c *stackAddressCheck) returned(v, k int) {
	c.escapes = append(c.escapes, stackUse{value: int32(v), block: c.block, role: stackReturned, variable: int32(k)})
}

// escape records a value the terminator of the current block hands out.
func (c *stackAddressCheck) escape(v int, role stackRole) {
	c.escapes = append(c.escapes, stackUse{value: int32(v), block: c.block, role: role})
	if role == stackTailCall {
		c.hasCalls = true
	}
}

// write records value v as an initial value of Var variable declared at.
func (c *stackAddressCheck) write(variable, v, at int) {
	c.writes = append(c.writes, stackUse{value: int32(v), at: int32(at), variable: int32(variable), role: stackSet})
}

// export records value v exported from scope id.
func (c *stackAddressCheck) export(scope, v int) {
	c.exports = append(c.exports, stackUse{value: int32(v), variable: int32(scope), role: stackOther})
}

// stackCall reports whether op is a call that may move the goroutine stack.
func stackCall(op ir.Opcode) bool {
	switch op {
	case ir.OpCallC, ir.OpCallGo, ir.OpSyscall, ir.OpCheckpoint, ir.OpCheckpointStart:
		return true
	}
	return false
}

// stackOperandRole returns what operand k of op does with its value.
func stackOperandRole(v stackValue, k int) stackRole {
	switch v.op {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpVLoad, ir.OpAtomicLoad, ir.OpPrefetch:
		return stackAccess
	case ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64, ir.OpVStore,
		ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor, ir.OpAtomicSwap, ir.OpAtomicCompareSwap:
		if k == 0 {
			return stackAccess
		}
		return stackStored
	case ir.OpStorePointer:
		return stackPointerStored
	case ir.OpSet:
		return stackSet
	case ir.OpCallC:
		return stackCallC
	case ir.OpCallGo:
		return stackCallGo
	case ir.OpSyscall:
		return stackSyscall
	case ir.OpCompare, ir.OpFCompare:
		return stackRead
	case ir.OpSelect:
		if k == 0 {
			return stackRead
		}
		return stackFlow
	case ir.OpCheckpoint, ir.OpCheckpointStart:
		return stackOther
	}
	if v.value {
		return stackFlow
	}
	return stackOther
}

// checkStackAddresses checks the uses of stack addresses in the function
// src describes. managed says the function is ContextGoManaged, which never
// returns one; if it also calls, the whitelist and the liveness rule apply.
// The OpStorePointer rule applies in every context. It returns the check,
// whose provenance gives each C call's bridge masks (bridgeMasks), when
// the function is a Go-managed one that calls; otherwise nil.
func checkStackAddresses(src stackAddressSource, managed bool) (*stackAddressCheck, error) {
	c := newStackAddressCheck(src)
	if c == nil {
		return nil, nil
	}
	c.goManaged, c.managed = managed, managed && c.hasCalls
	if !managed && !c.hasStores {
		return nil, nil
	}
	c.provenance()
	if err := c.checkUses(); err != nil {
		return nil, err
	}
	if !c.managed {
		return nil, nil
	}
	if err := c.checkLiveness(); err != nil {
		return nil, err
	}
	return c, nil
}

// newStackAddressCheck reads the function src describes, or returns nil
// when it takes no stack address.
func newStackAddressCheck(src stackAddressSource) *stackAddressCheck {
	c, sources := readStackFunction(src)
	if !sources {
		return nil
	}
	return c
}

// readStackFunction reads the function src describes, and reports whether
// it takes a stack address.
func readStackFunction(src stackAddressSource) (*stackAddressCheck, bool) {
	n, nb := src.stackShape()
	c := &stackAddressCheck{src: src, n: n}
	c.values = make([]stackValue, n)
	c.inStart = make([]int32, n+1)
	sources := false
	for id := range n {
		c.inStart[id] = int32(len(c.inputs))
		c.values[id], c.inputs = src.stackValue(id, c.inputs)
		switch op := c.values[id].op; {
		case op == ir.OpStackAddress:
			if !sources {
				c.pointerBits = stackBits(c.values[id].bits)
			}
			sources = true
		case op == ir.OpStorePointer:
			c.hasStores = true
		case stackCall(op):
			c.hasCalls = true
		}
	}
	c.inStart[n] = int32(len(c.inputs))
	c.blockOf = make([]int32, n)
	c.first, c.end = make([]int32, nb), make([]int32, nb)
	for b := range nb {
		c.block = int32(b)
		first, end := src.stackBlock(b, c)
		c.first[b], c.end[b] = int32(first), int32(end)
		for id := max(first, 0); id < min(end, n); id++ {
			c.blockOf[id] = int32(b)
		}
	}
	src.stackFacts(c)
	return c, sources
}

// stackBits normalizes a value width: 0 is 64.
func stackBits(bits uint8) uint8 {
	if bits == 0 {
		return 64
	}
	return bits
}

// bridgeMasks returns the masks of C call id's arguments that the area
// bridge translates (c_area_bridge.go): bit k of stack marks a stack
// argument Args[1+k], translated always; bit k of maybe a maybe one,
// translated when it lies within the areas. Clean arguments pass as they
// are. checkUses has rejected a stack-derived target and narrow argument.
func (c *stackAddressCheck) bridgeMasks(id int) (stack, maybe uint16) {
	for k, x := range c.operands(id) {
		if k == 0 || !c.valid(x) {
			continue
		}
		switch c.state[x] {
		case stackFrame:
			stack |= 1 << (k - 1)
		case stackMaybe:
			maybe |= 1 << (k - 1)
		}
	}
	return stack, maybe
}

func (c *stackAddressCheck) operands(id int) []int32 {
	return c.inputs[c.inStart[id]:c.inStart[id+1]]
}

func (c *stackAddressCheck) valid(v int32) bool { return v >= 0 && int(v) < c.n }

// provenance computes every value's state. Values that do not depend on an
// OpStackAddress are clean; the others start pending and rise to a fixed
// point through a worklist over their users. Nodes past the values stand
// for Vars (the join of the values they are set to) and label parameters
// (the join of the arguments their edges pass), so that neither costs a
// product of writers and readers.
func (c *stackAddressCheck) provenance() {
	n := c.n
	// Vars and label parameter slots.
	vars := 0
	slots := map[uint64]int32{}
	slotKey := func(block int32, index uint64) uint64 { return uint64(block)<<32 | index&0xffffffff }
	for id := range n {
		v := &c.values[id]
		switch v.op {
		case ir.OpGet, ir.OpSet:
			vars = max(vars, int(v.variable)+1)
		case ir.OpLabelParam:
			key := slotKey(c.blockOf[id], v.imm)
			if _, ok := slots[key]; !ok {
				slots[key] = int32(len(slots))
			}
		}
	}
	for _, w := range c.writes {
		vars = max(vars, int(w.variable)+1)
	}
	varNode := func(v int32) int32 { return int32(n) + v }
	slotBase := int32(n + vars)
	nodes := n + vars + len(slots)
	// The inputs of each Var and slot node, and the users of every node.
	var deps [][2]int32 // {from, to}
	c.readNode = make([]int32, n)
	for id := range c.readNode {
		c.readNode[id] = -1
	}
	for id := range n {
		v := &c.values[id]
		switch {
		case v.op == ir.OpSet:
			if ops := c.operands(id); len(ops) == 1 && c.valid(ops[0]) && v.variable >= 0 {
				deps = append(deps, [2]int32{ops[0], varNode(v.variable)})
			}
		case v.op == ir.OpGet:
			if v.variable >= 0 {
				c.readNode[id] = varNode(v.variable)
				deps = append(deps, [2]int32{varNode(v.variable), int32(id)})
			}
		case v.op == ir.OpLabelParam:
			c.readNode[id] = slotBase + slots[slotKey(c.blockOf[id], v.imm)]
			deps = append(deps, [2]int32{c.readNode[id], int32(id)})
		case v.value:
			for _, x := range c.operands(id) {
				if c.valid(x) {
					deps = append(deps, [2]int32{x, int32(id)})
				}
			}
		}
	}
	for _, w := range c.writes {
		if c.valid(w.value) && w.variable >= 0 {
			deps = append(deps, [2]int32{w.value, varNode(w.variable)})
		}
	}
	for _, e := range c.edges {
		if e.to < 0 {
			continue
		}
		for k := range e.argCount {
			if slot, ok := slots[slotKey(e.to, uint64(k))]; ok && c.valid(c.edgeArgs[e.argStart+k]) {
				deps = append(deps, [2]int32{c.edgeArgs[e.argStart+k], slotBase + slot})
			}
		}
	}
	// CSR of users and of Var and slot inputs.
	userStart := make([]int32, nodes+1)
	inStart := make([]int32, nodes+1)
	for _, d := range deps {
		userStart[d[0]+1]++
		inStart[d[1]+1]++
	}
	for i := range nodes {
		userStart[i+1] += userStart[i]
		inStart[i+1] += inStart[i]
	}
	users := make([]int32, len(deps))
	ins := make([]int32, len(deps))
	ufill := append([]int32(nil), userStart[:nodes]...)
	ifill := append([]int32(nil), inStart[:nodes]...)
	for _, d := range deps {
		users[ufill[d[0]]] = d[1]
		ufill[d[0]]++
		ins[ifill[d[1]]] = d[0]
		ifill[d[1]]++
	}
	// Nodes that depend on a stack address start pending; the others are
	// clean.
	state := make([]stackProvenance, nodes)
	for i := range state {
		state[i] = stackClean
	}
	var work []int32
	for id := range n {
		if c.values[id].op == ir.OpStackAddress {
			state[id] = stackPending
			work = append(work, int32(id))
		}
	}
	for i := 0; i < len(work); i++ {
		for _, u := range users[userStart[work[i]]:userStart[work[i]+1]] {
			if state[u] == stackClean {
				state[u] = stackPending
				work = append(work, u)
			}
		}
	}
	// The fixed point: each node only rises, so each changes at most twice.
	queued := make([]bool, nodes)
	for _, w := range work {
		queued[w] = true
	}
	for len(work) != 0 {
		x := work[0]
		work = work[1:]
		queued[x] = false
		var next stackProvenance
		if int(x) < n {
			next = c.transfer(int(x), state)
		} else {
			// A Var or a label parameter: the join of its inputs.
			next = stackPending
			for _, in := range ins[inStart[x]:inStart[x+1]] {
				next = next.join(state[in])
			}
		}
		next = state[x].join(next)
		if next == state[x] {
			continue
		}
		state[x] = next
		for _, u := range users[userStart[x]:userStart[x+1]] {
			if !queued[u] && state[u] != stackClean {
				queued[u] = true
				work = append(work, u)
			}
		}
	}
	// A node still pending sits on a cycle that no stack or clean input
	// entered, which only unreachable code has: it is maybe.
	c.state = state[:n]
	for id := range c.state {
		if c.state[id] == stackPending {
			c.state[id] = stackMaybe
		}
	}
}

// transfer computes value id's state from its operands' states. Every rule
// is monotone over pending < clean, stack < maybe.
func (c *stackAddressCheck) transfer(id int, state []stackProvenance) stackProvenance {
	v := &c.values[id]
	ops := c.operands(id)
	in := func(k int) stackProvenance {
		if k >= len(ops) || !c.valid(ops[k]) {
			return stackClean
		}
		return state[ops[k]]
	}
	switch v.op {
	case ir.OpStackAddress:
		return stackFrame
	case ir.OpGet, ir.OpLabelParam:
		// A Get reads its Var's node and a label parameter its slot's
		// (provenance): the join of every value set or passed.
		if node := c.readNode[id]; node >= 0 {
			return state[node]
		}
		return stackClean
	case bOpCopy:
		// The engine's copy of a vector reinterpretation.
		return in(0)
	case ir.OpAdd, ir.OpSub:
		// stack + clean and clean + stack are the stack position plus an
		// offset; stack - clean is too; stack - stack is the offset
		// between two addresses of the frame. clean - stack (the negated
		// position) and stack + stack (twice it) are maybe.
		a, b := in(0), in(1)
		if a == stackMaybe || b == stackMaybe {
			return stackMaybe
		}
		if a == stackPending || b == stackPending {
			return stackPending
		}
		k := stackCoefficient(a)
		if v.op == ir.OpAdd {
			k += stackCoefficient(b)
		} else {
			k -= stackCoefficient(b)
		}
		return stackFromCoefficient(k)
	case ir.OpAddScaled:
		// A + B×Imm: a clean B, or B×0, adds an offset; a stack B with
		// scale 1 is an OpAdd. Any other scale of a stack B is maybe.
		a, b := in(0), in(1)
		if a == stackMaybe || b == stackMaybe {
			return stackMaybe
		}
		if a == stackPending || b == stackPending {
			return stackPending
		}
		k := stackCoefficient(a)
		switch {
		case b == stackClean || v.imm == 0:
		case v.imm == 1:
			k += stackCoefficient(b)
		default:
			return stackMaybe
		}
		return stackFromCoefficient(k)
	case ir.OpCastUnsigned:
		// A truncation keeps the position plus offset modulo 2^w, so a
		// difference at the narrower width still cancels. A widening
		// zero extension does not: the low bits wrap at the operand's
		// width depending on where the stack is.
		if ops := c.operands(id); len(ops) == 1 && c.valid(ops[0]) && v.bits <= c.values[ops[0]].bits {
			return in(0)
		}
		return stackTaint(in(0))
	case ir.OpSignExtend:
		// Only an extension from the operand's full width to the same
		// width is the identity; any other one depends on a bit of the
		// position.
		if ops := c.operands(id); len(ops) == 1 && c.valid(ops[0]) && uint64(v.bits) == v.imm && c.values[ops[0]].bits == v.bits {
			return in(0)
		}
		return stackTaint(in(0))
	case ir.OpSelect:
		// The condition picks one of two values without passing on its
		// own bits.
		return in(1).join(in(2))
	case ir.OpAnd:
		// The low bits of a stack address below stackMoveAlignment do
		// not change when the stack moves, so a stack value masked by a
		// constant with no bit at or above it, an alignment test such as
		// address & 15, is clean. Only a definitely-stack operand
		// qualifies: a maybe value may be a shift or other nonlinear
		// function of the position.
		for k := range 2 {
			if mask := ops[1-k]; c.valid(mask) && in(k) == stackFrame && c.stackMask(mask) {
				return stackClean
			}
		}
		// A mask that clears only bits below stackMoveGuarantee, such as
		// address & ^63 rounding down to an alignment above 16, keeps
		// the position: the result is still stack.
		for k := range 2 {
			if mask := ops[1-k]; c.valid(mask) && in(k) == stackFrame && c.stackRoundMask(mask, v.bits) {
				return stackFrame
			}
		}
	}
	if !v.value {
		return stackClean
	}
	switch stackOperandRole(*v, 0) {
	case stackAccess, stackRead, stackCallC, stackCallGo, stackSyscall, stackOther:
		// Loads, atomics, comparisons and calls: memory never holds a
		// stack address in a function the check accepts, a comparison is
		// 0 or 1, and a call's result is its callee's.
		return stackClean
	}
	// Any other operation: tainted if any operand is.
	result := stackClean
	for k := range ops {
		switch in(k) {
		case stackFrame, stackMaybe:
			return stackMaybe
		case stackPending:
			result = stackPending
		}
	}
	return result
}

// stackMask reports whether value id is a constant mask with no bit at or
// above stackMoveAlignment.
func (c *stackAddressCheck) stackMask(id int32) bool {
	v := &c.values[id]
	return v.op == ir.OpConst && !v.symbol && v.imm&^(stackMoveAlignment-1) == 0
}

// stackRoundMask reports whether value id is a constant mask that keeps
// every bit of a bits-wide value from log2(stackMoveGuarantee) up, so that
// masking a stack address with it commutes with every stack move.
func (c *stackAddressCheck) stackRoundMask(id int32, bits uint8) bool {
	v := &c.values[id]
	if v.op != ir.OpConst || v.symbol || bits == 0 || bits > 64 {
		return false
	}
	high := ^uint64(stackMoveGuarantee - 1)
	if bits < 64 {
		high &= 1<<bits - 1
	}
	return v.imm&high == high
}

func stackTaint(s stackProvenance) stackProvenance {
	if s == stackFrame {
		return stackMaybe
	}
	return s
}

// stackCoefficient is the multiple of the stack position a clean or stack
// value holds.
func stackCoefficient(s stackProvenance) int {
	if s == stackFrame {
		return 1
	}
	return 0
}

func stackFromCoefficient(k int) stackProvenance {
	switch k {
	case 0:
		return stackClean
	case 1:
		return stackFrame
	}
	return stackMaybe
}

// checkUses applies the OpStorePointer rule and, in a Go-managed function
// that calls, the whitelist: a stack or maybe value may only be an access's
// address, an operand of arithmetic, a comparison or a Select, a branch's
// or switch's operand, or a label argument. Values are checked in order,
// then the Vars' initial values, scope exports and terminators.
func (c *stackAddressCheck) checkUses() error {
	for id := range c.n {
		v := c.values[id]
		for k, x := range c.operands(id) {
			if !c.valid(x) || c.state[x] == stackClean {
				continue
			}
			role := stackOperandRole(v, k)
			if role == stackPointerStored {
				return fmt.Errorf("stack address at value %d reaches StorePointer at value %d; stack areas hold no Go pointers: %w", x, id, ErrInvalidFunction)
			}
			if !c.managed {
				continue
			}
			switch role {
			case stackFlow, stackAccess, stackRead:
				continue
			case stackStored:
				return stackManagedError("is stored at value %d", x, id)
			case stackSet:
				return stackManagedError("is set in Var %d at value %d", x, v.variable, id)
			case stackCallC:
				// The area bridge (c_area_bridge.go) passes the C callee
				// addresses in a copy of the areas, which the stack
				// never moves under. It translates pointer-wide
				// arguments only, and calls the target it is given.
				if k == 0 {
					return stackManagedError("is the target of the C call at value %d", x, id)
				}
				if stackBits(c.values[x].bits) != c.pointerBits {
					return stackManagedError("is a %d-bit argument of the C call at value %d", x, stackBits(c.values[x].bits), id)
				}
				continue
			case stackCallGo:
				return stackManagedError("is passed to the Go call at value %d", x, id)
			case stackSyscall:
				return stackManagedError("is passed to the system call at value %d", x, id)
			}
			return stackManagedError("is used by %s at value %d", x, v.op, id)
		}
	}
	if !c.goManaged {
		return nil
	}
	for _, x := range c.escapes {
		if x.role == stackReturned && c.valid(x.value) && c.state[x.value] != stackClean {
			// The frame is gone once the function returns, with or
			// without calls, and its Go caller cannot tell the dangling
			// address from a pointer.
			return stackManagedError("is returned by segment %d", x.value, x.block)
		}
	}
	if !c.managed {
		return nil
	}
	for _, w := range c.writes {
		if c.valid(w.value) && c.state[w.value] != stackClean {
			return stackManagedError("is the initial value of Var %d declared at value %d", w.value, w.variable, w.at)
		}
	}
	for _, x := range c.exports {
		if c.valid(x.value) && c.state[x.value] != stackClean {
			return stackManagedError("is exported from scope %d", x.value, x.variable)
		}
	}
	for _, x := range c.escapes {
		if !c.valid(x.value) || c.state[x.value] == stackClean {
			continue
		}
		switch x.role {
		case stackReturned:
			continue
		case stackTailCall:
			return stackManagedError("is passed to the tail call of segment %d", x.value, x.block)
		}
		return stackManagedError("is used by the terminator of segment %d", x.value, x.block)
	}
	return nil
}

func stackManagedError(format string, value int32, args ...any) error {
	return unsupportedf("stack address at value %d "+format+" in a Go-managed function", append([]any{value}, args...)...)
}

// checkLiveness reports a stack or maybe value that is live across a call.
// For each such value, it walks back from each use to the definition: a
// call between them on the use's block, on any block the walk passes
// whole, or after the definition on its own block is a violation. A label
// parameter is defined where its block starts, wherever its OpLabelParam
// stands. Values are visited in order, so the error names the first one.
func (c *stackAddressCheck) checkLiveness() error {
	if x, call := c.liveAcrossCall(func(x int32) bool { return c.state[x] != stackClean }); x >= 0 {
		return stackManagedError("is live across the call at value %d", x, call)
	}
	return nil
}

// liveAcrossCall returns the first value that tainted marks and that is
// live across a call, with that call, or -1: it walks back from each use
// of such a value to its definition, and a call between them on the use's
// block, on any block the walk passes whole, or after the definition on its
// own block is a crossing. A label parameter is defined where its block
// starts, wherever its OpLabelParam stands.
func (c *stackAddressCheck) liveAcrossCall(tainted func(int32) bool) (int32, int32) {
	nb := len(c.first)
	// The calls of each block, in order.
	callStart := make([]int32, nb+1)
	var calls []int32
	for b := range nb {
		callStart[b] = int32(len(calls))
		for id := max(c.first[b], 0); id < min(c.end[b], int32(c.n)); id++ {
			if stackCall(c.values[id].op) {
				calls = append(calls, id)
			}
		}
	}
	callStart[nb] = int32(len(calls))
	// callIn returns a call of block b strictly between lo and hi, or -1.
	callIn := func(b, lo, hi int32) int32 {
		list := calls[callStart[b]:callStart[b+1]]
		i := sort.Search(len(list), func(i int) bool { return list[i] > lo })
		if i < len(list) && list[i] < hi {
			return list[i]
		}
		return -1
	}
	// Predecessors.
	predStart := make([]int32, nb+1)
	for _, e := range c.edges {
		if e.to >= 0 && int(e.to) < nb {
			predStart[e.to+1]++
		}
	}
	for b := range nb {
		predStart[b+1] += predStart[b]
	}
	preds := make([]int32, predStart[nb])
	fill := append([]int32(nil), predStart[:nb]...)
	for _, e := range c.edges {
		if e.to >= 0 && int(e.to) < nb {
			preds[fill[e.to]] = e.from
			fill[e.to]++
		}
	}
	// The uses of every tainted value: {value, block, position}.
	var uses [][3]int32
	add := func(x, b, at int32) {
		if c.valid(x) && tainted(x) {
			uses = append(uses, [3]int32{x, b, at})
		}
	}
	for id := range c.n {
		for _, x := range c.operands(id) {
			add(x, c.blockOf[id], int32(id))
		}
	}
	for _, r := range c.reads {
		add(r.value, r.block, c.end[r.block])
	}
	for _, r := range c.escapes {
		add(r.value, r.block, c.end[r.block])
	}
	for _, e := range c.edges {
		for _, x := range c.edgeArgs[e.argStart : e.argStart+e.argCount] {
			add(x, e.from, c.end[e.from])
		}
	}
	sort.SliceStable(uses, func(i, j int) bool { return uses[i][0] < uses[j][0] })
	visited := make([]int32, nb)
	for i := range visited {
		visited[i] = -1
	}
	var work []int32
	for _, u := range uses {
		x, b, at := u[0], u[1], u[2]
		home := c.blockOf[x]
		def := x
		if c.values[x].op == ir.OpLabelParam {
			def = c.first[home] - 1
		}
		if b == home && at > def {
			if call := callIn(b, def, at); call >= 0 {
				return x, call
			}
			continue
		}
		if call := callIn(b, c.first[b]-1, at); call >= 0 {
			return x, call
		}
		work = append(work[:0], preds[predStart[b]:predStart[b+1]]...)
		for len(work) != 0 {
			p := work[len(work)-1]
			work = work[:len(work)-1]
			if visited[p] == x {
				continue
			}
			visited[p] = x
			if p == home {
				if call := callIn(p, def, c.end[p]); call >= 0 {
					return x, call
				}
				continue
			}
			if callStart[p] != callStart[p+1] {
				return x, calls[callStart[p]]
			}
			work = append(work, preds[predStart[p]:predStart[p+1]]...)
		}
	}
	return -1, -1
}

// stackAddressCandidate reports whether a function with stack areas needs
// checkStackAddresses: a Go-managed one, or one that stores Go pointers.
func stackAddressCandidate(managed, storePointers bool) bool {
	return managed || storePointers
}

// irStackSource is the stackAddressSource of a validated program.
type irStackSource struct {
	p          *ir.Program
	labelBlock []int32
	segments   []int
	buffer     [4]int
	seen       map[*ir.PredicateExpr]bool
}

func newIRStackSource(p *ir.Program) *irStackSource {
	s := &irStackSource{p: p}
	if p.Control == nil {
		return s
	}
	s.labelBlock = make([]int32, len(p.Control.Labels))
	for i := range s.labelBlock {
		s.labelBlock[i] = -1
	}
	var pending []int
	for index := range p.Control.Steps {
		step := &p.Control.Steps[index]
		if step.IsLabel {
			pending = append(pending, step.Label)
			continue
		}
		for _, l := range pending {
			if l >= 0 && l < len(s.labelBlock) {
				s.labelBlock[l] = int32(len(s.segments))
			}
		}
		pending = pending[:0]
		s.segments = append(s.segments, index)
	}
	return s
}

func (s *irStackSource) stackShape() (int, int) {
	if s.p.Control == nil {
		return len(s.p.Instructions), 1
	}
	return len(s.p.Instructions), len(s.segments)
}

func (s *irStackSource) stackValue(id int, inputs []int32) (stackValue, []int32) {
	ins := &s.p.Instructions[id]
	v := stackValue{op: ins.Op, value: ins.Op.ProducesValue(), imm: ins.Imm, variable: int32(ins.Variable), bits: selectedInstructionBits(*ins), symbol: ins.Symbol != ""}
	switch {
	case ins.Op == ir.OpCallGo && ins.Signature != nil:
		v.ptrArgs, v.ptrResult = pointerWords(*ins.Signature, 0)
	case ins.Op == ir.OpCallResult && ins.A >= 0 && ins.A < id:
		if call := &s.p.Instructions[ins.A]; call.Op == ir.OpCallGo && call.Signature != nil {
			_, v.ptrResult = pointerWords(*call.Signature, int(ins.Imm))
		}
	}
	if ins.Op == ir.OpScopeEnter || ins.Op == ir.OpScopeLeave {
		return v, inputs
	}
	for _, x := range ins.InputsInto(s.buffer[:0]) {
		inputs = append(inputs, int32(x))
	}
	return v, inputs
}

func (s *irStackSource) block(label int) int {
	if label < 0 || label >= len(s.labelBlock) {
		return -1
	}
	return int(s.labelBlock[label])
}

func (s *irStackSource) stackBlock(b int, c *stackAddressCheck) (int, int) {
	p := s.p
	if p.Control == nil {
		returnWords(c, p.Result, p.ResultParts)
		return 0, len(p.Instructions)
	}
	step := &p.Control.Steps[s.segments[b]]
	edge := func(label int, args []int) {
		c.edge(s.block(label))
		for _, x := range args {
			c.edgeArg(x)
		}
	}
	switch step.Term {
	case ir.TermJump:
		edge(step.To, step.Args)
	case ir.TermBranch:
		edge(step.To, step.Args)
		edge(step.Other, step.OtherArgs)
		for _, x := range step.Values {
			c.read(x)
		}
		if s.seen == nil {
			s.seen = make(map[*ir.PredicateExpr]bool)
		}
		clear(s.seen)
		work := []*ir.PredicateExpr{step.Predicate}
		for len(work) != 0 {
			node := work[len(work)-1]
			work = work[:len(work)-1]
			if node == nil || s.seen[node] {
				continue
			}
			s.seen[node] = true
			if node.Kind == ir.PredicateCompare {
				c.read(node.Value)
				if node.WithValue {
					c.read(node.Other)
				}
				if node.HasAnchor {
					c.read(node.Anchor)
				}
			}
			work = append(work, node.Left, node.Right)
		}
	case ir.TermSwitch:
		edge(step.To, step.Args)
		for _, label := range step.Cases {
			edge(label, step.Args)
		}
		c.read(step.Selector)
	case ir.TermReturn:
		returnWords(c, step.Result, step.ResultParts)
	case ir.TermTailCall:
		for _, x := range step.Args {
			c.escape(x, stackTailCall)
		}
	default:
		for _, x := range step.Args {
			c.escape(x, stackOther)
		}
	}
	return step.Start, step.End
}

func (s *irStackSource) stackFacts(c *stackAddressCheck) {
	for v := range s.p.Variables {
		variable := &s.p.Variables[v]
		for _, x := range variable.Initial {
			c.write(v, x, variable.Declaration)
		}
	}
	for _, exit := range s.p.ScopeExits {
		for _, x := range exit.Exports {
			c.export(exit.ID, x)
		}
	}
}

// checkProgramStackAddresses runs checkStackAddresses on a validated
// program for the SSA pipeline.
func checkProgramStackAddresses(p *ir.Program, options compileOptions) error {
	if len(p.StackAreas) == 0 {
		return nil
	}
	stores := false
	for i := range p.Instructions {
		stores = stores || p.Instructions[i].Op == ir.OpStorePointer
	}
	if !stackAddressCandidate(options.ManagedCalls, stores) {
		return nil
	}
	// The masks of the bridged C calls come from the legalized program
	// (planStackBridges), whose value IDs selection keeps.
	_, err := checkStackAddresses(newIRStackSource(p), options.ManagedCalls)
	return err
}

// baselineStackSource is the stackAddressSource of the baseline engine's
// records, read before analysis rewrites them: edges still name labels.
type baselineStackSource struct {
	e    *baselineEngine
	seen []bool
	work []int32
}

func (s *baselineStackSource) stackShape() (int, int) { return len(s.e.recs), len(s.e.blocks) }

func (s *baselineStackSource) stackValue(id int, inputs []int32) (stackValue, []int32) {
	e := s.e
	r := &e.recs[id]
	shape := &baselineShapes[r.op]
	v := stackValue{op: r.op, value: shape.value, imm: r.imm, bits: r.bits, variable: -1, symbol: r.fl&rfSymbol != 0}
	switch r.op {
	case bOpVLoad:
		v.op = ir.OpVLoad
	case bOpVStore:
		v.op = ir.OpVStore
	case ir.OpGet, ir.OpSet:
		v.variable = int32(r.x)
	case ir.OpCallC, ir.OpCallGo, ir.OpSyscall, ir.OpCheckpointStart:
		if sig := e.listedSignature(uint32(id)); r.op == ir.OpCallGo && sig != nil {
			v.ptrArgs, v.ptrResult = pointerWords(*sig, 0)
		}
		for _, x := range e.args[r.x : r.x+uint32(r.n)] {
			inputs = append(inputs, int32(x))
		}
		return v, inputs
	case ir.OpCallResult:
		if sig := e.listedSignature(r.x); e.recs[r.x].op == ir.OpCallGo && sig != nil {
			_, v.ptrResult = pointerWords(*sig, int(r.imm))
		}
	}
	for k, x := range [3]uint32{r.a, r.b, r.c} {
		if k < int(shape.operands) && x != noValue {
			inputs = append(inputs, int32(x))
		}
	}
	return v, inputs
}

func (s *baselineStackSource) block(label int32) int {
	if label < 0 || int(label) >= len(s.e.labelBlock) {
		return -1
	}
	return int(s.e.labelBlock[label])
}

func (s *baselineStackSource) stackBlock(b int, c *stackAddressCheck) (int, int) {
	e := s.e
	blk := &e.blocks[b]
	edge := func(label int32, start, n uint32) {
		c.edge(s.block(label))
		for _, x := range e.args[start : start+n] {
			c.edgeArg(int(x))
		}
	}
	switch blk.term {
	case ir.TermJump:
		edge(blk.to, blk.argStart, blk.nArgs)
	case ir.TermAccess:
		edge(blk.to, blk.argStart, blk.nArgs)
		edge(blk.other, blk.argOther, blk.nOther)
	case ir.TermBranch:
		edge(blk.to, blk.argStart, blk.nArgs)
		edge(blk.other, blk.argOther, blk.nOther)
		if len(s.seen) < len(e.preds) {
			s.seen = make([]bool, len(e.preds))
		}
		work := append(s.work[:0], blk.pred)
		var visited []int32
		for len(work) != 0 {
			i := work[len(work)-1]
			work = work[:len(work)-1]
			if i < 0 || int(i) >= len(e.preds) || s.seen[i] {
				continue
			}
			s.seen[i] = true
			visited = append(visited, i)
			p := &e.preds[i]
			switch p.kind {
			case ir.PredicateCompare:
				c.read(int(p.value))
				if p.withValue {
					c.read(int(p.other))
				}
				if p.hasAnchor {
					c.read(int(p.anchor))
				}
			default:
				work = append(work, p.left, p.right)
			}
		}
		for _, i := range visited {
			s.seen[i] = false
		}
		s.work = work[:0]
	case ir.TermSwitch:
		edge(blk.to, blk.argStart, blk.nArgs)
		for _, label := range e.cases[blk.caseStart : blk.caseStart+blk.nCases] {
			edge(label, blk.argStart, blk.nArgs)
		}
		c.read(int(blk.result))
	case ir.TermReturn:
		if parts := e.returnParts(blk); parts != nil {
			for k, v := range parts {
				c.returned(int(v), k)
			}
		} else {
			c.returned(int(blk.result), 0)
		}
	case ir.TermTailCall:
		for _, x := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			c.escape(int(x), stackTailCall)
		}
	default:
		for _, x := range e.args[blk.argStart : blk.argStart+blk.nArgs] {
			c.escape(int(x), stackOther)
		}
	}
	return int(blk.first), int(blk.end)
}

func (s *baselineStackSource) stackFacts(c *stackAddressCheck) {
	e := s.e
	for v := range e.vars {
		variable := &e.vars[v]
		for k := range int(variable.parts) {
			c.write(v, int(variable.initial[k]), int(variable.decl))
		}
	}
	for i := range e.scopes {
		scope := &e.scopes[i]
		if scope.block < 0 {
			continue
		}
		for _, x := range e.args[scope.exportsStart : scope.exportsStart+scope.nx] {
			c.export(scope.id, int(x))
		}
	}
}

// checkStackAddresses runs checkStackAddresses on the engine's records,
// and records the C calls that go through the area bridge with their
// masks (e.areaBridges), for which the frame reserves the call record.
func (e *baselineEngine) checkStackAddresses() error {
	clear(e.areaBridges)
	e.stack.reserveRecord(0)
	if len(e.stack.areas) == 0 || !stackAddressCandidate(e.options.ManagedCalls, e.storePointers) {
		return nil
	}
	c, err := checkStackAddresses(&baselineStackSource{e: e}, e.options.ManagedCalls)
	if err != nil || c == nil {
		return err
	}
	count := 0
	for id := range e.recs {
		r := &e.recs[id]
		if r.op != ir.OpCallC {
			continue
		}
		stack, maybe := c.bridgeMasks(id)
		if stack|maybe == 0 {
			continue
		}
		n := int(r.n) - 1
		if e.callFloats(r) != 0 {
			// The adapter is the C callee, and the target its first
			// argument.
			stack, maybe, n = stack<<1, maybe<<1, n+1
		}
		if e.areaBridges == nil {
			e.areaBridges = make(map[uint32]areaBridgeMasks)
		}
		e.areaBridges[uint32(id)] = areaBridgeMasks{stack: stack, maybe: maybe}
		count = max(count, n)
	}
	if len(e.areaBridges) != 0 {
		e.stack.reserveRecord(int32(areaRecordWords(count)))
	}
	return nil
}
