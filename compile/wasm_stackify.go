package compile

import (
	"slices"
	"sync"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	targetwasm "github.com/nyanjit/nyanjit/backend/target/wasm"
)

// RegStackify (.agents/docs/wasm-target-design.md, section 2, item 5, after
// LLVM's WebAssemblyRegStackify): the emitter writes every value to its
// local and reads it back, and this pass keeps a value on the operand stack
// instead where that is the same program. It drops a candidate local.set
// (the definition of a value's own local, wasmEmitter.setDefined) and the
// one local.get that reads it, in one of two ways:
//
//   - in place, when the code between them, as it is by then, leaves the
//     operand stack as it found it and never takes a value from beneath (a
//     net stack effect of 0, and at least 0 at every prefix), so that the
//     value is on top where the get was;
//   - otherwise by moving the definition, as LLVM does: the instructions
//     that compute the value (its tree: the shortest run before the set
//     that leaves one value and takes none from beneath) sink to where the
//     get was, when the tree has no effect but its value (wasmPure: no
//     memory access, call, trap, global access or local write), the code
//     between is pure or local accesses only, and none of it writes a
//     local the tree reads. The tree then computes the same value at the
//     get, with the operand stack as the get had it, and nothing it moves
//     past has an effect, so no side effect is reordered.
//
// Each removal is checked on the code the earlier ones left (a list in
// program order, which moves relink), so each turns a valid body into an
// equivalent one; gets are taken in order, so the operands of one
// instruction, defined in order, all go. A definition read more than once,
// whose first read follows it at once, becomes a local.tee.
//
// The code between, and a moved tree, must be straight-line instructions
// of known stack effect (wasmEffect): a block, loop, if, else, end, branch,
// return or unreachable stops a candidate, and so does a span longer than
// wasmStackifySpan, which bounds the pass's cost. A move never leaves its
// block's straight-line code.

// wasmStackifySpan is the most instructions between a candidate's set and
// its get.
const wasmStackifySpan = 512

// wasmStackifyEnabled turns the pass off, and wasmStackifyMoves its moves,
// for the size comparison of the tests (TestWasmStackifySize).
var wasmStackifyEnabled, wasmStackifyMoves = true, true

