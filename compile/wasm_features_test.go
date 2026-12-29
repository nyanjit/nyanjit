package compile_test

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmFinish finishes b, failing the test on an error.
func wasmFinish(t *testing.T, b *n.Builder) *ir.SealedProgram {
	t.Helper()
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// wasmLeaves are callees of the call tests: leaf1(x) = x*3 ^ 0x55,
// leaf2(x, y) = x - 2y, leaf3(x, y, z) = (x + y) * z and leaf4(x, y) =
// x*y + 1, on 64-bit words.
func wasmLeaves(t *testing.T) []wasmFunc {
	c := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
	b := n.NewBuilder()
	x := b.ParamBits(64)
	b.Return(b.Xor(b.Mul(x, c(b, 3)), c(b, 0x55)))
	leaf1 := wasmFinish(t, b)
	b = n.NewBuilder()
	x, y := b.ParamBits(64), b.ParamBits(64)
	b.Return(b.Sub(x, b.Add(y, y)))
	leaf2 := wasmFinish(t, b)
	b = n.NewBuilder()
	x, y, z := b.ParamBits(64), b.ParamBits(64), b.ParamBits(64)
	b.Return(b.Mul(b.Add(x, y), z))
	leaf3 := wasmFinish(t, b)
	b = n.NewBuilder()
	x, y = b.ParamBits(64), b.ParamBits(64)
	b.Return(b.Add(b.Mul(x, y), c(b, 1)))
	leaf4 := wasmFinish(t, b)
	return []wasmFunc{{"leaf1", leaf1}, {"leaf2", leaf2}, {"leaf3", leaf3}, {"leaf4", leaf4}}
}

var wasmXs = []uint64{0, 1, 2, 3, 7, 0x80, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 63, ^uint64(0), 0x0123456789abcdef, 0xfedcba9876543210}

// TestWasmIndirectCalls checks calls through an address: function symbols
// as values are table indices (i32.const with a table index relocation),
// which call_indirect calls through table 0 with the call's type, chosen
// by a value, passed through a Var and a label, stored to memory and loaded
// back, and compared.
func TestWasmIndirectCalls(t *testing.T) {
	c := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
	var cases []wasmDiffCase

	// pick(x): one of two leaves by x's low bit, then called.
	b := n.NewBuilder()
	x := b.ParamBits(64)
	f := b.Select(b.CompareValue(b.And(x, c(b, 1)), ir.BranchEqual, c(b, 0)), b.Symbol("leaf4"), b.Symbol("leaf2"))
	b.Return(b.Call(abi.C, f, abi.Signature{Params: []abi.Word{{Bits: 64}, {Bits: 64}}, Results: []abi.Word{{Bits: 64}}}, x, c(b, 9))[0])
	cases = append(cases, wasmDiffCase{name: "pick", program: wasmFinish(t, b), calls: wasmArgs(1, wasmXs...),
		listing: contains(`call_indirect (type $"type:i64,i64->i64")`, ";; table index of $leaf4", ";; table index of $leaf2")})

	// table(x): a symbol chosen in a branch reaches the call through a Var.
	b = n.NewBuilder()
	x = b.ParamBits(64)
	v := b.Var(b.Symbol("leaf4"))
	other := b.NewLabel()
	b.Branch(b.CompareImmediate(x, ir.BranchBelow, 100), other)
	b.Set(v, b.Symbol("leaf2"))
	b.Bind(other)
	b.Return(b.CallC(b.Get(v), x, b.Add(x, c(b, 1))))
	cases = append(cases, wasmDiffCase{name: "var", program: wasmFinish(t, b), calls: wasmArgs(1, wasmXs...)})

	// memory(p, x): the symbol stored, loaded back and called; and two
	// symbols compared.
	b = n.NewBuilder()
	p, x := b.ParamBits(64), b.ParamBits(64)
	b.Store32(b.Add(p, c(b, 64)), b.CastUnsigned(b.Symbol("leaf1"), 32))
	loaded := b.CastNative(b.Load32(b.Add(p, c(b, 64))))
	r := b.CallC(loaded, x)
	same := b.CompareValue(loaded, ir.BranchEqual, b.Symbol("leaf1"))
	differs := b.CompareValue(loaded, ir.BranchEqual, b.Symbol("leaf2"))
	b.Return(b.Add(r, b.Add(b.CastUnsigned(same, 64), b.Mul(b.CastUnsigned(differs, 64), c(b, 2)))))
	cases = append(cases, wasmDiffCase{name: "stored", program: wasmFinish(t, b), calls: wasmArgs(1, wasmXs...), memory: true, opaque: true})

	// direct and indirect calls of the same callee agree.
	b = n.NewBuilder()
	x = b.ParamBits(64)
	b.Return(b.Xor(b.CallC(b.Symbol("leaf2"), x, b.Mul(x, c(b, 5))), b.CallC(b.CastNative(b.CastUnsigned(b.Symbol("leaf2"), 64)), b.Add(x, c(b, 3)), x)))
	cases = append(cases, wasmDiffCase{name: "both", program: wasmFinish(t, b), calls: wasmArgs(1, wasmXs...)})

	wasmDiff(t, wasmDiffConfig{callees: wasmLeaves(t)}, cases)
}

// TestWasmTailCalls checks tail calls with the "tail-call" extension:
// return_call to a symbol, return_call_indirect through a table index, a
// tail call in one arm of a branch, and a chain of 100,000 tail calls
// between two functions, which would exhaust the engine's stack as
// ordinary calls.
func TestWasmTailCalls(t *testing.T) {
	c := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
	spec := compile.TargetSpec{CPU: abi.CPUProfile{Extensions: []string{"tail-call"}}}
	var cases []wasmDiffCase

	b := n.NewBuilder()
	x := b.ParamBits(64)
	b.TailCallC(b.Symbol("leaf2"), b.Add(x, c(b, 1)), x)
	cases = append(cases, wasmDiffCase{name: "direct", program: wasmFinish(t, b), calls: wasmArgs(1, wasmXs...),
		listing: contains("return_call $leaf2")})

	cases = append(cases, wasmDiffCase{name: "indirect-arm", program: func() ir.Input {
		b := n.NewBuilder()
		x := b.ParamBits(64)
		other := b.NewLabel()
		b.Branch(b.CompareImmediate(x, ir.BranchBelow, 1000), other)
		b.TailCallC(b.CastNative(b.CastUnsigned(b.Symbol("leaf2"), 64)), x, b.Mul(x, c(b, 3)))
		b.Bind(other)
		b.Return(b.Add(x, c(b, 11)))
		return wasmFinish(t, b)
	}(), calls: wasmArgs(1, wasmXs...), listing: contains(`return_call_indirect (type $"type:i64,i64->i64")`)})

	// even(n, acc) and odd(n, acc) call each other in tail position until n
	// is 0, adding n to acc: even(n, 0) = n(n+1)/2.
	parity := func(other string) ir.Input {
		b := n.NewBuilder()
		k, acc := b.ParamBits(64), b.ParamBits(64)
		done := b.NewLabel()
		b.Branch(b.CompareImmediate(k, ir.BranchEqual, 0), done)
		b.TailCallC(b.Symbol(other), b.Sub(k, c(b, 1)), b.Add(acc, k))
		b.Bind(done)
		b.Return(acc)
		return wasmFinish(t, b)
	}
	lowered := wasmDiff(t, wasmDiffConfig{spec: spec, callees: append(wasmLeaves(t), wasmFunc{"even", parity("odd")}, wasmFunc{"odd", parity("even")})},
		append(cases, wasmDiffCase{name: "chain", program: func() ir.Input {
			b := n.NewBuilder()
			k := b.ParamBits(64)
			b.TailCallC(b.Symbol("even"), b.And(k, c(b, 1023)), c(b, 0))
			return wasmFinish(t, b)
		}(), calls: wasmArgs(1, 0, 1, 2, 1000, 1023)}))

	// A function with a stack area that leaves through a tail call, 5000
	// times in one instance: the stack pointer must be restored before the
	// return_call.
	{
		pb := ir.NewProgramBuilder()
		k := pb.Param(pb.Entry(), abi.Word{Bits: 64})
		// A placeholder for the stack address, which the builder cannot
		// make without an area.
		a := pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpConst, Type: ir.Native(), Bits: ir.NativeWidth})
		pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpStore64, A: a, B: k})
		v := pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpLoad64, A: a})
		target := pb.Append(pb.Entry(), ir.Instruction{Op: ir.OpConst, Type: ir.Native(), Bits: ir.NativeWidth, Symbol: "leaf2"})
		pb.TailCall(pb.Entry(), target, v, k)
		sealed, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		q := sealed.Clone()
		q.StackAreas = []ir.StackArea{{Bytes: 64, Align: 16}}
		q.Instructions[a] = ir.Instruction{Op: ir.OpStackAddress, Type: ir.Native(), Bits: ir.NativeWidth}
		framed, err := ir.SealOwned(q)
		if err != nil {
			t.Fatal(err)
		}
		module, lowered := wasmModuleReserved(t, target2(t, spec), append(wasmLeaves(t), wasmFunc{"framed", framed})...)
		if l := lowered["framed"].listing; !strings.Contains(l, "global.set $__stack_pointer\n  return_call $leaf2") && !strings.Contains(l, "global.set $__stack_pointer\nreturn_call $leaf2") {
			t.Errorf("framed: the stack pointer is not restored right before the tail call:\n%s", l)
		}
		g := wasmGroup{}
		for k := range 5000 {
			g.Calls = append(g.Calls, wasmCallOf("framed", lowered["framed"].function.Signature, uint64(k)))
		}
		replies := wasmRun(t, [][]byte{module}, []wasmGroup{g})
		for k, reply := range replies[0].Calls {
			// leaf2(k, k) = k - 2k.
			if got, err := reply.value(0); err != nil || got != -uint64(k) {
				t.Fatalf("framed call %d: got %#x (%v)\n%s", k, got, err, lowered["framed"].listing)
			}
		}
	}

	// The deep chain, in node alone: irinterp would recurse.
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", CPU: spec.CPU})
	if err != nil {
		t.Fatal(err)
	}
	module, _ := wasmModule(t, target, wasmFuncOptions(), 1, wasmFunc{"even", parity("odd")}, wasmFunc{"odd", parity("even")})
	sig := lowered["even"].function.Signature
	const depth = uint64(100000)
	replies := wasmRun(t, [][]byte{module}, []wasmGroup{{Calls: []wasmCall{wasmCallOf("even", sig, depth, 0)}}})
	if got, err := replies[0].Calls[0].value(0); err != nil || got != depth*(depth+1)/2 {
		t.Errorf("even(%d): got %d (%v), want %d", depth, got, err, depth*(depth+1)/2)
	}
}

