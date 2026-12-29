package compile_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// targetWith is the path's eBPF Target with RegionBits region and the CPU
// extensions.
func (p ebpfPath) targetWith(t *testing.T, region uint8, extensions ...string) compile.Target {
	t.Helper()
	return p.with(region, extensions...).target(t)
}

// TestEBPFRegionSpec checks NewTarget's rule for RegionBits: 3 to 31 on
// ebpf, 0 elsewhere.
func TestEBPFRegionSpec(t *testing.T) {
	for _, c := range []struct {
		arch string
		bits uint8
		ok   bool
	}{{"ebpf", 0, true}, {"ebpf", 3, true}, {"ebpf", 31, true}, {"ebpf", 2, false}, {"ebpf", 32, false}, {"amd64", 16, false}, {"arm64", 0, true}} {
		_, err := compile.NewTarget(compile.TargetSpec{Architecture: c.arch, RegionBits: c.bits})
		if (err == nil) != c.ok || err != nil && !errors.Is(err, compile.ErrInvalidFunction) {
			t.Errorf("%s RegionBits %d: %v", c.arch, c.bits, err)
		}
	}
	// Specs that differ only in RegionBits are different Targets.
	a, _ := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", RegionBits: 12})
	b, _ := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", RegionBits: 13})
	if a == b || a.Spec().RegionBits != 12 {
		t.Errorf("RegionBits is not part of the Target: %v %v", a.Spec(), b.Spec())
	}
}

// ebpfRegionRun runs code, a region program, with memory as the region:
// r1 is its base, the parameters follow in r2-r5.
func ebpfRegionRun(code []byte, memory []byte, params ...uint64) (uint64, error) {
	var args [5]uint64
	copy(args[1:], params)
	return runVM(code, 0, args, memory, 1<<20)
}

// TestEBPFRegionShapes lowers TestEBPFShapes' programs with a 64 KiB region
// and checks, for addresses inside it, that each runs as the same program
// without one does with the region's address: the same result and memory.
// The programs that index a stack area by a value are refused. Each is also
// lowered through a Stream, whose code must be Lower's, and the report
// lists its two parameters in R2 and R3.
func TestEBPFRegionShapes(t *testing.T) {
	const bits = 16
	leaf := ebpfLeaf(t)
	for _, path := range ebpfPaths {
		for _, shape := range ebpfShapeList() {
			t.Run(path.name+"/"+shape.name, func(t *testing.T) {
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
				if shape.f != nil {
					shape.f(&f)
				}
				region := path.targetWith(t, bits)
				if shape.name == "stack" {
					// An element indexed by x: its address is a value.
					if _, err := compile.Lower(region, prog, f); !errors.Is(err, compile.ErrUnsupported) {
						t.Fatalf("got %v, want ErrUnsupported", err)
					}
					sb := n.NewBuilderFor(region, f)
					build(sb)
					if _, err := sb.Lower(); !errors.Is(err, compile.ErrUnsupported) {
						t.Fatalf("Stream: got %v, want ErrUnsupported", err)
					}
					return
				}
				u, err := compile.Lower(region, prog, f)
				if err != nil {
					t.Fatal(err)
				}
				// Vector programs are the engine's under a region; the
				// optimized tier also hands it the minimum and maximum.
				vectors := shape.name == "vectors"
				if !vectors {
					path.check(t, shape.name, u, false)
				}
				if got := u.Report().ArgumentRegisters(); !slices.Equal(got, []string{"R2", "R3"}) {
					t.Errorf("argument registers %v, want [R2 R3]", got)
				}
				sb := n.NewBuilderFor(region, f)
				build(sb)
				stream, err := sb.Lower()
				if err != nil {
					t.Fatalf("Stream: %v", err)
				}
				ebpfSameCode(t, stream, u)
				code := ebpfLinkedWith(t, region, f, nil, ebpfFunc{"entry", prog}, ebpfFunc{"leaf", leaf})
				plain := ebpfProgramWith(t, path, f, vectors, ebpfFunc{"entry", prog}, ebpfFunc{"leaf", leaf})
				defer func() {
					if t.Failed() {
						listing, _ := u.Listing()
						t.Logf("listing:\n%s", listing)
					}
				}()
				for _, xv := range []uint64{0, 1, 5, 13, 0x7ff, 0xfedcba9876543210} {
					initial := make([]byte, 1<<bits+8)
					for i := range initial {
						initial[i] = byte(i*131 + i>>8)
					}
					want := bytes.Clone(initial)
					wr, werr := runVM(plain, 0, [5]uint64{vmRegionBase, xv}, want, 1<<20)
					got := bytes.Clone(initial)
					gr, gerr := ebpfRegionRun(code, got, 0, xv)
					if gerr != nil || werr != nil || gr != wr {
						t.Errorf("x %#x: got %#x (%v), want %#x (%v)", xv, gr, gerr, wr, werr)
					}
					if !bytes.Equal(got, want) {
						for i := range got {
							if got[i] != want[i] {
								t.Errorf("x %#x: memory differs first at %d: %#x, want %#x", xv, i, got[i], want[i])
								break
							}
						}
					}
				}
			})
		}
	}
	// Stack areas at constant offsets stay on the stack, with a call
	// between.
	for _, path := range ebpfPaths {
		t.Run(path.name+"/stack-areas", func(t *testing.T) {
			path.begin(t)
			prog := ebpfStackAreaProgram()
			code := ebpfLinkedWith(t, path.targetWith(t, bits), ebpfFuncOptions(), nil, ebpfFunc{"entry", prog}, ebpfFunc{"leaf", leaf})
			plain := ebpfProgram(t, path, ebpfFunc{"entry", prog}, ebpfFunc{"leaf", leaf})
			for _, xv := range []uint64{0, 3, 0xfedcba9876543210} {
				want := make([]byte, 1<<bits+8)
				got := make([]byte, 1<<bits+8)
				wr, werr := runVM(plain, 0, [5]uint64{vmRegionBase, xv}, want, 1<<20)
				gr, gerr := ebpfRegionRun(code, got, 0, xv)
				if gerr != nil || werr != nil || gr != wr || !bytes.Equal(got, want) {
					t.Errorf("x %#x: got %#x (%v), want %#x (%v)", xv, gr, gerr, wr, werr)
				}
			}
		})
	}
}

