package wasm

import (
	"encoding/hex"
	"strings"
	"testing"
)

// TestOpcodeSample checks a sample of opcodes against a list made by hand
// from the specification's binary format (sections 5.4 and, for relaxed
// SIMD and tail calls, the Wasm 3.0 draft): the constant, its text name and
// its encoding.
func TestOpcodeSample(t *testing.T) {
	for _, c := range []struct {
		op    Opcode
		name  string
		bytes string
	}{
		{Unreachable, "unreachable", "00"},
		{Nop, "nop", "01"},
		{Else, "else", "05"},
		{End, "end", "0b"},
		{BrTable, "br_table", "0e"},
		{Return, "return", "0f"},
		{CallIndirect, "call_indirect", "11"},
		{ReturnCall, "return_call", "12"},
		{ReturnCallIndirect, "return_call_indirect", "13"},
		{Drop, "drop", "1a"},
		{SelectTyped, "select", "1c"},
		{GlobalSet, "global.set", "24"},
		{TableSet, "table.set", "26"},
		{I32Load, "i32.load", "28"},
		{I64Load32U, "i64.load32_u", "35"},
		{I64Store32, "i64.store32", "3e"},
		{MemoryGrow, "memory.grow", "40"},
		{F64Const, "f64.const", "44"},
		{I64GeU, "i64.ge_u", "5a"},
		{F64Ge, "f64.ge", "66"},
		{I32Rotr, "i32.rotr", "78"},
		{I64Popcnt, "i64.popcnt", "7b"},
		{F32Copysign, "f32.copysign", "98"},
		{F64Copysign, "f64.copysign", "a6"},
		{I32WrapI64, "i32.wrap_i64", "a7"},
		{F32DemoteF64, "f32.demote_f64", "b6"},
		{F64PromoteF32, "f64.promote_f32", "bb"},
		{F64ReinterpretI64, "f64.reinterpret_i64", "bf"},
		{I64Extend32S, "i64.extend32_s", "c4"},
		{RefNull, "ref.null", "d0"},
		{RefFunc, "ref.func", "d2"},
		{I32TruncSatF32S, "i32.trunc_sat_f32_s", "fc00"},
		{I64TruncSatF64U, "i64.trunc_sat_f64_u", "fc07"},
		{MemoryInit, "memory.init", "fc08"},
		{MemoryCopy, "memory.copy", "fc0a"},
		{MemoryFill, "memory.fill", "fc0b"},
		{TableFill, "table.fill", "fc11"},
		{V128Load, "v128.load", "fd00"},
		{V128Load8x8S, "v128.load8x8_s", "fd01"},
		{V128Store, "v128.store", "fd0b"},
		{V128Const, "v128.const", "fd0c"},
		{I8x16Shuffle, "i8x16.shuffle", "fd0d"},
		{I8x16Swizzle, "i8x16.swizzle", "fd0e"},
		{F64x2ReplaceLane, "f64x2.replace_lane", "fd22"},
		{F64x2Ge, "f64x2.ge", "fd4c"},
		{V128Bitselect, "v128.bitselect", "fd52"},
		{V128AnyTrue, "v128.any_true", "fd53"},
		{V128Load8Lane, "v128.load8_lane", "fd54"},
		{V128Store64Lane, "v128.store64_lane", "fd5b"},
		{V128Load64Zero, "v128.load64_zero", "fd5d"},
		{F32x4DemoteF64x2Zero, "f32x4.demote_f64x2_zero", "fd5e"},
		{I8x16Popcnt, "i8x16.popcnt", "fd62"},
		{F32x4Nearest, "f32x4.nearest", "fd6a"},
		{I8x16AvgrU, "i8x16.avgr_u", "fd7b"},
		{I32x4ExtaddPairwiseI16x8U, "i32x4.extadd_pairwise_i16x8_u", "fd7f"},
		{I16x8Abs, "i16x8.abs", "fd8001"},
		{I16x8Q15mulrSatS, "i16x8.q15mulr_sat_s", "fd8201"},
		{F64x2Nearest, "f64x2.nearest", "fd9401"},
		{I16x8AvgrU, "i16x8.avgr_u", "fd9b01"},
		{I32x4DotI16x8S, "i32x4.dot_i16x8_s", "fdba01"},
		{I64x2Mul, "i64x2.mul", "fdd501"},
		{I64x2ExtmulHighI32x4U, "i64x2.extmul_high_i32x4_u", "fddf01"},
		{F32x4Pmax, "f32x4.pmax", "fdeb01"},
		{I32x4TruncSatF64x2UZero, "i32x4.trunc_sat_f64x2_u_zero", "fdfd01"},
		{F64x2ConvertLowI32x4U, "f64x2.convert_low_i32x4_u", "fdff01"},
		{I8x16RelaxedSwizzle, "i8x16.relaxed_swizzle", "fd8002"},
		{F32x4RelaxedMadd, "f32x4.relaxed_madd", "fd8502"},
		{I64x2RelaxedLaneselect, "i64x2.relaxed_laneselect", "fd8c02"},
		{F64x2RelaxedMax, "f64x2.relaxed_max", "fd9002"},
		{I32x4RelaxedDotI8x16I7x16AddS, "i32x4.relaxed_dot_i8x16_i7x16_add_s", "fd9302"},
	} {
		info := lookup(c.op)
		if info == nil || info.name != c.name {
			t.Errorf("%#x: %v, want %s", uint32(c.op), info, c.name)
			continue
		}
		if got := hex.EncodeToString(appendOpcode(nil, c.op)); got != c.bytes {
			t.Errorf("%s encodes as %s, want %s", c.name, got, c.bytes)
		}
	}
}

