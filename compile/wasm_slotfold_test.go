package compile_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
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

// wasmAlignedAreas builds aligned(x) over areas of 5 bytes at 1, 24 at 16,
// 16 at 8 and 32 at 64: it stores x + k at offset 8 of area k (1 to 3) and
// loads it back, and with peek, sums peek(area k), which reads the word at
// offset 8 through the area's address, and puts the areas' misaligned low
// bits at bit 40. Its result is 6x + 12, or 3x + 6 without peek.
func wasmAlignedAreas(t *testing.T, peek bool) *ir.SealedProgram {
	native := ir.Native()
	r := &wasmRaw{}
	r.p.StackAreas = []ir.StackArea{{Bytes: 5, Align: 1}, {Bytes: 24, Align: 16}, {Bytes: 16, Align: 8}, {Bytes: 32, Align: 64}}
	x := r.add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	sum := r.add(ir.Instruction{Op: ir.OpConst, Bits: 64})
	low := r.add(ir.Instruction{Op: ir.OpConst, Type: native, Bits: ir.NativeWidth})
	var areas []int
	for k := 1; k <= 3; k++ {
		a := r.add(ir.Instruction{Op: ir.OpStackAddress, Type: native, Bits: ir.NativeWidth, Imm: uint64(k)})
		areas = append(areas, a)
		at := r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: a, B: r.native(8)})
		r.add(ir.Instruction{Op: ir.OpStore64, A: at, B: r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: x, B: r.add(ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(k)})})})
	}
	for k, a := range areas {
		at := r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: a, B: r.native(8)})
		sum = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: r.add(ir.Instruction{Op: ir.OpLoad64, A: at})})
		if !peek {
			continue
		}
		target := r.add(ir.Instruction{Op: ir.OpConst, Type: native, Bits: ir.NativeWidth, Symbol: "peek"})
		sum = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: r.add(ir.Instruction{Op: ir.OpCallC, Bits: 64, Args: []int{target, a}})})
		align := uint64(r.p.StackAreas[k+1].Align)
		low = r.add(ir.Instruction{Op: ir.OpOr, Type: native, Bits: ir.NativeWidth, A: low, B: r.add(ir.Instruction{Op: ir.OpAnd, Type: native, Bits: ir.NativeWidth, A: a, B: r.native(align - 1)})})
	}
	high := r.add(ir.Instruction{Op: ir.OpShiftLeft, Bits: 64, A: r.add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: low}), Imm: 40})
	r.p.Result = r.add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: high})
	return r.seal(t)
}