// wasmRaw builds a raw program: add appends an instruction and returns its
// value.
type wasmRaw struct{ p ir.Program }

func (r *wasmRaw) add(ins ir.Instruction) int {
	r.p.Instructions = append(r.p.Instructions, ins)
	return len(r.p.Instructions) - 1
}

func (r *wasmRaw) native(v uint64) int {
	return r.add(ir.Instruction{Op: ir.OpConst, Type: ir.Native(), Bits: ir.NativeWidth, Imm: v})
}

func (r *wasmRaw) seal(t *testing.T) *ir.SealedProgram {
	t.Helper()
	p, err := ir.SealOwned(&r.p)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestWasmStackAreas checks stack areas on the shadow stack: areas of
// several sizes and alignments, zeroed at entry, written and read at
// constant and computed offsets, passed to a callee that writes through the
// address, and the stack pointer restored at each return: 5000 calls of a
// framed function in one instance need more than the reserved area
// otherwise.
func TestWasmStackAreas(t *testing.T) {
	var cases []wasmDiffCase
	native := ir.Native()

	// areas(p, x): three areas; the result sums what was zero and what was
	// stored, and the buffer gets copies.
	{
		r := &wasmRaw{}
		r.p.StackAreas = []ir.StackArea{{Bytes: 24, Align: 8}, {Bytes: 5, Align: 1}, {Bytes: 64, Align: 16}}
		p := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		x := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		a := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: 0})
		bb := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: 1})
		cc := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: 2})
		zero := r.add(ir.Instruction{Op: ir.OpLoad64, A: r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: a, B: r.native(16)})})
		r.add(ir.Instruction{Op: ir.OpStore64, A: a, B: x})
		r.add(ir.Instruction{Op: ir.OpStore8, Bits: 8, A: r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: bb, B: r.native(4)}), B: x})
		i := r.add(ir.Instruction{Op: ir.OpAnd, Type: native, Bits: ir.NativeWidth, A: r.add(ir.Instruction{Op: ir.OpCastUnsigned, Type: native, Bits: ir.NativeWidth, A: x}), B: r.native(0x38)})
		at := r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: cc, B: i})
		r.add(ir.Instruction{Op: ir.OpStore64, A: at, B: r.add(ir.Instruction{Op: ir.OpXor, Bits: 64, A: x, B: zero})})
		aligned := r.add(ir.Instruction{Op: ir.OpAnd, Type: native, Bits: ir.NativeWidth, A: cc, B: r.native(15)})
		sum := r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: r.add(ir.Instruction{Op: ir.OpLoad64, A: a}), B: r.add(ir.Instruction{Op: ir.OpLoad64, A: at})})
		sum = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: r.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: r.add(ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: bb, B: r.native(4)})})})})
		sum = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: r.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: aligned})})
		r.add(ir.Instruction{Op: ir.OpStore64, A: r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: p, B: r.add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 40})}), B: sum})
		r.p.Result = sum
		cases = append(cases, wasmDiffCase{name: "areas", program: r.seal(t), calls: wasmArgs(1, wasmXs...), memory: true,
			listing: contains("global.get $__stack_pointer", "global.set $__stack_pointer")})
	}

	// callee(q, v) stores v at q and returns v+1; pass(p, x) passes it an
	// area's address, then reads the area back.
	r := &wasmRaw{}
	q := r.add(ir.Instruction{Op: ir.OpParam, Type: native, Bits: ir.NativeWidth})
	v := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	r.add(ir.Instruction{Op: ir.OpStore64, A: q, B: v})
	r.p.Result = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: v, B: r.add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})})
	callee := r.seal(t)
	{
		r := &wasmRaw{}
		r.p.StackAreas = []ir.StackArea{{Bytes: 16, Align: 8}}
		r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		x := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		a := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth})
		target := r.add(ir.Instruction{Op: ir.OpConst, Type: native, Bits: ir.NativeWidth, Symbol: "store"})
		got := r.add(ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{target, a, x}})
		r.p.Result = r.add(ir.Instruction{Op: ir.OpXor, Bits: 64, A: got, B: r.add(ir.Instruction{Op: ir.OpLoad64, A: a})})
		cases = append(cases, wasmDiffCase{name: "pass", program: r.seal(t), calls: wasmArgs(1, wasmXs...), memory: true})
	}

	lowered := wasmDiff(t, wasmDiffConfig{callees: []wasmFunc{{"store", callee}}}, cases)

	if l, ok := lowered["areas"]; ok && strings.Count(l.listing, "global.set $__stack_pointer") != 2 {
		t.Errorf("areas: the stack pointer is not set at entry and restored at the return:\n%s", l.listing)
	}

	// A callee sees the stack pointer 16-byte aligned, as the tool
	// conventions keep it, below a frame of 5 bytes of areas.
	{
		r := &wasmRaw{}
		r.p.StackAreas = []ir.StackArea{{Bytes: 5, Align: 1}}
		x := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		a := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth})
		r.add(ir.Instruction{Op: ir.OpStore8, Bits: 8, A: a, B: r.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 8, A: x})})
		target := r.add(ir.Instruction{Op: ir.OpConst, Type: native, Bits: ir.NativeWidth, Symbol: "spalign"})
		got := r.add(ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{target}, Signature: &abi.Signature{Results: []abi.Word{{Bits: 64}}}})
		r.p.Result = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: got, B: r.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: r.add(ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: a})})})
		l, err := wasmLower(wasmTarget(t, compile.TierOptimized), wasmFuncOptions(), wasmFunc{"aligned", r.seal(t)})
		if err != nil {
			t.Fatal(err)
		}
		m := &wasm.Module{Pages: wasmDiffPages, ReservedAt: wasmReservedAt, ReservedBytes: wasmReservedSize}
		if _, err := m.Add(l.function); err != nil {
			t.Fatal(err)
		}
		// spalign() = __stack_pointer & 15.
		sp := wasm.NewByteAssembler()
		sp.Symbol(wasm.GlobalGet, machine.RelocWasmGlobalIndex, "__stack_pointer")
		sp.I32Const(15)
		sp.Op(wasm.I32And)
		sp.Op(wasm.I64ExtendI32U)
		sp.Op(wasm.End)
		if _, err := m.Add(wasm.Function{Name: "spalign", Signature: abi.Signature{Results: []abi.Word{{Bits: 64}}}, Code: sp.Bytes(), Relocations: sp.Relocations()}); err != nil {
			t.Fatal(err)
		}
		module, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		replies := wasmRun(t, [][]byte{module}, []wasmGroup{{Calls: []wasmCall{wasmCallOf("aligned", l.function.Signature, 0x1234)}}})
		if got, err := replies[0].Calls[0].value(0); err != nil || got != 0x34 {
			t.Errorf("aligned: got %#x (%v), want 0x34: the callee saw the stack pointer misaligned\n%s", got, err, l.listing)
		}
	}

	// 5000 calls of a function with a 64-byte frame in one instance: 320
	// KB, more than the reserved area and the memory below it, unless each
	// return restores the stack pointer.
	{
		r := &wasmRaw{}
		r.p.StackAreas = []ir.StackArea{{Bytes: 64, Align: 16}}
		k := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		a := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth})
		r.add(ir.Instruction{Op: ir.OpStore64, A: a, B: k})
		r.p.Result = r.add(ir.Instruction{Op: ir.OpLoad64, A: a})
		frame := r.seal(t)
		module, lowered := wasmModuleReserved(t, wasmTarget(t, compile.TierOptimized), wasmFunc{"frame", frame})
		g := wasmGroup{}
		for k := range 5000 {
			g.Calls = append(g.Calls, wasmCallOf("frame", lowered["frame"].function.Signature, uint64(k)))
		}
		replies := wasmRun(t, [][]byte{module}, []wasmGroup{g})
		for k, reply := range replies[0].Calls {
			if got, err := reply.value(0); err != nil || got != uint64(k) {
				t.Fatalf("frame call %d: got %d (%v)\n%s", k, got, err, lowered["frame"].listing)
			}
		}
	}
}

