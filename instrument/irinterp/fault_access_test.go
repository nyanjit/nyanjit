package irinterp_test

import (
	"encoding/binary"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// TestFaultAccess runs a guarded load and a guarded store with and without
// Options.Fault: a fault skips the access, takes the fault edge and gives
// OpFaultAddress the address Fault returned.
func TestFaultAccess(t *testing.T) {
	native := abi.Word{Kind: abi.WordUnsigned, Bits: ir.NativeWidth}
	word := abi.Word{Kind: abi.WordUnsigned, Bits: 64}
	build := func(store bool) *ir.SealedProgram {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		address, x := pb.Param(entry, native), pb.Param(entry, word)
		next, handler := pb.NewBlock(), pb.NewBlock()
		y := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, A: x, B: x, Bits: 64})
		if store {
			pb.Append(entry, ir.Instruction{Op: ir.OpStore64, A: address, B: y})
			pb.Access(entry, next, nil, handler, nil)
			pb.Return(next, pb.Append(next, ir.Instruction{Op: ir.OpLoad64, A: address, Bits: 64}))
		} else {
			v := pb.Append(entry, ir.Instruction{Op: ir.OpLoad64, A: address, Bits: 64})
			pb.Access(entry, next, nil, handler, nil)
			pb.Return(next, pb.Append(next, ir.Instruction{Op: ir.OpAdd, A: v, B: y, Bits: 64}))
		}
		fault := pb.Append(handler, ir.Instruction{Op: ir.OpFaultAddress, Bits: ir.NativeWidth})
		wide := pb.Append(handler, ir.Instruction{Op: ir.OpCastUnsigned, A: fault, Bits: 64})
		pb.Return(handler, pb.Append(handler, ir.Instruction{Op: ir.OpAdd, A: wide, B: y, Bits: 64}))
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// On the heap, which does not move: the program sees only its address.
	buf := make([]byte, 16)
	faultAccessBuf = buf
	binary.LittleEndian.PutUint64(buf, 1000)
	address := uint64(uintptr(unsafe.Pointer(&buf[0])))
	for _, store := range []bool{false, true} {
		p := build(store)
		binary.LittleEndian.PutUint64(buf, 1000)
		r, err := irinterp.Run(p, []uint64{address, 3}, nil)
		want := uint64(1006)
		if store {
			want = 6
		}
		if err != nil || r.Lo != want {
			t.Errorf("store %v without Fault: %v, %v; want %d", store, r, err, want)
		}
		var asked []uint64
		fault := func(a uint64, bytes int, write bool) (uint64, bool) {
			asked = append(asked, a, uint64(bytes))
			if write != store || bytes != 8 {
				t.Errorf("store %v: Fault(%#x, %d, %v)", store, a, bytes, write)
			}
			return 0x5000, true
		}
		binary.LittleEndian.PutUint64(buf, 1000)
		r, err = irinterp.Run(p, []uint64{address, 3}, &irinterp.Options{Fault: fault})
		if err != nil || r.Lo != 0x5006 || len(asked) != 2 || asked[0] != address {
			t.Errorf("store %v faulting: %v, %v, asked %v", store, r, err, asked)
		}
		if got := binary.LittleEndian.Uint64(buf); got != 1000 {
			t.Errorf("store %v: the faulting access wrote %d", store, got)
		}
		none := func(uint64, int, bool) (uint64, bool) { return 0, false }
		r, err = irinterp.Run(p, []uint64{address, 3}, &irinterp.Options{Fault: none})
		if err != nil || r.Lo != want {
			t.Errorf("store %v not faulting: %v, %v; want %d", store, r, err, want)
		}
	}
}

// faultAccessBuf and faultAtomicBuf keep TestFaultAccess's and
// TestFaultAccessAtomic's memory on the heap.
var faultAccessBuf, faultAtomicBuf []byte

// TestFaultAccessAtomic runs a guarded 32-bit atomic add and a guarded
// atomic load: Fault sees four bytes, a write for the add, and a faulting
// add leaves memory unchanged.
func TestFaultAccessAtomic(t *testing.T) {
	native := abi.Word{Kind: abi.WordUnsigned, Bits: ir.NativeWidth}
	word := abi.Word{Kind: abi.WordUnsigned, Bits: 64}
	build := func(op ir.Opcode) *ir.SealedProgram {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		address, x := pb.Param(entry, native), pb.Param(entry, word)
		next, handler := pb.NewBlock(), pb.NewBlock()
		n := pb.Append(entry, ir.Instruction{Op: ir.OpCastUnsigned, A: x, Bits: 32})
		ins := ir.Instruction{Op: op, A: address, Bits: 32}
		if op == ir.OpAtomicAdd {
			ins.B = n
		}
		v := pb.Append(entry, ins)
		pb.Access(entry, next, nil, handler, nil)
		pb.Return(next, pb.Append(next, ir.Instruction{Op: ir.OpCastUnsigned, A: v, Bits: 64}))
		pb.Return(handler, pb.Append(handler, ir.Instruction{Op: ir.OpAdd, A: x, B: x, Bits: 64}))
		p, err := pb.Seal()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// On the heap, which does not move: the program sees only its address.
	buf := make([]byte, 8)
	faultAtomicBuf = buf
	address := uint64(uintptr(unsafe.Pointer(&buf[0])))
	for _, op := range []ir.Opcode{ir.OpAtomicAdd, ir.OpAtomicLoad} {
		p := build(op)
		binary.LittleEndian.PutUint32(buf, 1000)
		r, err := irinterp.Run(p, []uint64{address, 3}, nil)
		want := uint32(1000)
		if op == ir.OpAtomicAdd {
			want = 1003
		}
		if err != nil || r.Lo != 1000 || binary.LittleEndian.Uint32(buf) != want {
			t.Errorf("%v without Fault: %v, %v, memory %d", op, r, err, binary.LittleEndian.Uint32(buf))
		}
		binary.LittleEndian.PutUint32(buf, 1000)
		fault := func(a uint64, bytes int, write bool) (uint64, bool) {
			if a != address || bytes != 4 || write != (op != ir.OpAtomicLoad) {
				t.Errorf("%v: Fault(%#x, %d, %v)", op, a, bytes, write)
			}
			return a, true
		}
		r, err = irinterp.Run(p, []uint64{address, 3}, &irinterp.Options{Fault: fault})
		if err != nil || r.Lo != 6 || binary.LittleEndian.Uint32(buf) != 1000 {
			t.Errorf("%v faulting: %v, %v, memory %d", op, r, err, binary.LittleEndian.Uint32(buf))
		}
	}
}
