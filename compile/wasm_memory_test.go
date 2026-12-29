package compile_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmMemoryBase is where the memory tests place their buffer in linear
// memory.
const wasmMemoryBase = 0x1000

// TestWasmMemory lowers loads and stores at every width and byte order for
// Wasm, at offsets an i32.add forms, and compares the result and the whole
// buffer with irinterp's. The first parameter is the buffer's address: its
// offset in linear memory, a Go slice for irinterp.
func TestWasmMemory(t *testing.T) {
	const size = 8192
	c64 := func(b *n.Builder, v uint64) n.Value { return b.ConstBits(64, v) }
	shapes := []struct {
		name  string
		big   bool
		build func(b *n.Builder, p, x n.Value)
	}{
		{"widths", false, func(b *n.Builder, p, x n.Value) {
			at := func(off uint64) n.Value { return b.Add(p, c64(b, off)) }
			v := b.Add(b.Load64(at(1)), b.CastUnsigned(b.Load8(at(40)), 64))
			b.Store64(at(9), v)
			b.Store32(at(21), b.CastUnsigned(b.Load16(at(3)), 32))
			b.Store16(at(33), b.CastUnsigned(b.Load32(at(50)), 16))
			b.Store8(at(6000), b.CastUnsigned(x, 8))
			b.Store64(at(4000), b.Load64(at(3276)))
			b.Store32(at(77), b.CastUnsigned(x, 32))
			b.Store16(at(91), x)
			i := b.And(x, c64(b, 0xff8))
			b.Store64(b.Add(at(100), i), b.Load64(b.Add(at(4000), i)))
			b.Return(b.Xor(b.Load64(at(9)), b.CastUnsigned(b.Load32(at(21)), 64)))
		}},
		{"big-endian", true, func(b *n.Builder, p, x n.Value) {
			at := func(off uint64) n.Value { return b.Add(p, c64(b, off)) }
			b.Store64(at(8), b.Add(b.Load64(at(100)), x))
			b.Store32(at(30), b.CastUnsigned(b.Load64(at(64)), 32))
			b.Store16(at(45), b.Load16(at(3)))
			v := b.Add(b.CastUnsigned(b.Load32(at(17)), 64), b.CastUnsigned(b.Load16(at(5)), 64))
			b.Return(b.Xor(v, b.Load64(at(8))))
		}},
		{"floats", false, func(b *n.Builder, p, x n.Value) {
			// Float values stored and loaded: f64.store and f32.store, and
			// loads read as floats.
			at := func(off uint64) n.Value { return b.Add(p, c64(b, off)) }
			d := b.FFromUnsigned(x, 64)
			b.Store64(at(16), b.FMul(d, c64(b, 0x4000000000000000)))
			f := b.FFromUnsigned(b.CastUnsigned(x, 32), 32)
			b.Store32(at(40), b.FAdd(f, b.ConstBits(32, 0x3f800000)))
			s := b.FAdd(b.Load64(at(16)), b.Load64(at(200)))
			b.Return(b.Xor(s, b.CastUnsigned(b.Load32(at(40)), 64)))
		}},
		{"loop", false, func(b *n.Builder, p, x n.Value) {
			// A copy loop: bytes i..i+n reversed.
			i := b.Var(c64(b, 0))
			count := b.And(x, c64(b, 255))
			head, done := b.NewLabel(), b.NewLabel()
			b.Bind(head)
			b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
			src := b.Load8(b.Add(b.Add(p, c64(b, 500)), b.Get(i)))
			b.Store8(b.Sub(b.Add(p, c64(b, 2000)), b.Get(i)), src)
			b.Set(i, b.Add(b.Get(i), c64(b, 1)))
			b.Jump(head)
			b.Bind(done)
			b.Return(b.Get(i))
		}},
	}
	target := wasmTarget(t, compile.TierOptimized)
	r := rand.New(rand.NewPCG(3, 4))
	initial := make([]byte, size)
	for i := range initial {
		initial[i] = byte(r.Uint32())
	}
	m := &wasm.Module{Pages: 1}
	var programs []*ir.SealedProgram
	listings := map[string]string{}
	for _, shape := range shapes {
		b := n.NewBuilder()
		p, x := b.ParamBits(64), b.ParamBits(64)
		shape.build(b, p, x)
		prog, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		if shape.big {
			q := prog.Clone()
			for i := range q.Instructions {
				switch q.Instructions[i].Op {
				case ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore16, ir.OpStore32, ir.OpStore64:
					q.Instructions[i].ByteOrder = ir.ByteOrderBigEndian
				}
			}
			if prog, err = ir.SealOwned(q); err != nil {
				t.Fatal(err)
			}
		}
		programs = append(programs, prog)
		l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{shape.name, prog})
		if err != nil {
			t.Fatalf("%s: %v", shape.name, err)
		}
		listings[shape.name] = l.listing
		if _, err := m.Add(l.function); err != nil {
			t.Fatal(err)
		}
	}
	module, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	xs := []uint64{0, 1, 0x1234, 0xfff8, 0x8000000000000000, 0xfedcba9876543210, 255, 77}
	var groups []wasmGroup
	for _, shape := range shapes {
		for _, x := range xs {
			sig := []string{"i64", "i64"}
			groups = append(groups, wasmGroup{
				Writes: []wasmWrite{{At: wasmMemoryBase, Data: initial}},
				Calls:  []wasmCall{{Func: shape.name, Params: sig, Results: []string{"i64"}, Args: []string{fmt.Sprint(wasmMemoryBase), fmt.Sprint(x)}}},
				Reads:  []wasmSpan{{At: wasmMemoryBase, Len: size}},
			})
		}
	}
	replies := wasmRun(t, [][]byte{module}, groups)
	for k, shape := range shapes {
		for j, x := range xs {
			reply := replies[k*len(xs)+j]
			buffer := append([]byte(nil), initial...)
			want, err := irinterp.Run(programs[k], []uint64{uint64(uintptr(unsafe.Pointer(&buffer[0]))), x}, nil)
			if err != nil {
				t.Fatalf("%s: irinterp: %v", shape.name, err)
			}
			if reply.Error != "" {
				t.Fatalf("%s: %s", shape.name, reply.Error)
			}
			got, err := reply.Calls[0].value(0)
			if err != nil || !want.Matches(got, 0) {
				t.Errorf("%s(%#x): got %#x (%v), want %v\n%s", shape.name, x, got, err, want, listings[shape.name])
			}
			if !bytes.Equal(reply.Reads[0], buffer) {
				for i := range buffer {
					if reply.Reads[0][i] != buffer[i] {
						t.Errorf("%s(%#x): memory differs first at %d: %#x, want %#x\n%s", shape.name, x, i, reply.Reads[0][i], buffer[i], listings[shape.name])
						break
					}
				}
			}
		}
	}
}