// wasmModuleReserved lowers functions into one module of wasmDiff's layout.
func wasmModuleReserved(t *testing.T, target compile.Target, functions ...wasmFunc) ([]byte, map[string]wasmLowered) {
	t.Helper()
	m := &wasm.Module{Pages: wasmDiffPages, ReservedAt: wasmReservedAt, ReservedBytes: wasmReservedSize}
	lowered := map[string]wasmLowered{}
	for _, fn := range functions {
		l, err := wasmLower(target, wasmFuncOptions(), fn)
		if err != nil {
			t.Fatalf("%s: %v", fn.name, err)
		}
		if _, err := m.Add(l.function); err != nil {
			t.Fatalf("%s: %v\n%s", fn.name, err, l.listing)
		}
		lowered[fn.name] = l
	}
	module, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return module, lowered
}

// TestWasmAtomics checks atomic operations, ordered accesses and fences,
// which single-threaded Wasm 2.0 lowers as plain accesses and nothing, at
// every width, against irinterp on a buffer.
func TestWasmAtomics(t *testing.T) {
	var cases []wasmDiffCase
	for _, bits := range []uint8{8, 16, 32, 64} {
		c := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
		b := n.NewBuilder()
		p, x := b.ParamBits(64), b.ParamBits(64)
		at := func(off uint64) n.Value { return b.Add(p, c(b, off)) }
		v := b.CastUnsigned(x, bits)
		sum := b.CastUnsigned(b.AtomicLoad(at(8), bits), 64)
		b.AtomicStore(at(24), v)
		b.AtomicStoreOrder(at(40), b.Add(v, b.ConstBits(bits, 3)), ir.MemoryOrderRelease)
		b.Fence()
		b.FenceOrder(ir.MemoryOrderAcquire)
		for k, rmw := range []func(a, v n.Value) n.Value{b.AtomicAdd, b.AtomicAnd, b.AtomicOr, b.AtomicXor, b.AtomicSwap} {
			old := rmw(at(uint64(56+16*k)), v)
			sum = b.Add(b.Mul(sum, c(b, 31)), b.CastUnsigned(old, 64))
		}
		old := b.AtomicCompareSwap(at(200), b.CastUnsigned(b.Load64(at(200)), bits), v)
		sum = b.Add(b.Mul(sum, c(b, 31)), b.CastUnsigned(old, 64))
		old = b.AtomicCompareSwap(at(216), v, b.ConstBits(bits, 1))
		sum = b.Add(b.Mul(sum, c(b, 31)), b.CastUnsigned(old, 64))
		sum = b.Add(sum, b.CastUnsigned(b.AtomicLoadOrder(at(40), bits, ir.MemoryOrderAcquire), 64))
		b.Return(sum)
		cases = append(cases, wasmDiffCase{name: fmt.Sprintf("atomic%d", bits), program: wasmFinish(t, b), calls: wasmArgs(1, wasmXs...), memory: true})
	}
	lowered := wasmDiff(t, wasmDiffConfig{}, cases)
	for name, l := range lowered {
		if strings.Contains(l.listing, "atomic") || strings.Contains(l.listing, "fence") {
			t.Errorf("%s: an atomic instruction:\n%s", name, l.listing)
		}
	}
}

