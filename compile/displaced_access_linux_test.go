//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// displacedOffsets surround every target's displacement ranges: arm64's
// unscaled ±256 and scaled 4095*size (and 4095*16 for Q), loong64's and
// riscv64's signed 12 bits, ppc64le's signed 16 bits, with unaligned
// offsets for the scaled forms.
var displacedOffsets = []int64{
	0, 1, 2, 3, 4, 7, 8, 12, 15, 16, 24, 48, -1, -4, -8, -15, -16, -17,
	-255, -256, -257, 255, 256, 257, 1020, 2040, 2047, 2048, 2049, -2047, -2048, -2049,
	4094, 4095, 4096, 4097, 8188, 8190, 8192, 16376, 16380, 16384, 32760, 32764, 32767, 32768,
	-32768, -32769, 65520, 65528, 65535, 65536, 100000, -100000,
}

// displacedShapes are the address shapes TestDisplacedAccessDifferential
// builds: adjacent single uses, a constant between the add and its store,
// an add two accesses and an arithmetic use read, a chain of adds, the
// constant first, stack areas without and with run-time alignment, and
// vectors.
var displacedShapes = []string{"adjacent", "between", "shared", "chain", "commuted", "stack", "stack16", "vector"}

// displacedBuffer is the memory the differential reads and writes, its base
// in the middle.
const displacedBuffer = 1 << 18

// displacedArea is the size of the stack area of the stack shapes, within
// the 4096 spill words (of 4 bytes on 386).
var displacedArea = int64(32000 * unsafe.Sizeof(uintptr(0)) / 8)

// displacedProgram builds f(p) for shape and access width bits (128: a
// vector of four 32-bit lanes): for each offset it loads at p+offset (or the
// stack area plus offset), mixes the value into an accumulator, and stores
// part of the accumulator back there; it returns the accumulator.
func displacedProgram(shape string, bits int, ptr uint8) (*ir.SealedProgram, error) {
	p := &ir.Program{}
	add := func(ins ir.Instruction) int {
		p.Instructions = append(p.Instructions, ins)
		return len(p.Instructions) - 1
	}
	c64 := func(v uint64) int { return add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: v}) }
	cp := func(off int64) int {
		v := uint64(off)
		if ptr == 32 {
			v = uint64(uint32(off))
		}
		return add(ir.Instruction{Op: ir.OpConst, Bits: ptr, Imm: v})
	}
	addr := func(a, b int) int { return add(ir.Instruction{Op: ir.OpAdd, Bits: ptr, A: a, B: b}) }
	base := add(ir.Instruction{Op: ir.OpParam, Bits: ptr})
	stack := shape == "stack" || shape == "stack16"
	if stack {
		align := 8
		if shape == "stack16" {
			align = 16
		}
		p.StackAreas = []ir.StackArea{{Bytes: int(displacedArea), Align: align}}
	}
	size := int64(bits / 8)
	load, store := map[int]ir.Opcode{8: ir.OpLoad8, 16: ir.OpLoad16, 32: ir.OpLoad32, 64: ir.OpLoad64}[bits], map[int]ir.Opcode{8: ir.OpStore8, 16: ir.OpStore16, 32: ir.OpStore32, 64: ir.OpStore64}[bits]
	vec := ir.Vec(4, 32)
	widen := func(v int) int {
		if bits == 64 {
			return v
		}
		return add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v})
	}
	narrow := func(v int) int {
		if bits == 64 {
			return v
		}
		return add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: uint8(bits), A: v})
	}
	acc := c64(0x9e3779b97f4a7c15)
	mix := func(v int) {
		r := add(ir.Instruction{Op: ir.OpRotateLeft, Bits: 64, A: acc, Imm: 7})
		acc = add(ir.Instruction{Op: ir.OpXor, Bits: 64, A: r, B: v})
	}
	access := func(at int, k int) {
		if bits == 128 {
			v := add(ir.Instruction{Op: ir.OpVLoad, Type: vec, Bits: 32, A: at})
			mix(add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: add(ir.Instruction{Op: ir.OpVExtract, Type: ir.Scalar(32), Bits: 32, A: v, Imm: uint64(k % 4)})}))
			s := add(ir.Instruction{Op: ir.OpVSplat, Type: vec, Bits: 32, A: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: acc})})
			add(ir.Instruction{Op: ir.OpVStore, Type: vec, Bits: 32, A: at, B: add(ir.Instruction{Op: ir.OpAdd, Type: vec, Bits: 32, A: v, B: s})})
			return
		}
		mix(widen(add(ir.Instruction{Op: load, Bits: uint8(bits), A: at})))
		add(ir.Instruction{Op: store, Bits: uint8(bits), A: at, B: narrow(acc)})
	}
	var area int
	if stack {
		area = add(ir.Instruction{Op: ir.OpStackAddress, Bits: ptr})
	}
	offsets := displacedOffsets
	if stack {
		// The area starts 0 to 24 bytes above the frame's base, by target.
		offsets = nil
		for _, off := range displacedOffsets {
			for _, d := range []int64{0, -8, -16, -24} {
				if off+d >= 0 && off+d+size <= displacedArea {
					offsets = append(offsets, off+d)
				}
			}
		}
	}
	for k, off := range offsets {
		if stack {
			// A fresh address per access, as nyancc derives one; every
			// third one also read as a value.
			sa := add(ir.Instruction{Op: ir.OpStackAddress, Bits: ptr})
			at := addr(sa, cp(off))
			if k%3 == 0 {
				mix(widenPtr(add, add(ir.Instruction{Op: ir.OpSub, Bits: ptr, A: at, B: area}), ptr))
			}
			access(at, k)
			continue
		}
		switch shape {
		case "adjacent":
			mix(widen(add(ir.Instruction{Op: load, Bits: uint8(bits), A: addr(base, cp(off))})))
			add(ir.Instruction{Op: store, Bits: uint8(bits), A: addr(base, cp(off)), B: narrow(acc)})
		case "vector":
			access(addr(base, cp(off)), k)
		case "between":
			// Store(Add(p, off), Const): the constant lies between.
			at := addr(base, cp(off))
			value := add(ir.Instruction{Op: ir.OpConst, Bits: uint8(bits), Imm: uint64(off*3+1) & (1<<bits - 1)})
			add(ir.Instruction{Op: store, Bits: uint8(bits), A: at, B: value})
			mix(widen(add(ir.Instruction{Op: load, Bits: uint8(bits), A: addr(base, cp(off))})))
		case "shared":
			at := addr(base, cp(off))
			access(at, k)
			if k%2 == 0 {
				// The add is also a value.
				mix(widenPtr(add, add(ir.Instruction{Op: ir.OpSub, Bits: ptr, A: at, B: base}), ptr))
			}
			mix(widen(add(ir.Instruction{Op: load, Bits: uint8(bits), A: at})))
		case "chain":
			half := addr(base, cp(off/2))
			access(addr(half, cp(off-off/2)), k)
			mix(widen(add(ir.Instruction{Op: load, Bits: uint8(bits), A: addr(addr(half, cp(1)), cp(off-off/2-1))})))
		case "commuted":
			access(addr(cp(off), base), k)
		}
	}
	p.Result = acc
	return ir.SealOwned(p)
}

