package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Go pointers at Go-ABI boundaries (WordPointer words) in a
// ContextGoManaged function.
//
// Generated frames have no pointer maps, so the collector finds no pointer
// in them at a call. A Go pointer the function obtains, a WordPointer result
// of a Go call, is safe while it is only in a register and no call runs: no
// collection can start before the function calls again or returns, except
// at an async-safe point (async_safe.go), where the collector scans the
// registers and the frame conservatively and so roots it, and a result
// register the function returns it in is its caller's, which has the maps. checkPointerWords
// therefore proves, on the function as its front end wrote it (both tiers,
// with the stack-address check's reading of it), that a pointer-bound value
//
//   - is not live across any call or system call,
//   - is not stored by a plain store (OpStorePointer keeps the write
//     barrier), nor set in a Var or exported from a scope of a function that
//     calls (their homes would hold it across the calls),
//   - is not passed to a C call, a system call or a tail call, and
//   - is passed to a Go call, or returned, only at a WordPointer word.
//
// A value is pointer-bound when it is a WordPointer result of a Go call (the
// call or an OpCallResult), forward through Select, label parameters, Vars,
// casts and OpAdd, OpSub and OpAddScaled (interior pointers), or when it
// reaches a WordPointer word of a Go call or of a return, backward through
// Select, label parameters, Vars and casts. Constants (nil) are never
// pointer-bound. WordPointer entry parameters, and what flows from them, are
// rooted by the caller (Func's wrapper, Words) and exempt; checkPointerWords
// reports whether one of them is live across a call, which Bind's CallGo
// targets refuse, since a generated caller cannot root it.

// pointerWords returns the WordPointer arguments of sig (bit k for argument
// k) and whether result word result is a WordPointer.
func pointerWords(sig abi.Signature, result int) (args uint64, ptr bool) {
	for k, w := range sig.Params {
		if w.Kind == abi.WordPointer && k < 64 {
			args |= 1 << k
		}
	}
	return args, result < len(sig.Results) && sig.Results[result].Kind == abi.WordPointer
}

// returnWords records the values a return returns, word by word: none for
// result -1, a return in a function without a result.
func returnWords(c *stackAddressCheck, result int, parts []int) {
	if len(parts) == 0 {
		if result >= 0 {
			c.returned(result, 0)
		}
		return
	}
	for k, v := range parts {
		c.returned(v, k)
	}
}

// pointerCandidate reports whether a function with entry Signature sig and
// calls with ptr marks may hold a Go pointer at a boundary.
func pointerCandidate(sig abi.Signature) bool {
	for _, words := range [2][]abi.Word{sig.Params, sig.Results} {
		for _, w := range words {
			if w.Kind == abi.WordPointer {
				return true
			}
		}
	}
	return false
}

