package compile_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// ebpfCPUs are the CPU extensions the tests lower for: cpu v3 alone, "v4"
// and "atomics".
var ebpfCPUs = [][]string{nil, {"v4"}, {"atomics"}}

func ebpfCPUName(extensions []string) string {
	if len(extensions) == 0 {
		return "v3"
	}
	return strings.Join(extensions, "+")
}

// has reports whether the path's CPU has extension.
func (p ebpfPath) has(extension string) bool { return slices.Contains(p.extensions, extension) }

// ebpfForms counts the cpu v4 and atomic instructions of code; fence
// counts the atomics of the fence (a fetch-or at r10-8).
type ebpfForms struct {
	sdiv, smod, movsx, ldxsx, bswap, gotol, atomic, fence int
}

func (f ebpfForms) v4() int { return f.sdiv + f.smod + f.movsx + f.ldxsx + f.bswap + f.gotol }

func ebpfFormsIn(code []byte) ebpfForms {
	var f ebpfForms
	for pc := 0; pc+8 <= len(code); pc += 8 {
		op, off := code[pc], int16(uint16(code[pc+2])|uint16(code[pc+3])<<8)
		class, operation := op&7, op&0xf0
		switch {
		case op == 0x18: // lddw takes two slots
			pc += 8
		case (class == 4 || class == 7) && operation == 0x30 && off == 1:
			f.sdiv++
		case (class == 4 || class == 7) && operation == 0x90 && off == 1:
			f.smod++
		case (class == 4 || class == 7) && operation == 0xb0 && off != 0:
			f.movsx++
		case class == 7 && operation == 0xd0:
			f.bswap++
		case class == 1 && op&0xe0 == 0x80:
			f.ldxsx++
		case class == 6 && operation == 0x00:
			f.gotol++
		case class == 3 && op&0xe0 == 0xc0:
			f.atomic++
			if code[pc+1]&0xf == 10 && off == -8 && code[pc+4] == 0x41 {
				f.fence++
			}
		}
	}
	return f
}

// ebpfCheckForms fails t when code, lowered for the CPU extensions, uses a
// cpu v4 form without "v4" or an atomic one without "atomics", and returns
// its counts.
func ebpfCheckForms(t *testing.T, code []byte, extensions []string) ebpfForms {
	t.Helper()
	f := ebpfFormsIn(code)
	if !slices.Contains(extensions, "v4") && f.v4() != 0 {
		t.Errorf("cpu v4 forms without the extension: %+v", f)
	}
	if !slices.Contains(extensions, "atomics") && f.atomic != 0 {
		t.Errorf("%d atomic instructions without the extension", f.atomic)
	}
	return f
}