// widenPtr zero-extends pointer-width value v to 64 bits.
func widenPtr(add func(ir.Instruction) int, v int, ptr uint8) int {
	if ptr == 64 {
		return v
	}
	return add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: v})
}

// TestDisplacedAccessDifferential runs displacedProgram's shapes at every
// width and tier against irinterp: the result and the buffer's bytes must
// match.
func TestDisplacedAccessDifferential(t *testing.T) {
	requireForeign(t)
	ptr := uint8(unsafe.Sizeof(uintptr(0)) * 8)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, shape := range displacedShapes {
			widths := []int{8, 16, 32, 64}
			if shape == "vector" {
				widths = []int{128}
			}
			for _, bits := range widths {
				name := fmt.Sprintf("tier%d/%s/%d", tier, shape, bits)
				p, err := displacedProgram(shape, bits, ptr)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 17}}
				u, err := compile.Lower(target, p, f)
				if err != nil {
					t.Fatalf("%s: lower: %v", name, err)
				}
				tpl, err := u.Template()
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				code, err := tpl.Bind(nil)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				want, got := displacedMemory(), displacedMemory()
				var pin runtime.Pinner
				pin.Pin(&want[0])
				pin.Pin(&got[0])
				wb, gb := uintptr(unsafe.Pointer(&want[displacedBuffer/2])), uintptr(unsafe.Pointer(&got[displacedBuffer/2]))
				result, err := irinterp.Run(p, []uint64{uint64(wb)}, nil)
				if err != nil {
					t.Fatalf("%s: irinterp: %v", name, err)
				}
				lo, hi, err := code.CallPair(gb)
				code.Close()
				pin.Unpin()
				if err != nil {
					t.Fatalf("%s: call: %v", name, err)
				}
				if !result.Matches(resultWord(lo, hi), 0) {
					t.Errorf("%s: result %#x, irinterp %v", name, resultWord(lo, hi), result)
				}
				if !bytes.Equal(want, got) {
					for i := range want {
						if want[i] != got[i] {
							t.Errorf("%s: byte at offset %d is %#x, irinterp %#x", name, i-displacedBuffer/2, got[i], want[i])
							break
						}
					}
				}
			}
		}
	}
}

// displacedMemory returns the buffer's initial contents.
func displacedMemory() []byte {
	m := make([]byte, displacedBuffer)
	for i := range m {
		m[i] = byte(i*131 + i>>8)
	}
	return m
}