// TestOpcodeTable checks the table's shape: one entry per value, names
// unique but for the two selects, and immediate kinds that agree with the
// natural alignments and lane counts.
func TestOpcodeTable(t *testing.T) {
	seen := map[Opcode]bool{}
	names := map[string]int{}
	for i := range opcodeTable {
		info := &opcodeTable[i]
		if seen[info.op] {
			t.Errorf("%s: %#x twice", info.name, uint32(info.op))
		}
		seen[info.op] = true
		names[goName(info)]++
		if lookup(info.op) != info {
			t.Errorf("%s: lookup fails", info.name)
		}
		prefix := info.op >> 24
		if prefix != 0 && prefix != 0xfc && prefix != 0xfd || prefix == 0 && info.op > 0xff {
			t.Errorf("%s: value %#x", info.name, uint32(info.op))
		}
		memory := info.kind == immMemory || info.kind == immMemoryLane
		lanes := info.kind == immLane || info.kind == immMemoryLane
		if !memory && info.natural != 0 || memory && info.natural > 4 || lanes != (info.lanes != 0) {
			t.Errorf("%s: kind %d, natural %d, lanes %d", info.name, info.kind, info.natural, info.lanes)
		}
	}
	for name, n := range names {
		if n != 1 {
			t.Errorf("%s names %d instructions", name, n)
		}
	}
	// About 200 for 2.0 without SIMD, 236 for SIMD128, 20 relaxed SIMD and
	// two tail calls.
	if n := len(opcodeTable); n != 459 {
		t.Errorf("%d instructions", n)
	}
	for _, op := range []Opcode{0x06, 0x14, 0x1f, 0xc5, 0xfb_000000, 0xfc_000012, 0xfd_00009a, 0xfd_000114, 0xfe_000000} {
		if lookup(op) != nil {
			t.Errorf("%#x is no instruction, but is in the table", uint32(op))
		}
	}
}

// nyanheftSigs is the decoder's table of instructions with a fixed type,
// copied from nyanheft's wasm/ops.go (buildSigs): the opcode ranges, their
// natural alignments and lane counts. The decoder handles the others
// (nyanheftSpecial) by hand, and does not decode relaxed SIMD.
type nyanheftSig struct {
	natural    int // -1: no memory access
	lanes      int
	in, result string
}

