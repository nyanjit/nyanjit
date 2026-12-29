package compile

import "github.com/nyanjit/nyanjit/ir"

// ebpfCPU is what eBPF lowering reads from the resolved CPU profile: the
// cpu v4 forms ("v4") and real atomics ("atomics"). The encoder encodes
// both whenever it is asked to; lowering asks only when the profile has
// them.
type ebpfCPU struct{ v4, atomics bool }

// ebpfCPUOf returns the eBPF features of options' CPU, none for another
// architecture.
func ebpfCPUOf(options compileOptions) ebpfCPU {
	if targetArchitecture(options) != "ebpf" {
		return ebpfCPU{}
	}
	p := resolvedFeatures(options)
	return ebpfCPU{v4: p.Has("v4"), atomics: p.Has("atomics")}
}

// ebpfExpands reports whether the legalizer expands scalar operation ins
// for eBPF: cpu v3 has no signed division or remainder (v4 has them at 32
// and 64 bits) and no rotation, and without the "atomics" extension the
// execution model is single-threaded, so atomic operations are plain
// accesses and fences nothing. Rotations by a constant are shift pairs in
// selection already.
func ebpfExpands(arch string, cpu ebpfCPU, ins *ir.Instruction) bool {
	if arch != "ebpf" {
		return false
	}
	o := ins.Op
	if ebpfFloatOperation(o) {
		// Softfloat calls (ebpf_softfloat.go): FMin and FMax as one call,
		// not batch A's compares.
		return true
	}
	switch o {
	case ir.OpDivSigned, ir.OpRemSigned:
		return !cpu.v4 || ins.Bits != 32 && ins.Bits != 64
	case ir.OpRotateLeftBy, ir.OpRotateRightBy:
		return true
	case ir.OpAtomicLoad, ir.OpAtomicStore, ir.OpAtomicAdd, ir.OpAtomicAnd, ir.OpAtomicOr, ir.OpAtomicXor,
		ir.OpAtomicSwap, ir.OpAtomicCompareSwap, ir.OpFence:
		return !cpu.atomics
	}
	return false
}

// ebpfLoads and ebpfStores are the plain accesses by width in bytes.
var (
	ebpfLoads  = [9]ir.Opcode{1: ir.OpLoad8, 2: ir.OpLoad16, 4: ir.OpLoad32, 8: ir.OpLoad64}
	ebpfStores = [9]ir.Opcode{1: ir.OpStore8, 2: ir.OpStore16, 4: ir.OpStore32, 8: ir.OpStore64}
)

// ebpfPlainAtomic emits atomic operation ins as plain accesses for one
// thread and returns its result: the loaded or old value, or for a store
// the store. A fence emits nothing and gives a dead constant.
func (l *vectorLegalizer) ebpfPlainAtomic(ins ir.Instruction) int {
	if ins.Op == ir.OpFence {
		return l.constant(64, 0)
	}
	w := selectedInstructionBits(ins)
	load := func() int {
		return l.emit(ir.Instruction{Op: ebpfLoads[w/8], Bits: w, A: ins.A, Aligned: w == 16 || w == 32})
	}
	store := func(v int) int {
		return l.emit(ir.Instruction{Op: ebpfStores[w/8], Bits: w, A: ins.A, B: v, Aligned: w == 16 || w == 32})
	}
	switch ins.Op {
	case ir.OpAtomicLoad:
		return load()
	case ir.OpAtomicStore:
		return store(ins.B)
	}
	old := load()
	switch ins.Op {
	case ir.OpAtomicAdd:
		store(l.binary(ir.OpAdd, w, old, ins.B))
	case ir.OpAtomicAnd:
		store(l.binary(ir.OpAnd, w, old, ins.B))
	case ir.OpAtomicOr:
		store(l.binary(ir.OpOr, w, old, ins.B))
	case ir.OpAtomicXor:
		store(l.binary(ir.OpXor, w, old, ins.B))
	case ir.OpAtomicSwap:
		store(ins.B)
	case ir.OpAtomicCompareSwap:
		// One thread: storing old back when it differs is unobservable.
		equal := l.compare(w, ir.BranchEqual, old, ins.B)
		store(l.emit(ir.Instruction{Op: ir.OpSelect, Bits: w, A: equal, B: ins.C, C: old}))
	}
	return old
}

// ebpfExpand emits ins, an operation ebpfExpands names for the legalizer's
// CPU, on legalized scalar operands and returns its result.
func (l *vectorLegalizer) ebpfExpand(ins ir.Instruction) int {
	if ebpfFloatOperation(ins.Op) {
		return l.emit(ins)
	}
	if ins.Op != ir.OpDivSigned && ins.Op != ir.OpRemSigned && ins.Op != ir.OpRotateLeftBy && ins.Op != ir.OpRotateRightBy {
		return l.ebpfPlainAtomic(ins)
	}
	w := ins.Bits
	switch ins.Op {
	case ir.OpRotateLeftBy, ir.OpRotateRightBy:
		// x rotl c = x << (c mod w) | x >> (w - c mod w); a count of w
		// shifts every bit out, so c mod w = 0 gives x.
		count := ins.B
		if l.out.Instructions[count].ValueType() != ir.Scalar(64) {
			count = l.cast(count, 64)
		}
		k := l.binary(ir.OpAnd, 64, count, l.constant(64, uint64(w-1)))
		rest := l.binary(ir.OpSub, 64, l.constant(64, uint64(w)), k)
		first, second := ir.OpShiftLeftBy, ir.OpShiftRightBy
		if ins.Op == ir.OpRotateRightBy {
			first, second = second, first
		}
		return l.binary(ir.OpOr, w, l.binary(first, w, ins.A, k), l.binary(second, w, ins.A, rest))
	}
	// Signed division from unsigned: the magnitudes divide, and the result
	// takes the sign of a^b (quotient) or of a (remainder). sign(v) is v's
	// sign mask and |v| = (v ^ sign) - sign; |MIN| is MIN read unsigned, so
	// MIN / -1 = -(MIN) = MIN and MIN % -1 = 0. A zero divisor gives the
	// unsigned results 0 and |a|, so x/0 = 0 and x%0 = x.
	sign := func(v int) int {
		return l.emit(ir.Instruction{Op: ir.OpShiftRightArithmetic, Bits: w, A: v, Imm: uint64(w - 1)})
	}
	apply := func(v, mask int) int {
		return l.binary(ir.OpSub, w, l.binary(ir.OpXor, w, v, mask), mask)
	}
	a, b := ins.A, ins.B
	signA, signB := sign(a), sign(b)
	magnitudeA, magnitudeB := apply(a, signA), apply(b, signB)
	if ins.Op == ir.OpRemSigned {
		r := l.emit(ir.Instruction{Op: ir.OpRem, Bits: w, A: magnitudeA, B: magnitudeB, Imm: uint64(ir.DivisionZero)})
		return apply(r, signA)
	}
	q := l.emit(ir.Instruction{Op: ir.OpDiv, Bits: w, A: magnitudeA, B: magnitudeB, Imm: uint64(ir.DivisionZero)})
	q = apply(q, l.binary(ir.OpXor, w, signA, signB))
	if ir.DivisionSemantics(ins.Imm) == ir.DivisionAllOnes {
		// x/0 is all ones: OR the quotient, 0 here, with -(b == 0).
		zero := l.compare(w, ir.BranchEqual, b, l.constant(w, 0))
		q = l.binary(ir.OpOr, w, q, l.binary(ir.OpSub, w, l.constant(w, 0), zero))
	}
	return q
}