// wasmEffects are the stack effects of the instructions the emitter writes
// without an immediate or with a lane: pops and pushes.
var wasmEffects = sync.OnceValue(func() map[targetwasm.Opcode][2]uint8 {
	m := map[targetwasm.Opcode][2]uint8{
		targetwasm.Drop: {1, 0}, targetwasm.Select: {3, 1},
		targetwasm.I32Eqz: {1, 1}, targetwasm.I64Eqz: {1, 1},
		targetwasm.I32Clz: {1, 1}, targetwasm.I32Ctz: {1, 1}, targetwasm.I32Popcnt: {1, 1},
		targetwasm.I64Clz: {1, 1}, targetwasm.I64Ctz: {1, 1}, targetwasm.I64Popcnt: {1, 1},
		targetwasm.I32WrapI64: {1, 1}, targetwasm.I64ExtendI32S: {1, 1}, targetwasm.I64ExtendI32U: {1, 1},
		targetwasm.I32Extend8S: {1, 1}, targetwasm.I32Extend16S: {1, 1},
		targetwasm.I64Extend8S: {1, 1}, targetwasm.I64Extend16S: {1, 1}, targetwasm.I64Extend32S: {1, 1},
		targetwasm.I32ReinterpretF32: {1, 1}, targetwasm.I64ReinterpretF64: {1, 1},
		targetwasm.F32ReinterpretI32: {1, 1}, targetwasm.F64ReinterpretI64: {1, 1},
		targetwasm.F32DemoteF64: {1, 1}, targetwasm.F64PromoteF32: {1, 1},
		targetwasm.F32Sqrt: {1, 1}, targetwasm.F64Sqrt: {1, 1},
		targetwasm.F32Neg: {1, 1}, targetwasm.F64Neg: {1, 1}, targetwasm.F32Abs: {1, 1}, targetwasm.F64Abs: {1, 1},
		targetwasm.I32Load8U: {1, 1}, targetwasm.I32Load16U: {1, 1}, targetwasm.I32Load: {1, 1}, targetwasm.I64Load: {1, 1},
		targetwasm.I32Store8: {2, 0}, targetwasm.I32Store16: {2, 0}, targetwasm.I32Store: {2, 0}, targetwasm.I64Store: {2, 0},
		targetwasm.F32Store: {2, 0}, targetwasm.F64Store: {2, 0},
		targetwasm.I32DivU: {2, 1}, targetwasm.I32DivS: {2, 1}, targetwasm.I32RemU: {2, 1}, targetwasm.I32RemS: {2, 1},
		targetwasm.I64DivU: {2, 1}, targetwasm.I64DivS: {2, 1}, targetwasm.I64RemU: {2, 1}, targetwasm.I64RemS: {2, 1},
		targetwasm.V128Load: {1, 1}, targetwasm.V128Store: {2, 0},
		targetwasm.V128And: {2, 1}, targetwasm.V128Or: {2, 1}, targetwasm.V128Xor: {2, 1}, targetwasm.V128Not: {1, 1},
		targetwasm.V128Bitselect: {3, 1},
		targetwasm.F32x4Sqrt:     {1, 1}, targetwasm.F64x2Sqrt: {1, 1},
		targetwasm.F32x4ConvertI32x4S: {1, 1}, targetwasm.F32x4ConvertI32x4U: {1, 1},
		targetwasm.I32x4TruncSatF32x4S: {1, 1}, targetwasm.I32x4TruncSatF32x4U: {1, 1},
		targetwasm.I8x16NarrowI16x8S: {2, 1}, targetwasm.I8x16NarrowI16x8U: {2, 1},
		targetwasm.I16x8NarrowI32x4S: {2, 1}, targetwasm.I16x8NarrowI32x4U: {2, 1},
	}
	binary := func(ops ...targetwasm.Opcode) {
		for _, o := range ops {
			if o != 0 {
				m[o] = [2]uint8{2, 1}
			}
		}
	}
	unary := func(ops ...targetwasm.Opcode) {
		for _, o := range ops {
			if o != 0 {
				m[o] = [2]uint8{1, 1}
			}
		}
	}
	for _, pair := range wasmBinaryOps {
		binary(pair[:]...)
	}
	for _, pair := range wasmShiftOps {
		binary(pair[:]...)
	}
	for _, pair := range wasmCompareOps {
		binary(pair[:]...)
	}
	for _, pair := range wasmFloatOps {
		binary(pair[:]...)
	}
	for id, pair := range wasmFloatIntrinsics {
		if id == intrinsic.FCopySign {
			binary(pair[:]...)
		} else {
			unary(pair[:]...)
		}
	}
	for _, pair := range wasmFloatCompares {
		binary(pair[:]...)
	}
	for _, pair := range wasmVectorFloatCompares {
		binary(pair[:]...)
	}
	for _, ops := range wasmVectorBinary {
		binary(ops[:]...)
	}
	for _, ops := range wasmVectorShifts {
		binary(ops[:]...)
	}
	for _, ops := range wasmVectorCompares {
		binary(ops[:]...)
	}
	binary(wasmReplaces[:]...)
	unary(wasmSplats[:]...)
	unary(wasmExtracts[:]...)
	unary(wasmBitmasks[:]...)
	unary(targetwasm.I16x8ExtendLowI8x16U, targetwasm.I16x8ExtendHighI8x16U, targetwasm.I16x8ExtendLowI8x16S, targetwasm.I16x8ExtendHighI8x16S,
		targetwasm.I32x4ExtendLowI16x8U, targetwasm.I32x4ExtendHighI16x8U, targetwasm.I32x4ExtendLowI16x8S, targetwasm.I32x4ExtendHighI16x8S,
		targetwasm.I64x2ExtendLowI32x4U, targetwasm.I64x2ExtendHighI32x4U, targetwasm.I64x2ExtendLowI32x4S, targetwasm.I64x2ExtendHighI32x4S)
	for _, o := range []targetwasm.Opcode{
		targetwasm.F32ConvertI32S, targetwasm.F32ConvertI32U, targetwasm.F32ConvertI64S, targetwasm.F32ConvertI64U,
		targetwasm.F64ConvertI32S, targetwasm.F64ConvertI32U, targetwasm.F64ConvertI64S, targetwasm.F64ConvertI64U,
		targetwasm.I32TruncSatF32S, targetwasm.I32TruncSatF32U, targetwasm.I32TruncSatF64S, targetwasm.I32TruncSatF64U,
		targetwasm.I64TruncSatF32S, targetwasm.I64TruncSatF32U, targetwasm.I64TruncSatF64S, targetwasm.I64TruncSatF64U,
	} {
		unary(o)
	}
	return m
})

