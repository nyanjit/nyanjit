package compile_test

import (
	"bytes"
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

// TestEBPFShapes lowers programs of memory, stack data, spills, switches,
// atomics, vectors and calls for eBPF and compares the interpreter's result
// and memory with irinterp's. The first parameter is the address of a
// buffer: the region's base in the interpreter, a Go slice for irinterp.
func TestEBPFShapes(t *testing.T) {
	const size = 1 << 16
	shapes := []struct {
		name  string
		f     func(f *compile.Func)
		build func(b *n.Builder, p, x n.Value)
	}{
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
		{"calls", nil, func(b *n.Builder, p, x n.Value) {
			a := b.Load64(p)
			c := b.Load64(b.Add(p, b.Const(8)))
			r := b.CallC(b.Symbol("leaf"), x, a)
			r = b.CallC(b.Symbol("leaf"), r, c)
			b.Return(b.Add(b.Add(r, a), b.Mul(c, x)))
		}},
	}
	leaf := ebpfLeaf(t)
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			b := n.NewBuilder()
			p, x := b.Param(), b.Param()
			shape.build(b, p, x)
			prog, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			f := ebpfFuncOptions()
			if shape.f != nil {
				shape.f(&f)
			}
			code := ebpfProgramWith(t, compile.TierOptimized, f, ebpfFunc{"entry", prog}, ebpfFunc{"leaf", leaf})
			defer func() {
				if t.Failed() {
					t.Logf("listing:\n%s", ebpfListing(t, compile.TierOptimized, f, prog))
				}
			}()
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
		})
	}
}

// ebpfListing is the listing of p lowered for eBPF at tier.
func ebpfListing(t *testing.T, tier compile.Tier, f compile.Func, p ir.Input) string {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, f)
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
	code := ebpfProgram(t, compile.TierOptimized, ebpfFunc{"entry", entry}, ebpfFunc{"leaf", leaf})
	for _, x := range []uint64{0, 1, 2, 3, 4, 0x7f, 0x80, 0x82, 0xff} {
		got, err := runVM(code, 0, [5]uint64{x}, nil, 1<<16)
		want := uint64(uint16(int16(int8(uint8(x)-3)) + 1))
		if err != nil || got != want {
			t.Errorf("x %#x: got %#x (%v), want %#x", x, got, err, want)
		}
	}
}

// TestEBPFNoSaves checks that a function keeping values in r6-r9 across
// calls saves none of them: the VM restores them for the caller.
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
	listing := ebpfListing(t, compile.TierOptimized, ebpfFuncOptions(), p)
	if strings.Contains(listing, "r10") || !strings.Contains(listing, "r6") {
		t.Errorf("want values in r6-r9 and no frame:\n%s", listing)
	}
}