// TestWasmMath checks the math functions that read the table of 4/π
// (ir.MathPi4Symbol), a data symbol the module places in its reserved area,
// against irinterp, and that the module's copy of the table is the
// compiler's.
func TestWasmMath(t *testing.T) {
	type unary = func(b *n.Builder, x n.Value) n.Value
	functions := map[string]unary{
		"sin": (*n.Builder).FSin, "cos": (*n.Builder).FCos, "tan": (*n.Builder).FTan,
		"sincos": func(b *n.Builder, x n.Value) n.Value { return b.FAdd(b.FSin(x), b.Intrinsic(intrinsic.FCos, x)) },
		"exp":    (*n.Builder).FExp, "log": (*n.Builder).FLog, "atan": (*n.Builder).FAtan,
	}
	var xs []uint64
	for _, f := range []float64{0, 1, -1, 0.5, 3.14159, 1e3, -1e6, 1e22, 123456.789, 1e300, math.Inf(1), math.NaN(), 7e-310} {
		xs = append(xs, math.Float64bits(f))
	}
	var cases []wasmDiffCase
	for _, name := range []string{"sin", "cos", "tan", "sincos", "exp", "log", "atan"} {
		for _, w := range []uint8{64, 32} {
			b := n.NewBuilder()
			x := b.ParamBits(64)
			if w == 32 {
				x = b.FConvert(x, 32)
			}
			r := functions[name](b, x)
			b.Return(b.CastUnsigned(r, 64))
			cases = append(cases, wasmDiffCase{name: fmt.Sprintf("%s%d", name, w), program: wasmFinish(t, b), calls: wasmArgs(1, xs...)})
		}
	}
	lowered := wasmDiff(t, wasmDiffConfig{}, cases)
	if l := lowered["sin64"]; !strings.Contains(l.listing, ";; address of $__nyanjit_math_pi4") {
		t.Errorf("sin: no address of the table:\n%s", l.listing)
	}
}

