//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestFoldedNarrowOffsets(t *testing.T) {
	cases := 0
	for _, tc := range []struct {
		width       uint8
		load, store ir.Opcode
	}{{8, ir.OpLoad8, ir.OpStore8}, {16, ir.OpLoad16, ir.OpStore16}, {32, ir.OpLoad32, ir.OpStore32}} {
		for _, offset := range []int64{-(1 << 31) - 1, -(1 << 31), -32769, -32768, -2049, -2048, -257, -256, -1, 0, 1, 255, 256, 257, 2047, 2048, 4095, 4096, 8190, 8192, 16380, 16384, 32767, 32768, (1 << 31) - 1, 1 << 31} {
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				for _, harden := range []bool{false, true} {
					t.Run(fmt.Sprintf("w%d/o%d/t%d/h%t", tc.width, offset, tier, harden), func(t *testing.T) {
						ab := uint8(builder.NativeBits)
						p := &ir.Program{Arity: 2, Result: 7, Instructions: []ir.Instruction{
							{Op: ir.OpParam, Bits: ab}, {Op: ir.OpParam, Bits: 64},
							{Op: ir.OpConst, Bits: ab, Imm: uint64(offset) & (^uint64(0) >> (64 - ab))},
							{Op: ir.OpAdd, Bits: ab, A: 0, B: 2},
							{Op: tc.store, Bits: tc.width, A: 3, B: 1},
							{Op: ir.OpAdd, Bits: ab, A: 0, B: 2},
							{Op: tc.load, Bits: tc.width, A: 5},
							{Op: ir.OpCastUnsigned, Bits: 64, A: 6},
						}}
						cfg := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Harden: harden, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
						code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, cfg)
						if err != nil {
							t.Fatal(err)
						}
						defer code.Close()
						data := bytes.Repeat([]byte{0xa5}, 128)
						var pin runtime.Pinner
						pin.Pin(&data[0])
						defer pin.Unpin()
						const anchor = 64
						for _, v := range []uint64{0, 1, 0x89abcdef, ^uint64(0)} {
							for i := range data {
								data[i] = 0xa5
							}
							want := append([]byte(nil), data...)
							at := int64(anchor)
							for i := 0; i < int(tc.width/8); i++ {
								want[int(at)+i] = byte(v >> uint(8*i))
							}
							lo, hi, err := code.CallPair(execution.Words(uintptr(unsafe.Pointer(&data[anchor]))-uintptr(offset), v)...)
							mask := uint64(1)<<tc.width - 1
							if err != nil || execution.Wide(lo, hi) != v&mask || !bytes.Equal(data, want) {
								t.Fatalf("value %#x: got %#x want %#x: %v", v, execution.Wide(lo, hi), v&mask, err)
							}
							cases++
						}
					})
				}
			}
		}
	}
	t.Logf("checked %d executed cases", cases)
}