// wasmEffect returns ins's pops and pushes, and false for an instruction
// that ends every candidate: control, and anything of unknown effect.
func wasmEffect(ins *wasmInsn) (pops, pushes int, ok bool) {
	switch ins.kind {
	case wasmLocal:
		switch ins.op {
		case targetwasm.LocalGet:
			return 0, 1, true
		case targetwasm.LocalSet:
			return 1, 0, true
		case targetwasm.LocalTee:
			return 1, 1, true
		}
	case wasmI32, wasmI64, wasmF32, wasmF64, wasmV128:
		return 0, 1, true
	case wasmMemory, wasmLane, wasmPlain:
		if e, ok := wasmEffects()[ins.op]; ok {
			return int(e[0]), int(e[1]), true
		}
	case wasmShuffle:
		return 2, 1, true
	case wasmSymbol:
		switch ins.op {
		case targetwasm.I32Const, targetwasm.GlobalGet:
			return 0, 1, true
		case targetwasm.GlobalSet:
			return 1, 0, true
		case targetwasm.Call, targetwasm.CallIndirect:
			return int(ins.pops), int(ins.pushes), true
		}
	}
	return 0, 0, false
}

// wasmPure reports whether ins has no effect but its stack effect: no
// memory access, call, trap (a division or remainder), global access or
// local write. RegStackify moves only such instructions, and only past
// them and local accesses.
func wasmPure(ins *wasmInsn) bool {
	switch ins.kind {
	case wasmLocal:
		return ins.op == targetwasm.LocalGet
	case wasmI32, wasmI64, wasmF32, wasmF64, wasmV128, wasmShuffle:
		return true
	case wasmSymbol:
		return ins.op == targetwasm.I32Const
	case wasmLane, wasmPlain:
		switch ins.op {
		case targetwasm.I32DivU, targetwasm.I32DivS, targetwasm.I32RemU, targetwasm.I32RemS,
			targetwasm.I64DivU, targetwasm.I64DivS, targetwasm.I64RemU, targetwasm.I64RemS:
			return false
		}
		_, ok := wasmEffects()[ins.op]
		return ok
	}
	return false
}

