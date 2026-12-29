package compile_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// ebpfLeaf is the callee "leaf" of the shapes: x*3 + y ^ 0x55.
func ebpfLeaf(t *testing.T) *ir.SealedProgram {
	b := n.NewBuilder()
	x, y := b.Param(), b.Param()
	b.Return(b.Xor(b.Add(b.Mul(x, b.Const(3)), y), b.Const(0x55)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// ebpfShape is a TestEBPFShapes program: build makes it from its parameters,
// p the address of a buffer, and f adjusts its Func options.
type ebpfShape struct {
	name  string
	f     func(f *compile.Func)
	build func(b *n.Builder, p, x n.Value)
}

// ebpfShapeList lists the shapes of TestEBPFShapes.
func ebpfShapeList() []ebpfShape {
	return []ebpfShape{
		{"memory", nil, func(b *n.Builder, p, x n.Value) {
			at := func(off uint64) n.Value { return b.Add(p, b.Const(off)) }
			v := b.Add(b.Load64(at(1)), b.CastUnsigned(b.Load8(at(40)), 64))
			b.Store64(at(9), v)
			b.Store32(at(21), b.CastUnsigned(b.Load16(at(3)), 32))
			b.Store16(at(33), b.CastUnsigned(b.Load32(at(50)), 16))
			b.Store8(at(60000), b.CastUnsigned(x, 8))
			b.Store64(at(40000), b.Load64(at(32760)))
			i := b.And(x, b.Const(0xff8))
			b.Store64(b.Add(at(100), i), b.Load64(b.Add(at(4000), i)))
			b.Return(b.Xor(b.Load64(at(9)), b.CastUnsigned(b.Load32(at(21)), 64)))
		}},
		{"stack", nil, func(b *n.Builder, p, x n.Value) {
			s := n.StackData[[16]uint64](b)
			bad := b.NewLabel()
			for k := range 16 {
				s.Index(b.Const(uint64(k)), bad).Store(b.Add(x, b.Const(uint64(k*k))))
			}
			got := s.Index(b.And(x, b.Const(15)), bad).Load()
			b.Return(b.Add(got, s.Index(b.Const(3), bad).Load()))
			b.Bind(bad)
			b.Return(b.Const(0))
		}},
		{"spills", nil, func(b *n.Builder, p, x n.Value) {
			var vs []n.Value
			for k := range 24 {
				vs = append(vs, b.Mul(b.Add(x, b.Const(uint64(k+1))), b.Load64(b.Add(p, b.Const(uint64(8*k))))))
			}
			r := b.Const(0)
			for k, v := range vs {
				r = b.Xor(b.Add(r, v), vs[len(vs)-1-k])
			}
			b.Return(r)
		}},
		{"switch", func(f *compile.Func) { f.MinJumpTableRanges, f.MinValueTableCases = 1, 1 }, func(b *n.Builder, p, x n.Value) {
			var cases []n.Label
			for range 12 {
				cases = append(cases, b.NewLabel())
			}
			other := b.NewLabel()
			b.Switch(b.And(x, b.Const(15)), cases, other)
			for k, l := range cases {
				b.Bind(l)
				b.Return(b.Const(uint64(k*7 + 1)))
			}
			b.Bind(other)
			b.Return(x)
		}},
		{"value-switch", func(f *compile.Func) { f.MinJumpTableRanges, f.MinValueTableCases = 1, 1 }, func(b *n.Builder, p, x n.Value) {
			// Every arm returns a constant: a value table elsewhere.
			var cases []n.Label
			for range 12 {
				cases = append(cases, b.NewLabel())
			}
			other := b.NewLabel()
			b.Switch(b.And(x, b.Const(15)), cases, other)
			for k, l := range cases {
				b.Bind(l)
				b.Return(b.Const(uint64(k*k*1000 + 3)))
			}
			b.Bind(other)
			b.Return(b.Const(77))
		}},
		{"atomics", nil, func(b *n.Builder, p, x n.Value) {
			old := b.AtomicAdd(b.Add(p, b.Const(8)), x)
			swapped := b.AtomicCompareSwap(b.Add(p, b.Const(16)), b.Load64(b.Add(p, b.Const(16))), old)
			b.Fence()
			o := b.AtomicOr(b.Add(p, b.Const(24)), b.CastUnsigned(x, 32))
			b.AtomicStore(b.Add(p, b.Const(32)), b.AtomicLoad(b.Add(p, b.Const(40)), 64))
			b.Return(b.Add(b.Add(old, swapped), b.CastUnsigned(o, 64)))
		}},
		{"vectors", nil, func(b *n.Builder, p, x n.Value) {
			v := b.Splat(ir.Vec(4, 32), b.CastUnsigned(x, 32))
			w := b.Add(v, b.VLoad(ir.Vec(4, 32), p))
			b.Return(b.CastUnsigned(b.Xor(b.ExtractLane(w, 1), b.ExtractLane(w, 3)), 64))
		}},
		{"signed-loads", nil, func(b *n.Builder, p, x n.Value) {
			i := b.And(x, b.Const(0x7f8))
			at := func(off uint64) n.Value { return b.Add(p, b.Const(off)) }
			v := b.SignExtend(b.Load8(at(0x80)), 8)
			v = b.Add(v, b.SignExtend(b.Load16(b.Add(at(0x200), i)), 16))
			v = b.Xor(v, b.CastUnsigned(b.CastUnsigned(b.SignExtend(b.Load16(at(0x7ff)), 16), 32), 64))
			v = b.Add(v, b.SignExtend(b.Load32(b.Add(p, i)), 32))
			b.Store64(at(0x1000), v)
			b.Return(b.Sub(v, b.SignExtend(b.Load8(b.Add(at(3), i)), 8)))
		}},
		{"vars", nil, func(b *n.Builder, p, x n.Value) {
			// sum and xor of the words below p+8n, n = x & 31, in a loop of
			// Vars, then a second loop that writes them back.
			k, sum, mix := b.Var(b.Const(0)), b.Var(b.Const(1)), b.Var(x)
			count := b.And(x, b.Const(31))
			head, body, done := b.NewLabel(), b.NewLabel(), b.NewLabel()
			b.Bind(head)
			b.Branch(b.Compare(b.Get(k), ir.BranchBelow, count), body)
			b.Jump(done)
			b.Bind(body)
			w := b.Load64(b.Add(p, b.ShiftLeft(b.Get(k), 3)))
			b.Set(sum, b.Add(b.Get(sum), w))
			b.Set(mix, b.Xor(b.RotateLeft(b.Get(mix), 7), b.Mul(w, b.Get(sum))))
			b.Set(k, b.Add(b.Get(k), b.Const(1)))
			b.Jump(head)
			b.Bind(done)
			b.Store64(b.Add(p, b.Const(512)), b.Get(sum))
			b.Return(b.Xor(b.Get(mix), b.Get(sum)))
		}},
		{"call-loop", nil, func(b *n.Builder, p, x n.Value) {
			// Vars live across calls in a loop.
			k, acc := b.Var(b.Const(0)), b.Var(x)
			head, done := b.NewLabel(), b.NewLabel()
			b.Bind(head)
			b.Branch(b.Compare(b.Get(k), ir.BranchAboveEqual, b.Const(5)), done)
			c := b.Load64(b.Add(p, b.ShiftLeft(b.Get(k), 3)))
			b.Set(acc, b.Add(b.CallC(b.Symbol("leaf"), b.Get(acc), c), b.Get(k)))
			b.Set(k, b.Add(b.Get(k), b.Const(1)))
			b.Jump(head)
			b.Bind(done)
			b.Return(b.Get(acc))
		}},
		{"calls", nil, func(b *n.Builder, p, x n.Value) {
			a := b.Load64(p)
			c := b.Load64(b.Add(p, b.Const(8)))
			r := b.CallC(b.Symbol("leaf"), x, a)
			r = b.CallC(b.Symbol("leaf"), r, c)
			b.Return(b.Add(b.Add(r, a), b.Mul(c, x)))
		}},
	}
}

// TestEBPFShapes lowers programs of memory, stack data, spills, switches,
// atomics, vectors and calls for eBPF and compares the interpreter's result
// and memory with irinterp's. The first parameter is the address of a
// buffer: the region's base in the interpreter, a Go slice for irinterp.
func TestEBPFShapes(t *testing.T) {
	shapes := ebpfShapeList()
	leaf := ebpfLeaf(t)
	// Without a platform stack (abi.StackNoUse) the slots are the
	// workspace below R10, and calls need a frame.
	practices := []abi.StackPractice{abi.StackPlatform, abi.StackNoUse}
	var paths []ebpfPath
	for _, cpu := range ebpfCPUs {
		for _, path := range ebpfPaths {
			paths = append(paths, path.with(0, cpu...))
		}
	}
	for _, path := range paths {
		for _, shape := range shapes {
			for _, practice := range practices {
				if practice == abi.StackNoUse && strings.Contains(shape.name, "call") {
					continue
				}
				name := ebpfCPUName(path.extensions) + "/" + path.name + "/" + shape.name
				if practice == abi.StackNoUse {
					name += "/nouse"
				}
				t.Run(name, func(t *testing.T) {
					path.begin(t)
					build := func(b *n.Builder) {
						p, x := b.Param(), b.Param()
						shape.build(b, p, x)
					}
					b := n.NewBuilder()
					build(b)
					prog, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					f := ebpfFuncOptions()
					if practice == abi.StackNoUse {
						f.Stack = compile.StackPolicy{Practice: abi.StackNoUse}
					}
					if shape.f != nil {
						shape.f(&f)
					}
					// The optimized tier hands vector programs to SSA.
					code := ebpfProgramWith(t, path, f, shape.name == "vectors", ebpfFunc{"entry", prog}, ebpfFunc{"leaf", leaf})
					forms := ebpfCheckForms(t, code, path.extensions)
					switch {
					case shape.name == "signed-loads" && !path.ssa && path.has("v4") && forms.ldxsx == 0:
						t.Errorf("no sign-extending load with v4: %+v", forms)
					case shape.name == "atomics" && path.has("atomics") && forms.atomic == 0:
						t.Errorf("no atomic instruction with the extension")
					}
					defer func() {
						if t.Failed() {
							t.Logf("listing:\n%s", ebpfListing(t, path, f, prog))
						}
					}()
					// A Stream of the same function gives the same code.
					want, err := compile.Lower(path.target(t), prog, f)
					if err != nil {
						t.Fatal(err)
					}
					u, err := ebpfStream(t, path, f, build)
					if err != nil {
						t.Fatalf("Stream: %v", err)
					}
					ebpfSameCode(t, u, want)
					ebpfRunShape(t, prog, code, leaf)
				})
			}
		}
	}
	// Big-endian accesses and stack areas at constant offsets, which the
	// Builder does not make, as IR.
	raw := []struct {
		name    string
		program *ir.Program
	}{{"big-endian", ebpfBigEndianProgram()}, {"stack-areas", ebpfStackAreaProgram()}}
	for _, path := range ebpfPaths {
		for _, r := range raw {
			t.Run(path.name+"/"+r.name, func(t *testing.T) {
				path.begin(t)
				code := ebpfProgramWith(t, path, ebpfFuncOptions(), false, ebpfFunc{"entry", r.program}, ebpfFunc{"leaf", leaf})
				defer func() {
					if t.Failed() {
						t.Logf("listing:\n%s", ebpfListing(t, path, ebpfFuncOptions(), r.program))
					}
				}()
				ebpfRunShape(t, r.program, code, leaf)
			})
		}
	}
}

// ebpfStackAreaProgram stores to and loads from two stack areas at constant
// offsets, which other targets fold into accesses at the stack pointer,
// with a call between that keeps them, and returns what it loaded.
func ebpfStackAreaProgram() *ir.Program {
	pr := &ir.Program{StackAreas: []ir.StackArea{{Bytes: 16, Align: 8}, {Bytes: 64, Align: 8}}}
	add := func(ins ir.Instruction) int {
		pr.Instructions = append(pr.Instructions, ins)
		return len(pr.Instructions) - 1
	}
	at := func(area uint64, off uint64) int {
		sa := add(ir.Instruction{Op: ir.OpStackAddress, Bits: 64, Imm: area})
		if off == 0 {
			return sa
		}
		return add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sa, B: add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: off})})
	}
	p := add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	x := add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	v := add(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: p})
	add(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: at(0, 0), B: v})
	add(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: at(0, 8), B: x})
	add(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: at(1, 24), B: v})
	add(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: at(1, 60), B: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x})})
	leaf := add(ir.Instruction{Op: ir.OpConst, Bits: 64, Symbol: "leaf"})
	r := add(ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{leaf, x, v}})
	sum := add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: r, B: add(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: at(0, 8)})})
	sum = add(ir.Instruction{Op: ir.OpXor, Bits: 64, A: sum, B: add(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: at(1, 24)})})
	w := add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: add(ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: at(1, 60)})})
	sum = add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: w})
	sum = add(ir.Instruction{Op: ir.OpSub, Bits: 64, A: sum, B: add(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: at(0, 0)})})
	add(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: p, B: sum})
	pr.Result = sum
	return pr
}