// ebpfRegionCase is a TestEBPFRegionWrap program: build makes it with at,
// the address an access takes. The region program's at is the address
// itself; its oracle's is base + (address & mask), base its first
// parameter, for irinterp.
type ebpfRegionCase struct {
	name  string
	build func(b *n.Builder, at func(n.Value) n.Value, base, p, x n.Value)
}

// TestEBPFRegionWrap checks against irinterp that region programs mask
// every address, an IR offset included: accesses beyond the region wrap
// into it, the last bytes of the region are stored and loaded, an
// unaligned access at its end reaches into the 8 bytes past it, symbols are
// region offsets, calls between region functions pass the base, and
// floating point calls softfloat functions, which take none.
func TestEBPFRegionWrap(t *testing.T) {
	const bits = 12
	const size = 1 << bits
	cases := []ebpfRegionCase{
		{"offsets", func(b *n.Builder, at func(n.Value) n.Value, _, p, x n.Value) {
			off := func(c uint64) n.Value { return at(b.Add(p, b.Const(c))) }
			v := b.Load64(off(0))
			for _, c := range []uint64{8, size - 8, size, size + 24, 5000, 0x10003, ^uint64(7), 0x123456789, 1 << 40} {
				v = b.Add(b.Mul(v, b.Const(31)), b.Load64(off(c)))
				b.Store64(off(c+16), b.Xor(v, x))
			}
			b.Return(v)
		}},
		{"last-bytes", func(b *n.Builder, at func(n.Value) n.Value, _, p, x n.Value) {
			off := func(c uint64) n.Value { return at(b.Add(p, b.Const(c))) }
			b.Store8(off(size-1), b.CastUnsigned(x, 8))
			b.Store16(off(size-4), b.CastUnsigned(b.ShiftRight(x, 8), 16))
			b.Store32(off(size-8), b.CastUnsigned(b.ShiftRight(x, 16), 32))
			b.Store64(off(size-16), b.Mul(x, b.Const(3)))
			// Unaligned, running into the 8 bytes past the region.
			b.Store64(off(size-3), b.Add(x, b.Const(0x1122334455667788)))
			v := b.Xor(b.Load64(off(size-8)), b.Load64(off(size-5)))
			v = b.Add(v, b.CastUnsigned(b.Load16(off(size-1)), 64))
			b.Return(b.Add(v, b.CastUnsigned(b.Load8(off(2*size-1)), 64)))
		}},
		{"indexed", func(b *n.Builder, at func(n.Value) n.Value, _, p, x n.Value) {
			i := b.ShiftLeft(b.And(x, b.Const(0xffff)), 3)
			v := b.Load64(at(b.Add(p, i)))
			b.Store32(at(b.Add(b.Add(p, i), b.Const(4))), b.CastUnsigned(v, 32))
			v = b.Add(v, b.SignExtend(b.Load16(at(b.Add(p, b.Const(size+2)))), 16))
			b.Return(v)
		}},
		{"symbols", func(b *n.Builder, at func(n.Value) n.Value, _, p, x n.Value) {
			table := b.CastUnsigned(b.Symbol("table"), 64)
			b.Store64(at(b.Add(table, b.Const(16))), x)
			b.Return(b.Add(b.Load64(at(table)), b.Load64(at(b.Add(table, b.Const(8+size))))))
		}},
		{"atomics", func(b *n.Builder, at func(n.Value) n.Value, _, p, x n.Value) {
			// Plain without the "atomics" extension.
			old := b.AtomicAdd(at(b.Add(p, b.Const(size+8))), x)
			b.AtomicStore(at(b.Add(p, b.Const(2*size-16))), b.Mul(old, x))
			b.Return(b.Add(old, b.AtomicLoad(at(b.Add(p, b.Const(size+8))), 64)))
		}},
		{"calls", func(b *n.Builder, at func(n.Value) n.Value, base, p, x n.Value) {
			// The leaf stores x at p+8 and returns the word at p.
			args := []n.Value{b.Add(p, b.Const(size+64)), x}
			if base != (n.Value{}) {
				args = append([]n.Value{base}, args...)
			}
			r := b.CallC(b.Symbol("store"), args...)
			// The first call leaves r1 to the VM: the second must set it
			// again.
			args[len(args)-1] = b.Add(r, x)
			r = b.Add(r, b.CallC(b.Symbol("store"), args...))
			r = b.Add(r, b.Load64(at(b.Add(p, b.Const(72)))))
			b.Store64(at(p), r)
			b.Return(r)
		}},
		{"float", func(b *n.Builder, at func(n.Value) n.Value, _, p, x n.Value) {
			// Softfloat functions take their operands in r1-r3.
			y := b.Load64(at(b.Add(p, b.Const(size+16))))
			s := b.FMul(b.FAdd(x, y), y)
			b.Store64(at(b.Add(p, b.Const(24))), s)
			b.Return(b.FSqrt(b.FAbs(s)))
		}},
	}
	// store(p, x): *(p+8) = x; return *p.
	store := func(region bool) *ir.SealedProgram {
		b := n.NewBuilder()
		var base n.Value
		if !region {
			base = b.Param()
		}
		p, x := b.Param(), b.Param()
		at := func(a n.Value) n.Value { return a }
		if !region {
			at = func(a n.Value) n.Value { return b.Add(base, b.And(a, b.Const(size-1))) }
		}
		b.Store64(at(b.Add(p, b.Const(8))), x)
		b.Return(b.Load64(at(p)))
		prog, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		return prog
	}
	for _, path := range ebpfPaths {
		for _, c := range cases {
			t.Run(path.name+"/"+c.name, func(t *testing.T) {
				path.begin(t)
				rb := n.NewBuilder()
				p, x := rb.Param(), rb.Param()
				c.build(rb, func(a n.Value) n.Value { return a }, n.Value{}, p, x)
				prog, err := rb.Finish()
				if err != nil {
					t.Fatal(err)
				}
				ob := n.NewBuilder()
				base, op, ox := ob.Param(), ob.Param(), ob.Param()
				c.build(ob, func(a n.Value) n.Value { return ob.Add(base, ob.And(a, ob.Const(size-1))) }, base, op, ox)
				oracle, err := ob.Finish()
				if err != nil {
					t.Fatal(err)
				}
				target := path.targetWith(t, bits)
				const table = 0x1fe8 // a region offset beyond the region
				var bindings map[string]uint64
				if c.name == "symbols" {
					bindings = map[string]uint64{"table": table}
				}
				functions := []ebpfFunc{{"entry", prog}}
				if c.name == "calls" {
					functions = append(functions, ebpfFunc{"store", store(true)})
				}
				code := ebpfLinkedWith(t, target, ebpfFuncOptions(), bindings, functions...)
				defer func() {
					if t.Failed() {
						t.Logf("listing:\n%s", ebpfListingOn(target, prog))
					}
				}()
				storeOracle := store(false)
				for _, xv := range []uint64{0, 1, 0x7ff, 0x4045000000000000, 0xfedcba9876543210} {
					for _, pv := range []uint64{0, 8, size - 8, 0xfffffffffffff000, 0x123456789ab0} {
						initial := make([]byte, size+8)
						for i := range initial {
							initial[i] = byte(i*37 + i>>7)
						}
						host := bytes.Clone(initial)
						hostBase := uint64(uintptr(unsafe.Pointer(&host[0])))
						want, err := irinterp.Run(oracle, []uint64{hostBase, pv, xv}, &irinterp.Options{
							Symbols: map[string]uint64{"table": table, "store": 1},
							Call: func(call irinterp.Call) (uint64, error) {
								r, err := irinterp.Run(storeOracle, call.Args, nil)
								return r.Lo, err
							},
						})
						if err != nil {
							t.Fatal(err)
						}
						vm := bytes.Clone(initial)
						got, err := ebpfRegionRun(code, vm, pv, xv)
						name := fmt.Sprintf("p %#x x %#x", pv, xv)
						if err != nil || got != want.Lo {
							t.Fatalf("%s: got %#x (%v), want %#x", name, got, err, want.Lo)
						}
						if !bytes.Equal(vm, host) {
							for i := range vm {
								if vm[i] != host[i] {
									t.Fatalf("%s: memory differs first at %d: %#x, want %#x", name, i, vm[i], host[i])
								}
							}
						}
					}
				}
			})
		}
	}
}