func TestFoldedNarrowIndexed(t *testing.T) {
	count := 0
	for _, tc := range []struct {
		width       uint8
		load, store ir.Opcode
	}{{8, ir.OpLoad8, ir.OpStore8}, {16, ir.OpLoad16, ir.OpStore16}, {32, ir.OpLoad32, ir.OpStore32}} {
		scales := []uint64{1}
		if tc.width > 8 {
			scales = append(scales, uint64(tc.width/8))
		}
		for _, scale := range scales {
			for _, disp := range []uint64{0, 1, 8, 32768, ^uint64(0)} {
				for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
					for _, harden := range []bool{false, true} {
						t.Run(fmt.Sprintf("w%d/s%d/d%d/t%d/h%t", tc.width, scale, int64(disp), tier, harden), func(t *testing.T) {
							native := uint8(builder.NativeBits)
							disp := disp & (^uint64(0) >> (64 - native))
							p := &ir.Program{Arity: 3, Result: 11, Instructions: []ir.Instruction{
								{Op: ir.OpParam, Bits: native}, {Op: ir.OpParam, Bits: 32}, {Op: ir.OpParam, Bits: 64},
								{Op: ir.OpCastUnsigned, Bits: native, A: 1},
								{Op: ir.OpAddScaled, Bits: native, A: 0, B: 3, Imm: scale},
								{Op: ir.OpConst, Bits: native, Imm: disp},
								{Op: ir.OpAdd, Bits: native, A: 4, B: 5},
								{Op: tc.store, Bits: tc.width, A: 6, B: 2, Aligned: tc.width != 8},
								{Op: ir.OpAddScaled, Bits: native, A: 0, B: 3, Imm: scale},
								{Op: ir.OpAdd, Bits: native, A: 8, B: 5},
								{Op: tc.load, Bits: tc.width, A: 9, Aligned: tc.width != 8},
								{Op: ir.OpCastUnsigned, Bits: 64, A: 10},
							}}
							cfg := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Harden: harden, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
							code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, cfg)
							if err != nil {
								t.Fatal(err)
							}
							defer code.Close()
							backing := make([]uint64, 16)
							data := unsafe.Slice((*byte)(unsafe.Pointer(&backing[0])), len(backing)*8)
							var pin runtime.Pinner
							pin.Pin(&backing[0])
							defer pin.Unpin()
							addr := uintptr(unsafe.Pointer(&backing[4]))
							for _, idx := range []uint32{0x7fffffff, 0x80000000, 0xffffffff} {
								for _, v := range []uint64{0x89abcdef, ^uint64(0)} {
									for i := range data {
										data[i] = 0xa5
									}
									want := append([]byte(nil), data...)
									for i := 0; i < int(tc.width/8); i++ {
										want[32+i] = byte(v >> uint(i*8))
									}
									base := addr - uintptr(uint64(idx)*scale) - uintptr(disp)
									lo, hi, err := code.CallPair(execution.Words(base, idx, v)...)
									mask := uint64(1)<<tc.width - 1
									if err != nil || execution.Wide(lo, hi) != v&mask || !bytes.Equal(data, want) {
										t.Fatalf("index %#x value %#x got %#x: %v", idx, v, execution.Wide(lo, hi), err)
									}
									count++
								}
							}
						})
					}
				}
			}
		}
	}
	t.Logf("checked %d indexed cases", count)
}

// A narrowed use of a folded load must not inherit a stronger zero-extension
// fact than the access actually guarantees.
func TestFoldedNarrowLoadCast(t *testing.T) {
	cases := []struct {
		width, narrowed uint8
		load            ir.Opcode
		value, want     uint64
	}{
		{16, 8, ir.OpLoad16, 0x80f3, 0xf3},
		{32, 16, ir.OpLoad32, 0x8000b4f3, 0xb4f3},
	}
	count := 0
	for _, tc := range cases {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			t.Run(fmt.Sprintf("width%d/to%d/tier%d", tc.width, tc.narrowed, tier), func(t *testing.T) {
				native := uint8(builder.NativeBits)
				p := &ir.Program{Arity: 1, Result: 5, Instructions: []ir.Instruction{
					{Op: ir.OpParam, Bits: native},
					{Op: ir.OpConst, Bits: native, Imm: 4},
					{Op: ir.OpAdd, Bits: native, A: 0, B: 1},
					{Op: tc.load, Bits: tc.width, A: 2, Aligned: true},
					{Op: ir.OpCastUnsigned, Bits: tc.narrowed, A: 3},
					{Op: ir.OpCastUnsigned, Bits: 64, A: 4},
				}}
				cfg := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 8192}}
				code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer code.Close()
				backing := []uint64{tc.value << 32, 0}
				var pin runtime.Pinner
				pin.Pin(&backing[0])
				defer pin.Unpin()
				lo, hi, err := code.CallPair(execution.Words(uintptr(unsafe.Pointer(&backing[0])))...)
				if got := execution.Wide(lo, hi); err != nil || got != tc.want {
					t.Fatalf("load %#x narrowed to %d: got %#x, want %#x: %v", tc.value, tc.narrowed, got, tc.want, err)
				}
				count++
			})
		}
	}
	t.Logf("checked %d cases", count)
}