// TestWasmFMA checks OpFMA, a call of the softfloat function the module
// brings in, at both formats, against irinterp, and OpFProductError,
// which selection expands without fused multiply-add.
func TestWasmFMA(t *testing.T) {
	var cases []wasmDiffCase
	for _, w := range []uint8{32, 64} {
		specials := floatSpecials(w)
		var calls [][]uint64
		for i, x := range specials {
			for j, y := range specials {
				calls = append(calls, []uint64{x, y, specials[(i*7+j*3)%len(specials)]})
			}
		}
		b := n.NewBuilder()
		x, y, z := b.ParamBits(w), b.ParamBits(w), b.ParamBits(w)
		b.Return(b.CastUnsigned(b.FMA(x, y, z), 64))
		cases = append(cases, wasmDiffCase{name: fmt.Sprintf("fma%d", w), program: wasmFinish(t, b), calls: calls,
			listing: contains(fmt.Sprintf("call $__nyanjit_softfloat_fma%d", w))})
		b = n.NewBuilder()
		x, y, z = b.ParamBits(w), b.ParamBits(w), b.ParamBits(w)
		b.Return(b.CastUnsigned(b.FAdd(b.FMA(x, y, z), b.FMA(z, x, y)), 64))
		cases = append(cases, wasmDiffCase{name: fmt.Sprintf("fma2-%d", w), program: wasmFinish(t, b), calls: calls[:100]})
	}
	r := &wasmRaw{}
	x := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	y := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	residual := r.add(ir.Instruction{Op: ir.OpFProductError, Bits: 64, A: x, B: y, C: r.add(ir.Instruction{Op: ir.OpFMul, Bits: 64, A: x, B: y})})
	// The sign of a zero residual differs between Dekker's algorithm and
	// FMA: adding +0 makes either +0.
	r.p.Result = r.add(ir.Instruction{Op: ir.OpFAdd, Bits: 64, A: residual, B: r.add(ir.Instruction{Op: ir.OpConst, Bits: 64})})
	var calls [][]uint64
	// Finite operands well inside the range, as the operation requires.
	for _, x := range []float64{1, -1, 3.14159, 1.0000000000000002, 1e10, -7.25e-3, 123456789.123, 0.1} {
		for _, y := range []float64{1.0000000000000002, math.Pi, -123.45678, 0.5, 1e-7, 3.3333333333333335} {
			calls = append(calls, []uint64{math.Float64bits(x), math.Float64bits(y)})
		}
	}
	cases = append(cases, wasmDiffCase{name: "product-error", program: r.seal(t), calls: calls})
	wasmDiff(t, wasmDiffConfig{}, cases)
}