// wasmStackifyCode runs RegStackify over code, in place, and returns it.
func wasmStackifyCode(code []wasmInsn) []wasmInsn {
	// reads counts each candidate's gets.
	reads := make(map[int32]int)
	for i := range code {
		if code[i].kind == wasmLocal && code[i].op == targetwasm.LocalGet && code[i].def != 0 {
			reads[code[i].def]++
		}
	}
	// The code in program order, as a list: next and prev of each
	// instruction, -1 at the ends. A removal unlinks an instruction, a
	// move relinks a run.
	next, prev := make([]int, len(code)), make([]int, len(code))
	for i := range code {
		next[i], prev[i] = i+1, i-1
	}
	if len(code) != 0 {
		next[len(code)-1] = -1
	}
	head := 0
	if len(code) == 0 {
		head = -1
	}
	unlink := func(from, to int) { // the run from..to, in order
		if p := prev[from]; p >= 0 {
			next[p] = next[to]
		} else {
			head = next[to]
		}
		if n := next[to]; n >= 0 {
			prev[n] = prev[from]
		}
	}
	linkBefore := func(from, to, at int) { // the run from..to, before at
		p := prev[at]
		prev[from], next[to] = p, at
		prev[at] = to
		if p >= 0 {
			next[p] = from
		} else {
			head = from
		}
	}
	removed := make([]bool, len(code))
	remove := func(i int) {
		unlink(i, i)
		removed[i] = true
	}
	var written []uint64
	for i := range code {
		ins := &code[i]
		if ins.kind != wasmLocal || ins.op != targetwasm.LocalGet || ins.def == 0 || reads[ins.def] != 1 {
			continue
		}
		at := int(ins.def) - 1
		if at >= i || removed[at] || !code[at].candidate {
			continue
		}
		// In place: the code between leaves the stack as it found it.
		height, ok, span := 0, true, 0
		for k := next[at]; k != i && ok; k = next[k] {
			if span++; span > wasmStackifySpan {
				ok = false
				break
			}
			pops, pushes, known := wasmEffect(&code[k])
			height -= pops
			ok = known && height >= 0
			height += pushes
		}
		if span > wasmStackifySpan {
			continue
		}
		if ok && height == 0 {
			remove(at)
			remove(i)
			continue
		}
		if !wasmStackifyMoves {
			continue
		}
		// By a move: the code between is pure or local accesses, and
		// writes no local the tree reads.
		written = written[:0]
		ok = true
		for k := next[at]; k != i && ok; k = next[k] {
			c := &code[k]
			if c.kind == wasmLocal && (c.op == targetwasm.LocalSet || c.op == targetwasm.LocalTee) {
				written = append(written, c.value)
				continue
			}
			ok = wasmPure(c)
		}
		if !ok {
			continue
		}
		// The tree: back from the set until one value is made, each
		// instruction pure and pushing no more than is still needed.
		start, need := at, 1
		for need > 0 && ok {
			span++
			if start = prev[start]; start < 0 || span > wasmStackifySpan {
				ok = false
				break
			}
			c := &code[start]
			pops, pushes, known := wasmEffect(c)
			if !known || !wasmPure(c) || pushes > need {
				ok = false
				break
			}
			need += pops - pushes
			if c.kind == wasmLocal && slices.Contains(written, c.value) {
				ok = false
			}
		}
		if !ok {
			continue
		}
		end := prev[at]
		remove(at)
		unlink(start, end)
		linkBefore(start, end, i)
		remove(i)
	}
	// A candidate read more than once whose first get follows it at once
	// is a tee.
	for i := head; i >= 0; i = next[i] {
		if !code[i].candidate || reads[int32(i)+1] < 2 {
			continue
		}
		if j := next[i]; j >= 0 && code[j].kind == wasmLocal && code[j].op == targetwasm.LocalGet && code[j].def == int32(i)+1 {
			code[i].op = targetwasm.LocalTee
			remove(j)
		}
	}
	out := make([]wasmInsn, 0, len(code))
	for i := head; i >= 0; i = next[i] {
		out = append(out, code[i])
	}
	return out
}

// compactLocals drops the declared locals that no instruction names, as
// RegStackify leaves some, and renumbers the rest.
func (b *wasmBody) compactLocals() {
	params := uint64(len(b.params))
	used := make([]bool, len(b.locals))
	for i := range b.code {
		if b.code[i].kind == wasmLocal && b.code[i].value >= params {
			used[b.code[i].value-params] = true
		}
	}
	index := make([]uint64, len(b.locals))
	locals := b.locals[:0]
	for id, t := range b.locals {
		if used[id] {
			index[id] = params + uint64(len(locals))
			locals = append(locals, t)
		}
	}
	b.locals = locals
	for i := range b.code {
		if b.code[i].kind == wasmLocal && b.code[i].value >= params {
			b.code[i].value = index[b.code[i].value-params]
		}
	}
}