// ebpfBigEndianProgram loads and stores big-endian values at constant and
// indexed offsets from its first parameter, the index its second masked.
func ebpfBigEndianProgram() *ir.Program {
	be := ir.ByteOrderBigEndian
	return &ir.Program{Result: 16, Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpConst, Bits: 64, Imm: 0xff8}, {Op: ir.OpAnd, Bits: 64, A: 1, B: 2},
		{Op: ir.OpConst, Bits: 64, Imm: 16}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 4},
		{Op: ir.OpLoad64, Bits: 64, A: 5, ByteOrder: be},
		{Op: ir.OpAdd, Bits: 64, A: 0, B: 3},
		{Op: ir.OpLoad32, Bits: 32, A: 7, ByteOrder: be},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 8},
		{Op: ir.OpXor, Bits: 64, A: 6, B: 9},
		{Op: ir.OpConst, Bits: 64, Imm: 5}, {Op: ir.OpAdd, Bits: 64, A: 7, B: 11},
		{Op: ir.OpLoad16, Bits: 16, A: 12, ByteOrder: be},
		{Op: ir.OpCastUnsigned, Bits: 64, A: 13},
		{Op: ir.OpConst, Bits: 64, Imm: 3}, {Op: ir.OpXor, Bits: 64, A: 10, B: 14},
		{Op: ir.OpConst, Bits: 64, Imm: 2000}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 17},
		{Op: ir.OpStore64, Bits: 64, A: 18, B: 16, ByteOrder: be},
		{Op: ir.OpAdd, Bits: 64, A: 18, B: 3},
		{Op: ir.OpCastUnsigned, Bits: 32, A: 16},
		{Op: ir.OpStore32, Bits: 32, A: 20, B: 21, ByteOrder: be},
		{Op: ir.OpConst, Bits: 64, Imm: 3001}, {Op: ir.OpAdd, Bits: 64, A: 0, B: 23},
		{Op: ir.OpCastUnsigned, Bits: 16, A: 16},
		{Op: ir.OpStore16, Bits: 16, A: 24, B: 25, ByteOrder: be},
	}}
}