// wasmStreamBuilds are functions TestWasmStream builds both ways: the
// integer operations at 32 and 64 bits, and the calls of the 4c features.
func wasmStreamBuilds() map[string]func(b *n.Builder) {
	builds := map[string]func(b *n.Builder){}
	for _, bits := range []uint8{32, 64} {
		for _, o := range wasmIntegerOperations() {
			builds[fmt.Sprintf("%d/%s", bits, o.name)] = func(b *n.Builder) {
				x, y := b.ParamBits(bits), b.ParamBits(bits)
				b.Return(o.build(b, x, y))
			}
		}
	}
	builds["indirect"] = func(b *n.Builder) {
		x := b.ParamBits(64)
		f := b.Select(b.CompareValue(x, ir.BranchBelow, b.ConstBits(64, 9)), b.Symbol("leaf2"), b.Symbol("leaf4"))
		b.Return(b.CallC(f, x, x))
	}
	builds["tail"] = func(b *n.Builder) {
		x := b.ParamBits(64)
		other := b.NewLabel()
		b.Branch(b.CompareImmediate(x, ir.BranchBelow, 1000), other)
		b.TailCallC(b.Symbol("leaf2"), x, x)
		b.Bind(other)
		b.Return(x)
	}
	builds["atomic"] = func(b *n.Builder) {
		p, x := b.ParamBits(64), b.ParamBits(64)
		b.Fence()
		b.Return(b.AtomicAdd(p, x))
	}
	builds["math"] = func(b *n.Builder) {
		x := b.ParamBits(64)
		b.Return(b.FAdd(b.FSin(x), b.FMA(x, x, x)))
	}
	return builds
}