// ebpfListingOn is the listing of p lowered on target.
func ebpfListingOn(target compile.Target, p ir.Input) string {
	u, err := compile.Lower(target, p, ebpfFuncOptions())
	if err != nil {
		return err.Error()
	}
	listing, err := u.Listing()
	if err != nil {
		return err.Error()
	}
	return listing
}

// TestEBPFRegionRefusals checks what RegionBits refuses: a stack area's
// address as a value (stored, returned, compared, passed, indexed by a
// value), an atomic on a stack area, a big-endian access to one, an area
// aligned above 8 bytes, and more than four parameters or call arguments.
func TestEBPFRegionRefusals(t *testing.T) {
	cases := []struct {
		name  string
		limit bool // ErrBackendLimit, else ErrUnsupported
		build func(b *n.Builder, x n.Value)
	}{
		{"stored", false, func(b *n.Builder, x n.Value) {
			b.Store64(x, b.CastUnsigned(n.StackData[[2]uint64](b).Addr(), 64))
			b.Return(x)
		}},
		{"returned", false, func(b *n.Builder, x n.Value) { b.Return(b.CastUnsigned(n.StackData[[2]uint64](b).Addr(), 64)) }},
		{"compared", false, func(b *n.Builder, x n.Value) {
			b.Return(b.CompareValue(b.CastUnsigned(n.StackData[[2]uint64](b).Addr(), 64), ir.BranchEqual, x))
		}},
		{"passed", false, func(b *n.Builder, x n.Value) {
			b.Return(b.CallC(b.Symbol("leaf"), b.CastUnsigned(n.StackData[[2]uint64](b).Addr(), 64), x))
		}},
		{"indexed", false, func(b *n.Builder, x n.Value) {
			a := b.CastUnsigned(n.StackData[[2]uint64](b).Addr(), 64)
			b.Return(b.Load64(b.Add(a, b.And(x, b.Const(8)))))
		}},
		{"params", true, func(b *n.Builder, x n.Value) {
			b.Return(b.Add(x, b.Add(b.Add(b.Param(), b.Param()), b.Add(b.Param(), b.Param()))))
		}},
		{"call-args", true, func(b *n.Builder, x n.Value) {
			b.Return(b.CallC(b.Symbol("leaf"), x, x, x, x, x))
		}},
	}
	for _, path := range ebpfPaths {
		for _, c := range cases {
			t.Run(path.name+"/"+c.name, func(t *testing.T) {
				path.begin(t)
				build := func(b *n.Builder) { c.build(b, b.Param()) }
				b := n.NewBuilder()
				build(b)
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				want := compile.ErrUnsupported
				if c.limit {
					want = compile.ErrBackendLimit
				}
				target := path.targetWith(t, 16, "atomics")
				if _, err := compile.Lower(target, p, ebpfFuncOptions()); !errors.Is(err, want) {
					t.Fatalf("got %v, want %v", err, want)
				}
				sb := n.NewBuilderFor(target, ebpfFuncOptions())
				build(sb)
				if _, err := sb.Lower(); !errors.Is(err, want) {
					t.Fatalf("Stream: got %v, want %v", err, want)
				}
				// Without a region the same function lowers.
				if _, err := compile.Lower(path.targetWith(t, 0, "atomics"), p, ebpfFuncOptions()); err != nil && !c.limit {
					t.Fatalf("without a region: %v", err)
				}
			})
		}
	}
	// IR the Builder does not make: an atomic on a stack area, a big-endian
	// access to one, and an area aligned to 16 bytes.
	area := func(align int, access ir.Instruction) *ir.Program {
		access.A = 1
		p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: 16, Align: align}}, Result: 2, Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: 64}, {Op: ir.OpStackAddress, Bits: 64}, access,
		}}
		if access.Op == ir.OpStore64 {
			access.B = 0
			p.Instructions[2] = access
			p.Instructions = append(p.Instructions, ir.Instruction{Op: ir.OpConst, Bits: 64})
			p.Result = 3
		}
		return p
	}
	raw := map[string]*ir.Program{
		"atomic":     area(8, ir.Instruction{Op: ir.OpAtomicLoad, Bits: 64}),
		"big-endian": area(8, ir.Instruction{Op: ir.OpLoad64, Bits: 64, ByteOrder: ir.ByteOrderBigEndian}),
		"aligned":    area(16, ir.Instruction{Op: ir.OpLoad64, Bits: 64}),
	}
	for _, path := range ebpfPaths {
		for name, p := range raw {
			t.Run(path.name+"/"+name, func(t *testing.T) {
				path.begin(t)
				if _, err := compile.Lower(path.targetWith(t, 16, "atomics"), p, ebpfFuncOptions()); !errors.Is(err, compile.ErrUnsupported) {
					t.Fatalf("got %v, want ErrUnsupported", err)
				}
				if _, err := compile.Lower(path.targetWith(t, 0, "atomics"), p, ebpfFuncOptions()); err != nil {
					t.Fatalf("without a region: %v", err)
				}
			})
		}
	}
}

// TestEBPFRegionNoCost checks that a target without RegionBits gives the
// same code as before the option: no R7 reserved, parameters from R1.
func TestEBPFRegionNoCost(t *testing.T) {
	b := n.NewBuilder()
	x, y := b.Param(), b.Param()
	b.Return(b.Add(b.Load64(x), y))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			u, err := compile.Lower(path.target(t), p, ebpfFuncOptions())
			if err != nil {
				t.Fatal(err)
			}
			listing, _ := u.Listing()
			if got := u.Report().ArgumentRegisters(); !slices.Equal(got, []string{"R1", "R2"}) || strings.Contains(listing, "&=") {
				t.Errorf("registers %v, listing:\n%s", got, listing)
			}
		})
	}
}
