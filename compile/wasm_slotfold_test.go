package compile_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmAreaProgram builds a random program of stack areas: two 64-bit
// parameters after the buffer's address, one to three areas of 4-byte or
// wider alignment, and stores and loads of 8, 32 and 64 bits at constant
// offsets within them, some through an address shared by several accesses;
// the result sums the loads.
func wasmAreaProgram(t *testing.T, r *rand.Rand) *ir.SealedProgram {
	native := ir.Native()
	raw := &wasmRaw{}
	for range 1 + r.IntN(3) {
		raw.p.StackAreas = append(raw.p.StackAreas, ir.StackArea{Bytes: 8 * (1 + r.IntN(6)), Align: []int{1, 4, 4, 4, 8, 16}[r.IntN(6)]})
	}
	raw.add(ir.Instruction{Op: ir.OpParam, Type: native, Bits: ir.NativeWidth})
	values := []int{raw.add(ir.Instruction{Op: ir.OpParam, Bits: 64}), raw.add(ir.Instruction{Op: ir.OpParam, Bits: 64})}
	shared := map[int]int{}
	address := func(area int, offset uint64) int {
		base, ok := shared[area]
		if !ok || r.IntN(2) == 0 {
			base = raw.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: uint64(area)})
			shared[area] = base
		}
		if offset == 0 {
			return base
		}
		return raw.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: base, B: raw.native(offset)})
	}
	sum := values[0]
	for range 4 + r.IntN(12) {
		area := r.IntN(len(raw.p.StackAreas))
		bytes := []uint64{1, 4, 8}[r.IntN(3)]
		offset := bytes * uint64(r.IntN(raw.p.StackAreas[area].Bytes/int(bytes)))
		at := address(area, offset)
		value := values[r.IntN(len(values))]
		switch bytes {
		case 1:
			if r.IntN(2) == 0 {
				raw.add(ir.Instruction{Op: ir.OpStore8, Bits: 8, A: at, B: raw.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 8, A: value})})
				continue
			}
			value = raw.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: raw.add(ir.Instruction{Op: ir.OpLoad8, Bits: 8, A: at})})
		case 4:
			if r.IntN(2) == 0 {
				raw.add(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: at, B: raw.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: value})})
				continue
			}
			value = raw.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: raw.add(ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: at})})
		default:
			if r.IntN(2) == 0 {
				raw.add(ir.Instruction{Op: ir.OpStore64, A: at, B: value})
				continue
			}
			value = raw.add(ir.Instruction{Op: ir.OpLoad64, A: at})
		}
		sum = raw.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: raw.add(ir.Instruction{Op: ir.OpMul, Bits: 64, A: sum, B: raw.add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 31})}), B: value})
		values = append(values, value)
	}
	raw.p.Result = sum
	return raw.seal(t)
}

// TestWasmSlotFolds checks that an access to a stack slot, at its address
// or at a constant offset within the frame, reads the frame's base with the
// offset in memarg.offset, against irinterp over random area programs; that
// a negative constant folds while the address stays within the frame and
// is not folded below the frame's base, since Wasm would add it without
// wrapping and trap; and how much the folds save.
func TestWasmSlotFolds(t *testing.T) {
	r := rand.New(rand.NewPCG(21, 22))
	var cases []wasmDiffCase
	for k := range 300 {
		cases = append(cases, wasmDiffCase{name: fmt.Sprintf("areas%d", k), program: wasmAreaProgram(t, r), calls: wasmArgs(2, wasmXs...), memory: true})
	}
	native := ir.Native()
	{
		// Two areas of 4-byte slots, one after the other: area 1's
		// address minus 4 is area 0's last word, within the frame, which
		// the access reads at the frame's base plus 4. Minus 12 is the
		// word below the frame, which i32.add reaches and memarg.offset
		// would not: it stays an add.
		raw := &wasmRaw{}
		raw.p.StackAreas = []ir.StackArea{{Bytes: 8, Align: 4}, {Bytes: 8, Align: 4}}
		raw.add(ir.Instruction{Op: ir.OpParam, Type: native, Bits: ir.NativeWidth})
		x := raw.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
		a := raw.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: 0})
		b := raw.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: 1})
		raw.add(ir.Instruction{Op: ir.OpStore32, Bits: 32, A: raw.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: a, B: raw.native(4)}), B: raw.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 32, A: x})})
		within := raw.add(ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: raw.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: b, B: raw.native(0xfffffffc)})})
		below := raw.add(ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: raw.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: b, B: raw.native(0xfffffff4)})})
		// The word below the frame is the caller's: only that it reads.
		ignored := raw.add(ir.Instruction{Op: ir.OpAnd, Bits: 32, A: below, B: raw.add(ir.Instruction{Op: ir.OpConst, Bits: 32})})
		raw.p.Result = raw.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: raw.add(ir.Instruction{Op: ir.OpOr, Bits: 32, A: within, B: ignored})})
		p := raw.seal(t)
		module, lowered := wasmModuleReserved(t, wasmTarget(t, compile.TierOptimized), wasmFunc{"below", p})
		l := lowered["below"]
		if !strings.Contains(l.listing, "i32.const -12\n") || strings.Contains(l.listing, "i32.const -4\n") || strings.Contains(l.listing, "offset=42949") {
			t.Errorf("below: want area 1 - 4 folded and area 1 - 12 added:\n%s", l.listing)
		}
		replies := wasmRun(t, [][]byte{module}, []wasmGroup{{Calls: []wasmCall{wasmCallOf("below", l.function.Signature, 0, 0x123456789)}}})
		if replies[0].Error != "" {
			t.Errorf("below: %s\n%s", replies[0].Error, l.listing)
		} else if got, err := replies[0].Calls[0].value(0); err != nil || got != 0x23456789 {
			t.Errorf("below: got %#x (%v), want 0x23456789\n%s", got, err, l.listing)
		}
	}
	lowered := wasmDiff(t, wasmDiffConfig{}, cases)
	folded, total := 0, 0
	for _, c := range cases {
		listing := lowered[c.name].listing
		total += strings.Count(listing, ".load") + strings.Count(listing, ".store")
		folded += strings.Count(listing, " offset=")
	}
	if folded == 0 {
		t.Fatalf("no access folded its slot's offset")
	}
	target := wasmTarget(t, compile.TierOptimized)
	size := func() (bytes int) {
		for _, c := range cases {
			l, err := wasmLower(target, wasmFuncOptions(), wasmFunc{c.name, c.program})
			if err != nil {
				t.Fatal(err)
			}
			bytes += len(l.function.Code)
		}
		return bytes
	}
	with := size()
	compile.SetWasmSlotFolds(false)
	without := size()
	compile.SetWasmSlotFolds(true)
	t.Logf("%d area programs: %d of %d accesses with an offset; %d body bytes without the slot folds, %d with (%.1f%% smaller)",
		len(cases), folded, total, without, with, 100*float64(without-with)/float64(without))
	if with >= without {
		t.Errorf("the slot folds did not shrink the bodies: %d bytes, %d without", with, without)
	}
}