// ebpfRunShape runs code, prog's image with the callee "leaf", and compares
// its result and memory with irinterp's for several second parameters. The
// first parameter is the address of a buffer: the region's base in the
// interpreter, a Go slice for irinterp.
func ebpfRunShape(t *testing.T, prog ir.Input, code []byte, leaf *ir.SealedProgram) {
	t.Helper()
	const size = 1 << 16
	for _, xv := range []uint64{0, 1, 5, 13, 0x7ff, 0xfedcba9876543210} {
		initial := make([]byte, size)
		for i := range initial {
			initial[i] = byte(i*131 + i>>8)
		}
		host := bytes.Clone(initial)
		want, err := irinterp.Run(prog, []uint64{uint64(uintptr(unsafe.Pointer(&host[0]))), xv}, &irinterp.Options{
			Symbols: map[string]uint64{"leaf": 1},
			Call: func(c irinterp.Call) (uint64, error) {
				r, err := irinterp.Run(leaf, c.Args, nil)
				return r.Lo, err
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		vm := bytes.Clone(initial)
		got, err := runVM(code, 0, [5]uint64{vmRegionBase, xv}, vm, 1<<20)
		if err != nil || got != want.Lo {
			t.Errorf("x %#x: got %#x (%v), want %#x", xv, got, err, want.Lo)
		}
		if !bytes.Equal(vm, host) {
			for i := range vm {
				if vm[i] != host[i] {
					t.Errorf("x %#x: memory differs first at %d: %#x, want %#x", xv, i, vm[i], host[i])
					break
				}
			}
		}
	}
}

// ebpfListing is the listing of p lowered for eBPF along path.
func ebpfListing(t *testing.T, path ebpfPath, f compile.Func, p ir.Input) string {
	u, err := compile.Lower(path.target(t), p, f)
	if err != nil {
		return err.Error()
	}
	listing, err := u.Listing()
	if err != nil {
		return err.Error()
	}
	return listing
}

// TestEBPFSignedWords checks that eBPF passes and returns narrow signed
// words zero-extended, as its convention has no sign extension, and that a
// caller reads a callee's narrow signed result at its width.
func TestEBPFSignedWords(t *testing.T) {
	signed8 := abi.Word{Kind: abi.WordSigned, Bits: 8}
	callee := n.NewBuilder()
	callee.Results(signed8)
	callee.Return(callee.Sub(callee.ParamWord(signed8), callee.ConstBits(8, 3)))
	leaf, err := callee.Finish()
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	b.Results(abi.Word{Kind: abi.WordSigned, Bits: 16})
	x := b.ParamWord(signed8)
	r := b.Call(abi.C, b.Symbol("leaf"), abi.Signature{Params: []abi.Word{signed8}, Results: []abi.Word{signed8}}, x)[0]
	b.Return(b.Add(b.CastUnsigned(b.SignExtend(r, 8), 16), b.ConstBits(16, 1)))
	entry, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			code := ebpfProgram(t, path, ebpfFunc{"entry", entry}, ebpfFunc{"leaf", leaf})
			for _, x := range []uint64{0, 1, 2, 3, 4, 0x7f, 0x80, 0x82, 0xff} {
				got, err := runVM(code, 0, [5]uint64{x}, nil, 1<<16)
				want := uint64(uint16(int16(int8(uint8(x)-3)) + 1))
				if err != nil || got != want {
					t.Errorf("x %#x: got %#x (%v), want %#x", x, got, err, want)
				}
			}
		})
	}
}

// TestEBPFNoSaves checks that a function keeping values in r6-r9 across
// calls saves none of them: the VM restores them for the caller. No slot
// stores or loads one of them, though values may still be spilled from
// other registers.
func TestEBPFNoSaves(t *testing.T) {
	b := n.NewBuilder()
	x, y := b.Param(), b.Param()
	a, c := b.Mul(x, y), b.Xor(x, y)
	r := b.CallC(b.Symbol("leaf"), x, y)
	r = b.CallC(b.Symbol("leaf"), r, a)
	b.Return(b.Add(b.Add(r, a), b.Add(c, b.Mul(x, y))))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	saved := regexp.MustCompile(`\(r10 [-+]?[0-9]+\) = r[6-9]$|r[6-9] = \*\(u64 \*\)\(r10`)
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			listing := ebpfListing(t, path, ebpfFuncOptions(), p)
			if !strings.Contains(listing, "r6") {
				t.Errorf("want values in r6-r9:\n%s", listing)
			}
			for _, line := range strings.Split(listing, "\n") {
				if saved.MatchString(line) {
					t.Errorf("r6-r9 saved or restored: %q in\n%s", line, listing)
					break
				}
			}
		})
	}
}