// checkPointerWords checks the Go pointers of the Go-managed function src
// describes, whose entry Signature is sig, as described above, and reports
// whether a WordPointer entry parameter is live across a call.
func checkPointerWords(src stackAddressSource, sig abi.Signature) (bool, error) {
	c, _ := readStackFunction(src)
	n := c.n
	sources := pointerCandidate(sig)
	for id := range n {
		v := &c.values[id]
		sources = sources || v.ptrArgs != 0 || v.ptrResult
	}
	if !sources {
		return false, nil
	}
	// Nodes past the values stand for Vars and label parameter slots, as
	// in provenance.
	nodes, varNode, slotNode := c.flowNodes()
	// Edges of the closure: forward[x] lists the nodes x flows to.
	forward := make([][]int32, nodes)
	link := func(from, to int32) {
		if from >= 0 && int(from) < nodes && to >= 0 && int(to) < nodes {
			forward[from] = append(forward[from], to)
		}
	}
	var backward [][]int32
	backward = make([][]int32, nodes)
	linkBack := func(from, to int32) {
		if from >= 0 && int(from) < nodes && to >= 0 && int(to) < nodes {
			backward[to] = append(backward[to], from)
		}
	}
	params := 0
	var rooted, bound, sink []bool
	rooted, bound, sink = make([]bool, nodes), make([]bool, nodes), make([]bool, nodes)
	for id := range n {
		v := &c.values[id]
		ops := c.operands(id)
		x := int32(id)
		switch v.op {
		case ir.OpParam:
			if params < len(sig.Params) && sig.Params[params].Kind == abi.WordPointer {
				rooted[id] = true
			}
			params++
		case ir.OpCallGo, ir.OpCallResult:
			bound[id] = v.ptrResult
		case ir.OpSelect:
			for k := 1; k < len(ops) && k < 3; k++ {
				link(ops[k], x)
				linkBack(ops[k], x)
			}
		case ir.OpCastUnsigned, ir.OpSignExtend:
			if len(ops) == 1 {
				link(ops[0], x)
				linkBack(ops[0], x)
			}
		case ir.OpAdd, ir.OpSub, ir.OpAddScaled:
			for _, y := range ops {
				link(y, x)
			}
		case ir.OpSet:
			if len(ops) == 1 && v.variable >= 0 {
				link(ops[0], varNode(v.variable))
				linkBack(ops[0], varNode(v.variable))
			}
		case ir.OpGet:
			if v.variable >= 0 {
				link(varNode(v.variable), x)
				linkBack(varNode(v.variable), x)
			}
		case ir.OpLabelParam:
			node := slotNode(c.blockOf[id], v.imm)
			link(node, x)
			linkBack(node, x)
		}
		if v.op == ir.OpCallGo {
			for k, y := range ops[min(1, len(ops)):] {
				if k < 64 && v.ptrArgs&(1<<k) != 0 && c.valid(y) {
					sink[y] = true
				}
			}
		}
	}
	for _, w := range c.writes {
		link(w.value, varNode(w.variable))
		linkBack(w.value, varNode(w.variable))
	}
	for _, e := range c.edges {
		for k, y := range c.edgeArgs[e.argStart : e.argStart+e.argCount] {
			if e.to >= 0 {
				node := slotNode(e.to, uint64(k))
				link(y, node)
				linkBack(y, node)
			}
		}
	}
	for _, r := range c.escapes {
		if r.role == stackReturned && int(r.variable) < len(sig.Results) && sig.Results[r.variable].Kind == abi.WordPointer && c.valid(r.value) {
			sink[r.value] = true
		}
	}
	spread := func(set []bool, edges [][]int32) {
		var work []int32
		for x, ok := range set {
			if ok {
				work = append(work, int32(x))
			}
		}
		for len(work) != 0 {
			x := work[len(work)-1]
			work = work[:len(work)-1]
			for _, y := range edges[x] {
				if !set[y] {
					set[y] = true
					work = append(work, y)
				}
			}
		}
	}
	spread(rooted, forward)
	spread(bound, forward)
	spread(sink, backward)
	isConst := func(x int32) bool { return int(x) < n && c.values[x].op == ir.OpConst }
	// A value bound to a pointer word and not derived from a rooted
	// parameter, or obtained from a Go call.
	pointer := func(x int32) bool {
		if !c.valid(x) || isConst(x) {
			return false
		}
		return bound[x] || sink[x] && !rooted[x]
	}
	describe := func(format string, x int32, args ...any) error {
		return unsupportedf("Go pointer at value %d "+format+" in a Go-managed function", append([]any{x}, args...)...)
	}
	for id := range n {
		v := c.values[id]
		for k, x := range c.operands(id) {
			if !pointer(x) {
				continue
			}
			switch role := stackOperandRole(v, k); role {
			case stackStored:
				return false, describe("is stored by a plain store at value %d; OpStorePointer stores Go pointers", x, id)
			case stackSet:
				if c.hasCalls {
					return false, describe("is set in Var %d at value %d of a function that calls", x, v.variable, id)
				}
			case stackCallC:
				return false, describe("is passed to the C call at value %d", x, id)
			case stackSyscall:
				return false, describe("is passed to the system call at value %d", x, id)
			case stackCallGo:
				if k == 0 || k > 64 || v.ptrArgs&(1<<(k-1)) == 0 {
					return false, describe("is passed to the Go call at value %d at a word that is not a WordPointer", x, id)
				}
			}
		}
	}
	for _, w := range c.writes {
		if c.hasCalls && pointer(w.value) {
			return false, describe("is the initial value of Var %d of a function that calls", w.value, w.variable)
		}
	}
	for _, x := range c.exports {
		if c.hasCalls && pointer(x.value) {
			return false, describe("is exported from scope %d of a function that calls", x.value, x.variable)
		}
	}
	for _, r := range c.escapes {
		if !pointer(r.value) {
			continue
		}
		switch {
		case r.role == stackReturned && (int(r.variable) >= len(sig.Results) || sig.Results[r.variable].Kind != abi.WordPointer):
			return false, describe("is returned at result word %d, which is not a WordPointer", r.value, r.variable)
		case r.role == stackTailCall:
			return false, describe("is passed to the tail call of segment %d", r.value, r.block)
		}
	}
	if x, call := c.liveAcrossCall(pointer); x >= 0 {
		return false, describe("is live across the call at value %d", x, call)
	}
	x, _ := c.liveAcrossCall(func(x int32) bool { return rooted[x] && !isConst(x) })
	return x >= 0, nil
}

// flowNodes returns the number of closure nodes, the values followed by
// one per Var and one per label parameter slot, with the node of a Var and
// of parameter index of a block.
func (c *stackAddressCheck) flowNodes() (int, func(int32) int32, func(int32, uint64) int32) {
	vars := 0
	slots := map[uint64]int32{}
	key := func(block int32, index uint64) uint64 { return uint64(block)<<32 | index&0xffffffff }
	for id := range c.n {
		v := &c.values[id]
		switch v.op {
		case ir.OpGet, ir.OpSet:
			vars = max(vars, int(v.variable)+1)
		}
	}
	for _, w := range c.writes {
		vars = max(vars, int(w.variable)+1)
	}
	for id := range c.n {
		if v := &c.values[id]; v.op == ir.OpLabelParam {
			if _, ok := slots[key(c.blockOf[id], v.imm)]; !ok {
				slots[key(c.blockOf[id], v.imm)] = int32(len(slots))
			}
		}
	}
	for _, e := range c.edges {
		for k := range e.argCount {
			if _, ok := slots[key(e.to, uint64(k))]; !ok && e.to >= 0 {
				slots[key(e.to, uint64(k))] = int32(len(slots))
			}
		}
	}
	n := int32(c.n)
	return c.n + vars + len(slots),
		func(v int32) int32 {
			if v < 0 {
				return -1
			}
			return n + v
		},
		func(block int32, index uint64) int32 {
			s, ok := slots[key(block, index)]
			if !ok {
				return -1
			}
			return n + int32(vars) + s
		}
}