// TestWasmStream checks that a Stream (nyanjit.NewBuilderFor) gives the
// code Lower gives for the same function, at both tiers: on Wasm it records
// the segments and lowers the recording at Unit.
func TestWasmStream(t *testing.T) {
	builds := wasmStreamBuilds()
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", Tier: tier, CPU: abi.CPUProfile{Extensions: []string{"tail-call"}}})
		if err != nil {
			t.Fatal(err)
		}
		for name, build := range builds {
			b := n.NewBuilderFor(target, wasmFuncOptions())
			build(b)
			u, err := b.Lower()
			if err != nil {
				t.Errorf("%d/%s: Stream: %v", tier, name, err)
				continue
			}
			b = n.NewBuilder()
			build(b)
			want, err := compile.Lower(target, wasmFinish(t, b), wasmFuncOptions())
			if err != nil {
				t.Errorf("%d/%s: Lower: %v", tier, name, err)
				continue
			}
			code := func(u *compile.Unit) ([]byte, string) {
				tpl, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				code, err := tpl.Bytes(nil)
				if err != nil {
					t.Fatal(err)
				}
				return code, fmt.Sprint(tpl.Relocations(), tpl.Report().Signature())
			}
			got, gotRelocations := code(u)
			wantCode, wantRelocations := code(want)
			if !bytes.Equal(got, wantCode) || gotRelocations != wantRelocations {
				listing, _ := u.Listing()
				wantListing, _ := want.Listing()
				t.Errorf("%d/%s: the Stream's code differs from Lower's:\n%s\n%s", tier, name, listing, wantListing)
			}
		}
	}
}