// TestWasmAlignedAreas checks the folds of aligned areas' addresses, which
// need the frame's base aligned: the prologue rounds it down to the
// largest alignment, 64 here, whatever the caller's stack pointer, and
// every return restores the stack pointer of the entry. shifted(x, d)
// moves the stack pointer down by d bytes, calls aligned(x), and puts
// any difference between the stack pointer after the call and before it
// at bit 48; for each d at both tiers, the result must be 6x + 12. The
// accesses alone (access(x), 3x + 6) leave no rounding but the
// prologue's.
func TestWasmAlignedAreas(t *testing.T) {
	native := ir.Native()
	r := &wasmRaw{}
	q := r.add(ir.Instruction{Op: ir.OpParam, Type: native, Bits: ir.NativeWidth})
	r.p.Result = r.add(ir.Instruction{Op: ir.OpLoad64, A: r.add(ir.Instruction{Op: ir.OpAdd, Type: native, Bits: ir.NativeWidth, A: q, B: r.native(8)})})
	peek := r.seal(t)
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		target := wasmTarget(t, tier)
		m := &wasm.Module{Pages: wasmDiffPages, ReservedAt: wasmReservedAt, ReservedBytes: wasmReservedSize}
		lowered := map[string]wasmLowered{}
		for _, fn := range []wasmFunc{{"peek", peek}, {"aligned", wasmAlignedAreas(t, true)}, {"access", wasmAlignedAreas(t, false)}} {
			l, err := wasmLower(target, wasmFuncOptions(), fn)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := m.Add(l.function); err != nil {
				t.Fatal(err)
			}
			lowered[fn.name] = l
		}
		for _, name := range []string{"aligned", "access"} {
			l := lowered[name].listing
			if !strings.Contains(l, "i32.sub\ni32.const -64\ni32.and\n") {
				t.Errorf("%d/%s: the prologue does not align the frame to 64:\n%s", tier, name, l)
			}
		}
		if l := lowered["access"].listing; strings.Count(l, "i32.and") != 1 || strings.Count(l, " offset=") < 6 {
			t.Errorf("%d/access: want the accesses folded and no rounding but the prologue's:\n%s", tier, l)
		}
		for _, name := range []string{"aligned", "access"} {
			// shifted(x, d): sp -= d; r = name(x); r ^= (sp - (sp at the
			// call)) << 48; sp += d.
			sp := wasm.NewByteAssembler()
			sp.Locals([]wasm.Local{{Count: 1, Type: wasm.I32}})
			sp.Symbol(wasm.GlobalGet, machine.RelocWasmGlobalIndex, "__stack_pointer")
			sp.Index(wasm.LocalGet, 1)
			sp.Op(wasm.I32WrapI64)
			sp.Op(wasm.I32Sub)
			sp.Index(wasm.LocalTee, 2)
			sp.Symbol(wasm.GlobalSet, machine.RelocWasmGlobalIndex, "__stack_pointer")
			sp.Index(wasm.LocalGet, 0)
			sp.Symbol(wasm.Call, machine.RelocWasmFunctionIndex, name)
			sp.Symbol(wasm.GlobalGet, machine.RelocWasmGlobalIndex, "__stack_pointer")
			sp.Index(wasm.LocalGet, 2)
			sp.Op(wasm.I32Sub)
			sp.Op(wasm.I64ExtendI32U)
			sp.I64Const(48)
			sp.Op(wasm.I64Shl)
			sp.Op(wasm.I64Xor)
			sp.Index(wasm.LocalGet, 2)
			sp.Index(wasm.LocalGet, 1)
			sp.Op(wasm.I32WrapI64)
			sp.Op(wasm.I32Add)
			sp.Symbol(wasm.GlobalSet, machine.RelocWasmGlobalIndex, "__stack_pointer")
			sp.Op(wasm.End)
			if err := sp.Err(); err != nil {
				t.Fatal(err)
			}
			sig := abi.Signature{Params: []abi.Word{{Bits: 64}, {Bits: 64}}, Results: []abi.Word{{Bits: 64}}}
			if _, err := m.Add(wasm.Function{Name: "shifted_" + name, Signature: sig, Code: sp.Bytes(), Relocations: sp.Relocations()}); err != nil {
				t.Fatal(err)
			}
		}
		module, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		type call struct {
			name string
			x, d uint64
		}
		var calls []call
		var g wasmGroup
		for _, name := range []string{"aligned", "access"} {
			for _, d := range []uint64{0, 1, 4, 8, 12, 16, 20, 32, 36, 48, 52, 60} {
				for _, x := range []uint64{0, 0x123456789, 1<<64 - 3} {
					calls = append(calls, call{name, x, d})
					g.Calls = append(g.Calls, wasmCallOf("shifted_"+name, abi.Signature{Params: []abi.Word{{Bits: 64}, {Bits: 64}}, Results: []abi.Word{{Bits: 64}}}, x, d))
				}
			}
		}
		replies := wasmRun(t, [][]byte{module}, []wasmGroup{g})
		if replies[0].Error != "" {
			t.Fatalf("%d: %s\n%s", tier, replies[0].Error, lowered["aligned"].listing)
		}
		for k, reply := range replies[0].Calls {
			c := calls[k]
			want := 6*c.x + 12
			if c.name == "access" {
				want = 3*c.x + 6
			}
			if got, err := reply.value(0); err != nil || got != want {
				t.Errorf("%d: %s(%#x) below a stack pointer %d bytes down: got %#x (%v), want %#x\n%s", tier, c.name, c.x, c.d, got, err, want, lowered[c.name].listing)
				break
			}
		}
	}
}