// TestWasmFolds checks the safe-fold rule (design Q3): base+offset uses
// memarg.offset only when the sum cannot pass 2^32, and otherwise forms the
// address with an i32.add, which wraps as the IR does. Each function stores
// at and loads from addresses whose expected place a Go model computes.
func TestWasmFolds(t *testing.T) {
	const pages = 2
	shapes := []struct {
		name string
		// build returns the function; address is where it stores 0x11223344
		// for argument x, and its result loads there.
		build   func(b *n.Builder, x n.Value)
		address func(x uint32) uint32
		folded  bool
	}{
		{"masked", func(b *n.Builder, x n.Value) {
			a := b.Add(b.And(x, b.ConstBits(32, 0xfff)), b.ConstBits(32, 16))
			b.Store32(a, b.ConstBits(32, 0x11223344))
			b.Return(b.CastUnsigned(b.Load32(b.Add(b.And(x, b.ConstBits(32, 0xfff)), b.ConstBits(32, 16))), 64))
		}, func(x uint32) uint32 { return x&0xfff + 16 }, true},
		{"masked64", func(b *n.Builder, x n.Value) {
			a := b.Add(b.And(b.CastUnsigned(x, 64), b.ConstBits(64, 0xffff)), b.ConstBits(64, 0x8000))
			b.Store32(a, b.ConstBits(32, 0x11223344))
			b.Return(b.CastUnsigned(b.Load32(b.Add(b.And(b.CastUnsigned(x, 64), b.ConstBits(64, 0xffff)), b.ConstBits(64, 0x8000))), 64))
		}, func(x uint32) uint32 { return x&0xffff + 0x8000 }, true},
		{"wrapping", func(b *n.Builder, x n.Value) {
			// A masked base minus 16: the offset 2^32-16 must wrap.
			a := b.Add(b.And(x, b.ConstBits(32, 0xfff0)), b.ConstBits(32, 0xfffffff0))
			b.Store32(a, b.ConstBits(32, 0x11223344))
			b.Return(b.CastUnsigned(b.Load32(b.Add(b.And(x, b.ConstBits(32, 0xfff0)), b.ConstBits(32, 0xfffffff0))), 64))
		}, func(x uint32) uint32 { return x&0xfff0 - 16 }, false},
		{"unknown", func(b *n.Builder, x n.Value) {
			// A parameter's bound is not known: no fold.
			a := b.Add(x, b.ConstBits(32, 24))
			b.Store32(a, b.ConstBits(32, 0x11223344))
			b.Return(b.CastUnsigned(b.Load32(b.Add(x, b.ConstBits(32, 24))), 64))
		}, func(x uint32) uint32 { return x + 24 }, false},
		{"wrap64", func(b *n.Builder, x n.Value) {
			// A 64-bit address whose low 32 bits wrap.
			a := b.Add(b.CastUnsigned(x, 64), b.ConstBits(64, 0xffffffff00000010))
			b.Store32(a, b.ConstBits(32, 0x11223344))
			b.Return(b.CastUnsigned(b.Load32(b.Add(b.CastUnsigned(x, 64), b.ConstBits(64, 0xffffffff00000010))), 64))
		}, func(x uint32) uint32 { return x + 16 }, false},
	}
	target := wasmTarget(t, compile.TierOptimized)
	m := &wasm.Module{Pages: pages}
	for _, shape := range shapes {
		b := n.NewBuilder()
		x := b.ParamBits(32)
		shape.build(b, x)
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{shape.name, p})
		if err != nil {
			t.Fatalf("%s: %v", shape.name, err)
		}
		if folded := strings.Contains(l.listing, "offset="); folded != shape.folded {
			t.Errorf("%s: folded %v, want %v:\n%s", shape.name, folded, shape.folded, l.listing)
		}
		if _, err := m.Add(l.function); err != nil {
			t.Fatal(err)
		}
	}
	module, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	xs := []uint32{0x40, 0x123, 0xff0, 0x10, 0x8000, 0xfff0}
	var groups []wasmGroup
	for _, shape := range shapes {
		for _, x := range xs {
			groups = append(groups, wasmGroup{
				Calls: []wasmCall{{Func: shape.name, Params: []string{"i32"}, Results: []string{"i64"}, Args: []string{fmt.Sprint(x)}}},
				Reads: []wasmSpan{{At: 0, Len: pages << 16}},
			})
		}
	}
	replies := wasmRun(t, [][]byte{module}, groups)
	for k, shape := range shapes {
		for j, x := range xs {
			reply := replies[k*len(xs)+j]
			if reply.Error != "" {
				t.Errorf("%s(%#x): %s", shape.name, x, reply.Error)
				continue
			}
			want := make([]byte, pages<<16)
			at := shape.address(x)
			binary.LittleEndian.PutUint32(want[at:], 0x11223344)
			got, err := reply.Calls[0].value(0)
			if err != nil || got != 0x11223344 || !bytes.Equal(reply.Reads[0], want) {
				t.Errorf("%s(%#x): got %#x (%v), memory as expected: %v", shape.name, x, got, err, bytes.Equal(reply.Reads[0], want))
			}
		}
	}
}