// TestWasmFloatDirect checks that the sign intrinsics on a float, and
// FMin and FMax, are Wasm's own instructions; TestWasmFloat runs them.
func TestWasmFloatDirect(t *testing.T) {
	target := wasmTarget(t, compile.TierOptimized)
	for _, w := range []uint8{32, 64} {
		for name, c := range map[string]struct {
			build func(b *n.Builder, x, y n.Value) n.Value
			want  string
		}{
			"neg": {func(b *n.Builder, x, _ n.Value) n.Value { return b.FNeg(b.FAdd(x, x)) }, "neg"},
			"abs": {func(b *n.Builder, x, _ n.Value) n.Value { return b.FAbs(b.FMul(x, x)) }, "abs"},
			"min": {(*n.Builder).FMin, "min"},
			"max": {(*n.Builder).FMax, "max"},
		} {
			b := n.NewBuilder()
			x, y := b.ParamWord(abi.Word{Kind: abi.WordFloat, Bits: w}), b.ParamWord(abi.Word{Kind: abi.WordFloat, Bits: w})
			b.Results(abi.Word{Kind: abi.WordFloat, Bits: w})
			b.Return(c.build(b, x, y))
			l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{name, wasmFinish(t, b)})
			if err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("f%d.%s", w, c.want)
			if !strings.Contains(l.listing, want) || strings.Contains(l.listing, "reinterpret") {
				t.Errorf("%d/%s: want %s without reinterpretations:\n%s", w, name, want, l.listing)
			}
		}
	}
}

// target2 is the Wasm target of spec.
func target2(t *testing.T, spec compile.TargetSpec) compile.Target {
	spec.Architecture = "wasm"
	target, err := compile.NewTarget(spec)
	if err != nil {
		t.Fatal(err)
	}
	return target
}