// TestEBPFBranchReach checks a branch beyond 16 bits of instructions: at cpu
// v3, which has no long form, it is ErrBackendLimit; with "v4" it is the
// inverted condition over a gotol, and runs both ways.
func TestEBPFBranchReach(t *testing.T) {
	b := n.NewBuilder()
	x, y := b.Param(), b.Param()
	l := b.NewLabel()
	b.Branch(b.Compare(x, ir.BranchLess, y), l)
	v := x
	for i := range 40000 {
		v = b.Add(b.Mul(v, y), b.Const(uint64(i)*0x123456789))
	}
	b.Return(v)
	b.Bind(l)
	b.Return(y)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name, func(t *testing.T) {
			path.begin(t)
			if _, err := compile.Lower(path.target(t), p, ebpfFuncOptions()); !errors.Is(err, compile.ErrBackendLimit) {
				t.Fatalf("got %v, want ErrBackendLimit", err)
			}
		})
		t.Run(path.name+"/v4", func(t *testing.T) {
			path.begin(t)
			path := path.with(0, "v4")
			code := ebpfProgram(t, path, ebpfFunc{"entry", p})
			if f := ebpfCheckForms(t, code, path.extensions); f.gotol == 0 {
				t.Errorf("no gotol: %+v", f)
			}
			for _, args := range [][2]uint64{{1, 2}, {2, 1}, {5, 5}, {^uint64(0), 3}} {
				want, err := irinterp.Run(p, args[:], &irinterp.Options{MaxSteps: 1 << 20})
				if err != nil {
					t.Fatal(err)
				}
				got, err := runVM(code, 0, [5]uint64{args[0], args[1]}, nil, 1<<20)
				if err != nil || got != want.Lo {
					t.Errorf("%v: got %#x (%v), want %#x", args, got, err, want.Lo)
				}
			}
		})
	}
	// Two long arms: the end of the first jumps over the second, a jump
	// beyond 16 bits.
	b = n.NewBuilder()
	x, y = b.Param(), b.Param()
	other, join := b.NewLabel(), b.NewLabel()
	r := b.Var(x)
	b.Branch(b.Compare(x, ir.BranchBelow, y), other)
	v = x
	for i := range 20000 {
		v = b.Add(b.Mul(v, y), b.Const(uint64(i)*0x123456789))
	}
	b.Set(r, v)
	b.Jump(join)
	b.Bind(other)
	v = y
	for i := range 20000 {
		v = b.Xor(b.Mul(v, x), b.Const(uint64(i)*0x987654321))
	}
	b.Set(r, v)
	b.Bind(join)
	b.Return(b.Get(r))
	arms, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name+"/v4-arms", func(t *testing.T) {
			path.begin(t)
			path := path.with(0, "v4")
			code := ebpfProgram(t, path, ebpfFunc{"entry", arms})
			if f := ebpfCheckForms(t, code, path.extensions); f.gotol < 2 {
				t.Errorf("want gotol for the branch and the jump: %+v", f)
			}
			for _, args := range [][2]uint64{{1, 2}, {2, 1}} {
				want, err := irinterp.Run(arms, args[:], &irinterp.Options{MaxSteps: 1 << 20})
				if err != nil {
					t.Fatal(err)
				}
				if got, err := runVM(code, 0, [5]uint64{args[0], args[1]}, nil, 1<<20); err != nil || got != want.Lo {
					t.Errorf("%v: got %#x (%v), want %#x", args, got, err, want.Lo)
				}
			}
		})
	}
	// A backward jump beyond 16 bits: a loop around a long body.
	b = n.NewBuilder()
	x, y = b.Param(), b.Param()
	k := b.Var(b.Const(0))
	acc := b.Var(x)
	head, done := b.NewLabel(), b.NewLabel()
	b.Bind(head)
	b.Branch(b.Compare(b.Get(k), ir.BranchAboveEqual, b.Const(3)), done)
	v = b.Get(acc)
	for i := range 20000 {
		v = b.Xor(b.Mul(v, y), b.Const(uint64(i)*0x9e3779b97f4a7c15))
	}
	b.Set(acc, v)
	b.Set(k, b.Add(b.Get(k), b.Const(1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Get(acc))
	loop, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range ebpfPaths {
		t.Run(path.name+"/loop", func(t *testing.T) {
			path.begin(t)
			if _, err := compile.Lower(path.target(t), loop, ebpfFuncOptions()); !errors.Is(err, compile.ErrBackendLimit) {
				t.Fatalf("got %v, want ErrBackendLimit", err)
			}
		})
		t.Run(path.name+"/v4-loop", func(t *testing.T) {
			path.begin(t)
			path := path.with(0, "v4")
			code := ebpfProgram(t, path, ebpfFunc{"entry", loop})
			if f := ebpfCheckForms(t, code, path.extensions); f.gotol == 0 {
				t.Errorf("no gotol: %+v", f)
			}
			want, err := irinterp.Run(loop, []uint64{7, 0x12345}, &irinterp.Options{MaxSteps: 1 << 20})
			if err != nil {
				t.Fatal(err)
			}
			if got, err := runVM(code, 0, [5]uint64{7, 0x12345}, nil, 1<<20); err != nil || got != want.Lo {
				t.Errorf("got %#x (%v), want %#x", got, err, want.Lo)
			}
		})
	}
}

// TestEBPFAtomics runs every atomic operation at every width, and the
// ordered loads, stores and fences, against irinterp, which runs one
// thread: as real atomics with the "atomics" extension, as plain accesses
// without it, and under a region. The code has atomic instructions exactly
// when the extension asks for them.
func TestEBPFAtomics(t *testing.T) {
	type operation struct {
		name  string
		build func(b *n.Builder, at, x, y n.Value) n.Value
	}
	operations := []operation{
		{"load", func(b *n.Builder, at, x, _ n.Value) n.Value { return b.AtomicLoad(at, uint8(x.Bits())) }},
		{"load-acquire", func(b *n.Builder, at, x, _ n.Value) n.Value {
			return b.AtomicLoadOrder(at, uint8(x.Bits()), ir.MemoryOrderAcquire)
		}},
		{"store", func(b *n.Builder, at, x, _ n.Value) n.Value {
			b.AtomicStore(at, x)
			return b.ConstBits(uint8(x.Bits()), 0)
		}},
		{"store-release", func(b *n.Builder, at, x, _ n.Value) n.Value {
			b.AtomicStoreOrder(at, x, ir.MemoryOrderRelease)
			return b.ConstBits(uint8(x.Bits()), 0)
		}},
		{"add", func(b *n.Builder, at, x, _ n.Value) n.Value { return b.AtomicAdd(at, x) }},
		{"and", func(b *n.Builder, at, x, _ n.Value) n.Value { return b.AtomicAnd(at, x) }},
		{"or", func(b *n.Builder, at, x, _ n.Value) n.Value { return b.AtomicOr(at, x) }},
		{"xor", func(b *n.Builder, at, x, _ n.Value) n.Value { return b.AtomicXor(at, x) }},
		{"swap", func(b *n.Builder, at, x, _ n.Value) n.Value { return b.AtomicSwap(at, x) }},
		{"cas", func(b *n.Builder, at, x, y n.Value) n.Value { return b.AtomicCompareSwap(at, x, y) }},
		{"fences", func(b *n.Builder, at, x, y n.Value) n.Value {
			b.Fence()
			old := b.AtomicAdd(at, x)
			b.FenceOrder(ir.MemoryOrderAcquire)
			b.FenceOrder(ir.MemoryOrderStoreStore)
			return b.Add(old, y)
		}},
	}
	for _, region := range []uint8{0, 16} {
		for _, extensions := range [][]string{nil, {"atomics"}} {
			for _, base := range ebpfPaths {
				path := base.with(region, extensions...)
				for _, w := range []uint8{8, 16, 32, 64} {
					for _, o := range operations {
						name := fmt.Sprintf("%s/region%d/%s/%d/%s", ebpfCPUName(extensions), region, path.name, w, o.name)
						t.Run(name, func(t *testing.T) {
							path.begin(t)
							// The field at p + off, off each aligned place
							// in its word and the next word's; the second
							// atomic on the same field sees the first.
							b := n.NewBuilder()
							p, x, y, off := b.Param(), b.ParamBits(w), b.ParamBits(w), b.Param()
							at := b.Add(p, b.And(off, b.Const(7)))
							if w > 8 {
								at = b.Add(p, b.ShiftLeft(b.And(off, b.Const(7)), uint8(bits.TrailingZeros8(w/8))))
							}
							r := o.build(b, at, x, y)
							r2 := o.build(b, b.Add(at, b.Const(0)), y, x)
							b.Return(b.Add(b.CastUnsigned(r, 64), b.ShiftLeft(b.CastUnsigned(r2, 64), 1)))
							prog, err := b.Finish()
							if err != nil {
								t.Fatal(err)
							}
							code := ebpfProgram(t, path, ebpfFunc{"entry", prog})
							forms := ebpfCheckForms(t, code, path.extensions)
							if path.has("atomics") && forms.atomic == 0 {
								t.Errorf("no atomic instruction with the extension")
							}
							// Three fences each time, and two around each
							// narrow load or store.
							fences := map[string]int{"fences": 6}[o.name]
							if w < 32 && strings.HasPrefix(o.name, "load") || w < 32 && strings.HasPrefix(o.name, "store") {
								fences = 4
							}
							if path.has("atomics") && forms.fence != fences {
								t.Errorf("%d fences, want %d", forms.fence, fences)
							}
							mask := ^uint64(0) >> (64 - w)
							for k, xv := range ebpfPatterns {
								yv := ebpfPatterns[(k*5+3)%len(ebpfPatterns)]
								for _, offv := range []uint64{0, 1, 2, 3, 5} {
									initial := make([]byte, 64)
									for i := range initial {
										initial[i] = byte(i*29 + 11 + k)
									}
									if o.name == "cas" && k%2 == 0 {
										// The swap succeeds.
										xv = 0
										for i := uint8(0); i < w/8; i++ {
											xv |= uint64(initial[ebpfAtomicOffset(w, offv)+int(i)]) << (8 * i)
										}
									}
									host := bytes.Clone(initial)
									want, err := irinterp.Run(prog, []uint64{uint64(uintptr(unsafe.Pointer(&host[0]))), xv & mask, yv & mask, offv}, nil)
									if err != nil {
										t.Fatal(err)
									}
									memory := make([]byte, 1<<16+8)
									copy(memory, initial)
									var got uint64
									if region != 0 {
										got, err = ebpfRegionRun(code, memory, 0, xv&mask, yv&mask, offv)
									} else {
										got, err = runVM(code, 0, [5]uint64{vmRegionBase, xv & mask, yv & mask, offv}, memory, 1<<16)
									}
									if err != nil || got != want.Lo || !bytes.Equal(memory[:64], host) {
										t.Fatalf("x %#x y %#x off %d: got %#x (%v), want %#x; memory\n%x, want\n%x", xv&mask, yv&mask, offv, got, err, want.Lo, memory[:64], host)
									}
								}
							}
						})
					}
				}
			}
		}
	}
}

// ebpfAtomicOffset is the byte offset TestEBPFAtomics' field takes for
// width w and off.
func ebpfAtomicOffset(w uint8, off uint64) int {
	return int(off&7) << bits.TrailingZeros8(w/8)
}