func nyanheftSigs() (one, fc, fd map[int]nyanheftSig) {
	one, fc, fd = map[int]nyanheftSig{}, map[int]nyanheftSig{}, map[int]nyanheftSig{}
	def := func(t map[int]nyanheftSig, from, to int, out string, in ...string) {
		for op := from; op <= to; op++ {
			t[op] = nyanheftSig{natural: -1, in: strings.Join(in, ","), result: out}
		}
	}
	mem := func(t map[int]nyanheftSig, op, natural int, out string, in ...string) {
		def(t, op, op, out, in...)
		s := t[op]
		s.natural = natural
		t[op] = s
	}
	def(one, 0x45, 0x45, "i32", "i32")
	def(one, 0x46, 0x4f, "i32", "i32", "i32")
	def(one, 0x50, 0x50, "i32", "i64")
	def(one, 0x51, 0x5a, "i32", "i64", "i64")
	def(one, 0x5b, 0x60, "i32", "f32", "f32")
	def(one, 0x61, 0x66, "i32", "f64", "f64")
	def(one, 0x67, 0x69, "i32", "i32")
	def(one, 0x6a, 0x78, "i32", "i32", "i32")
	def(one, 0x79, 0x7b, "i64", "i64")
	def(one, 0x7c, 0x8a, "i64", "i64", "i64")
	def(one, 0x8b, 0x91, "f32", "f32")
	def(one, 0x92, 0x98, "f32", "f32", "f32")
	def(one, 0x99, 0x9f, "f64", "f64")
	def(one, 0xa0, 0xa6, "f64", "f64", "f64")
	def(one, 0xa7, 0xa7, "i32", "i64")
	def(one, 0xa8, 0xa9, "i32", "f32")
	def(one, 0xaa, 0xab, "i32", "f64")
	def(one, 0xac, 0xad, "i64", "i32")
	def(one, 0xae, 0xaf, "i64", "f32")
	def(one, 0xb0, 0xb1, "i64", "f64")
	def(one, 0xb2, 0xb3, "f32", "i32")
	def(one, 0xb4, 0xb5, "f32", "i64")
	def(one, 0xb6, 0xb6, "f32", "f64")
	def(one, 0xb7, 0xb8, "f64", "i32")
	def(one, 0xb9, 0xba, "f64", "i64")
	def(one, 0xbb, 0xbb, "f64", "f32")
	def(one, 0xbc, 0xbc, "i32", "f32")
	def(one, 0xbd, 0xbd, "i64", "f64")
	def(one, 0xbe, 0xbe, "f32", "i32")
	def(one, 0xbf, 0xbf, "f64", "i64")
	def(one, 0xc0, 0xc1, "i32", "i32")
	def(one, 0xc2, 0xc4, "i64", "i64")
	for _, l := range []struct {
		op, natural int
		t           string
	}{
		{0x28, 2, "i32"}, {0x29, 3, "i64"}, {0x2a, 2, "f32"}, {0x2b, 3, "f64"}, {0x2c, 0, "i32"}, {0x2d, 0, "i32"},
		{0x2e, 1, "i32"}, {0x2f, 1, "i32"}, {0x30, 0, "i64"}, {0x31, 0, "i64"}, {0x32, 1, "i64"}, {0x33, 1, "i64"},
		{0x34, 2, "i64"}, {0x35, 2, "i64"},
	} {
		mem(one, l.op, l.natural, l.t, "i32")
	}
	for _, s := range []struct {
		op, natural int
		t           string
	}{
		{0x36, 2, "i32"}, {0x37, 3, "i64"}, {0x38, 2, "f32"}, {0x39, 3, "f64"}, {0x3a, 0, "i32"}, {0x3b, 1, "i32"},
		{0x3c, 0, "i64"}, {0x3d, 1, "i64"}, {0x3e, 2, "i64"},
	} {
		mem(one, s.op, s.natural, "", "i32", s.t)
	}
	def(fc, 0, 1, "i32", "f32")
	def(fc, 2, 3, "i32", "f64")
	def(fc, 4, 5, "i64", "f32")
	def(fc, 6, 7, "i64", "f64")
	for _, l := range [][2]int{{0, 4}, {1, 3}, {2, 3}, {3, 3}, {4, 3}, {5, 3}, {6, 3}, {7, 0}, {8, 1}, {9, 2}, {10, 3}, {92, 2}, {93, 3}} {
		mem(fd, l[0], l[1], "v128", "i32")
	}
	mem(fd, 11, 4, "", "i32", "v128")
	for i, lanes := range []int{16, 8, 4, 2} {
		mem(fd, 84+i, i, "v128", "i32", "v128")
		s := fd[84+i]
		s.lanes = lanes
		fd[84+i] = s
		mem(fd, 88+i, i, "", "i32", "v128")
		s = fd[88+i]
		s.lanes = lanes
		fd[88+i] = s
	}
	def(fd, 15, 17, "v128", "i32")
	def(fd, 18, 18, "v128", "i64")
	def(fd, 19, 19, "v128", "f32")
	def(fd, 20, 20, "v128", "f64")
	for _, l := range []struct {
		from, to, lanes int
		t               string
	}{
		{21, 22, 16, "i32"}, {24, 25, 8, "i32"}, {27, 27, 4, "i32"}, {29, 29, 2, "i64"}, {31, 31, 4, "f32"}, {33, 33, 2, "f64"},
	} {
		def(fd, l.from, l.to, l.t, "v128")
		def(fd, l.to+1, l.to+1, "v128", "v128", l.t)
		for op := l.from; op <= l.to+1; op++ {
			s := fd[op]
			s.lanes = l.lanes
			fd[op] = s
		}
	}
	for _, r := range [][2]int{
		{14, 14}, {35, 76}, {78, 81}, {101, 102}, {110, 115}, {118, 121}, {123, 123}, {130, 130}, {133, 134},
		{142, 147}, {149, 153}, {155, 159}, {174, 174}, {177, 177}, {181, 186}, {188, 191}, {206, 206},
		{209, 209}, {213, 223}, {228, 235}, {240, 247},
	} {
		def(fd, r[0], r[1], "v128", "v128", "v128")
	}
	for _, r := range [][2]int{
		{77, 77}, {94, 98}, {103, 106}, {116, 117}, {122, 122}, {124, 129}, {135, 138}, {148, 148}, {160, 161},
		{167, 170}, {192, 193}, {199, 202}, {224, 225}, {227, 227}, {236, 237}, {239, 239}, {248, 255},
	} {
		def(fd, r[0], r[1], "v128", "v128")
	}
	def(fd, 82, 82, "v128", "v128", "v128", "v128")
	for _, op := range []int{83, 99, 100, 131, 132, 163, 164, 195, 196} {
		def(fd, op, op, "i32", "v128")
	}
	for _, r := range [][2]int{{107, 109}, {139, 141}, {171, 173}, {203, 205}} {
		def(fd, r[0], r[1], "v128", "v128", "i32")
	}
	return one, fc, fd
}

