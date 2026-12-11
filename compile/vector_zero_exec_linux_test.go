//go:build linux && (amd64 || arm64 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"encoding/binary"
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// vectorRun compiles prog at both tiers and returns the 48 bytes after the
// 16-byte input, as run on in.
func vectorRun(t *testing.T, prog *ir.SealedProgram, in []byte, scalar uint64) [][]byte {
	t.Helper()
	var outs [][]byte
	for _, tier := range peepTiers {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, prog, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}})
		if err != nil {
			t.Skipf("tier %d: %v", tier, err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		code, err := tpl.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 64)
		copy(buf, in)
		if _, err := code.Call(peepBytes(buf), uintptr(scalar)); err != nil {
			t.Fatal(err)
		}
		code.Close()
		outs = append(outs, buf[16:])
	}
	return outs
}

// TestVectorUpperHalfClear covers inserting a constant zero into the high
// 64-bit lane (a clear of the upper half) with the source dead (the same
// register) or alive afterwards (another register), and the other insert
// shapes beside it.
func TestVectorUpperHalfClear(t *testing.T) {
	in := []byte{0x80, 1, 0, 0xff, 5, 0, 0, 0xfe, 9, 8, 7, 6, 5, 4, 3, 0xaa}
	lo, hi := binary.LittleEndian.Uint64(in), binary.LittleEndian.Uint64(in[8:])
	put := func(a, b uint64) []byte {
		out := make([]byte, 16)
		binary.LittleEndian.PutUint64(out, a)
		binary.LittleEndian.PutUint64(out[8:], b)
		return out
	}
	t0 := ir.Vec(2, 64)
	const scalar = 0x1122334455667788
	type shape struct {
		name  string
		build func(b *n.Builder, p, s n.Value, x n.Value)
		want  [][]byte // outputs at +16, +32, +48
	}
	shapes := []shape{
		{"dead", func(b *n.Builder, p, s, x n.Value) {
			b.VStore(b.Add(p, b.Const(16)), b.InsertLane(x, 1, b.ConstBits(64, 0)))
		}, [][]byte{put(lo, 0)}},
		{"keep", func(b *n.Builder, p, s, x n.Value) {
			b.VStore(b.Add(p, b.Const(16)), b.InsertLane(x, 1, b.ConstBits(64, 0)))
			b.VStore(b.Add(p, b.Const(32)), x)
		}, [][]byte{put(lo, 0), put(lo, hi)}},
		{"low", func(b *n.Builder, p, s, x n.Value) {
			b.VStore(b.Add(p, b.Const(16)), b.InsertLane(x, 0, b.ConstBits(64, 0)))
			b.VStore(b.Add(p, b.Const(32)), x)
		}, [][]byte{put(0, hi), put(lo, hi)}},
		{"both", func(b *n.Builder, p, s, x n.Value) {
			y := b.InsertLane(x, 1, b.ConstBits(64, 0))
			b.VStore(b.Add(p, b.Const(16)), b.InsertLane(y, 0, b.ConstBits(64, 0)))
			b.VStore(b.Add(p, b.Const(32)), y)
		}, [][]byte{put(0, 0), put(lo, 0)}},
		{"sum", func(b *n.Builder, p, s, x n.Value) {
			y := b.InsertLane(x, 1, b.ConstBits(64, 0))
			b.VStore(b.Add(p, b.Const(16)), b.Add(y, x))
		}, [][]byte{put(lo+lo, hi)}},
		{"one", func(b *n.Builder, p, s, x n.Value) {
			b.VStore(b.Add(p, b.Const(16)), b.InsertLane(x, 1, b.ConstBits(64, 1)))
			b.VStore(b.Add(p, b.Const(32)), x)
		}, [][]byte{put(lo, 1), put(lo, hi)}},
		{"scalar", func(b *n.Builder, p, s, x n.Value) {
			b.VStore(b.Add(p, b.Const(16)), b.InsertLane(x, 1, s))
			b.VStore(b.Add(p, b.Const(32)), x)
		}, [][]byte{put(lo, scalar), put(lo, hi)}},
		{"chain", func(b *n.Builder, p, s, x n.Value) {
			y := b.InsertLane(x, 1, b.ConstBits(64, 0))
			z := b.InsertLane(y, 0, s)
			b.VStore(b.Add(p, b.Const(16)), z)
			b.VStore(b.Add(p, b.Const(32)), y)
			b.VStore(b.Add(p, b.Const(48)), x)
		}, [][]byte{put(scalar, 0), put(lo, 0), put(lo, hi)}},
	}
	for _, sh := range shapes {
		t.Run(sh.name, func(t *testing.T) {
			b := n.NewBuilder()
			p, s := b.Param(), b.Param()
			x := b.VLoad(t0, p)
			sh.build(b, p, s, x)
			b.Return(b.Const(0))
			prog, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			for tier, out := range vectorRun(t, prog, in, scalar) {
				for i, want := range sh.want {
					if got := out[16*i : 16*i+16]; fmt.Sprintf("%x", got) != fmt.Sprintf("%x", want) {
						t.Errorf("tier %d output %d: got %x want %x", tier, i, got, want)
					}
				}
			}
		})
	}
}