// nyanheftSpecial lists the instructions nyanheft's decoder (OpReader.Next)
// decodes by hand, by prefix.
var nyanheftSpecial = map[Opcode][]int{
	0: {0x00, 0x01, 0x05, 0x0b, 0x0f, 0x1a, 0x1b, 0xd1, 0x02, 0x03, 0x04, 0x0c, 0x0d, 0x10, 0x12, 0x20, 0x21, 0x22,
		0x23, 0x24, 0x25, 0x26, 0xd2, 0x0e, 0x11, 0x13, 0x1c, 0x3f, 0x40, 0x41, 0x42, 0x43, 0x44, 0xd0},
	0xfc: {8, 9, 10, 11, 12, 13, 14, 15, 16, 17},
	0xfd: {0x0c, 0x0d},
}

// TestOpcodesAgainstDecoder checks the whole set against nyanheft's
// decoder: the same instructions, but for relaxed SIMD, which it does not
// decode, and the same natural alignments and lane counts.
func TestOpcodesAgainstDecoder(t *testing.T) {
	one, fc, fd := nyanheftSigs()
	decoder := map[Opcode]nyanheftSig{}
	for prefix, table := range map[Opcode]map[int]nyanheftSig{0: one, 0xfc: fc, 0xfd: fd} {
		for sub, s := range table {
			decoder[prefix<<24|Opcode(sub)] = s
		}
		for _, sub := range nyanheftSpecial[prefix] {
			decoder[prefix<<24|Opcode(sub)] = nyanheftSig{natural: -1}
		}
	}
	for i := range opcodeTable {
		info := &opcodeTable[i]
		s, ok := decoder[info.op]
		if info.op>>24 == 0xfd && info.op&0xffffff >= 0x100 {
			if ok {
				t.Errorf("%s: the decoder has relaxed SIMD", info.name)
			}
			continue
		}
		if !ok {
			t.Errorf("%s (%#x) is not in the decoder", info.name, uint32(info.op))
			continue
		}
		delete(decoder, info.op)
		memory := info.kind == immMemory || info.kind == immMemoryLane
		if memory != (s.natural >= 0) || memory && int(info.natural) != s.natural || int(info.lanes) != s.lanes && s.lanes != 0 {
			t.Errorf("%s: natural %d, lanes %d; the decoder has %d, %d", info.name, info.natural, info.lanes, s.natural, s.lanes)
		}
	}
	for op := range decoder {
		t.Errorf("%#x is in the decoder but not in the table", uint32(op))
	}
}
