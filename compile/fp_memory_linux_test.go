//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package compile_test

import (
	"errors"
	"fmt"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
	"regexp"
	"runtime"
	"testing"
	"unsafe"
)

func TestFPDataMemoryDifferential(t *testing.T) {
	requireForeign(t)
	total, bad := 0, 0
	for _, width := range []uint8{32, 64} {
		for _, mixed := range []bool{false, true} {
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				for _, hard := range []bool{false, true} {
					for _, widePointer := range []bool{false, true} {
						name := fmt.Sprintf("%d/mixed%v/tier%d/hard%v/wideptr%v", width, mixed, tier, hard, widePointer)
						t.Run(name, func(t *testing.T) {
							pb := ir.NewProgramBuilder()
							entry := pb.Entry()
							ptrbits := uint8(unsafe.Sizeof(uintptr(0)) * 8)
							if widePointer {
								ptrbits = 64
							}
							ptr := pb.Param(entry, abi.Word{Bits: ptrbits})
							one := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: ptrbits, Imm: 16})
							dst := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: ptrbits, A: ptr, B: one})
							load, store := ir.OpLoad32, ir.OpStore32
							if width == 64 {
								load, store = ir.OpLoad64, ir.OpStore64
							}
							x := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: ptr, Aligned: width == 32})
							v := pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: width, A: x, B: x})
							pb.Append(entry, ir.Instruction{Op: store, Bits: width, A: dst, B: v, Aligned: width == 32})
							if mixed {
								v = pb.Append(entry, ir.Instruction{Op: ir.OpXor, Bits: width, A: v, B: x})
							}
							pb.Return(entry, v)
							p, err := pb.Seal()
							if err != nil {
								t.Fatal(err)
							}
							tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
							if err != nil {
								t.Fatal(err)
							}
							u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Harden: hard, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
							if err != nil {
								if hard && errors.Is(err, compile.ErrUnsupported) && (tg.Architecture() == "riscv64" || tg.Architecture() == "loong64") {
									t.Skip("unsupported hardened control")
									return
								}
								t.Fatal(err)
							}
							tp, err := u.Template()
							if err != nil {
								t.Fatal(err)
							}
							code, err := tp.Bind(nil)
							if err != nil {
								t.Fatal(err)
							}
							defer code.Close()
							patterns := []uint64{0, 0x80000000, 1, 0x3f800000, 0x40000000}
							if width == 64 {
								patterns = []uint64{0, 0x8000000000000000, 1, 0x3ff0000000000000, 0x4000000000000000}
							}
							for _, v := range patterns {
								var left, right [4]uint64
								left[0] = v
								right[0] = v
								left[2], right[2] = 0xfeedface00000000, 0xfeedface00000000
								var pin runtime.Pinner
								pin.Pin(&left)
								pin.Pin(&right)
								a := uintptr(unsafe.Pointer(&left[0]))
								b := uintptr(unsafe.Pointer(&right[0]))
								want, e := irinterp.Run(p, []uint64{uint64(a)}, nil)
								if e != nil {
									pin.Unpin()
									t.Fatal(e)
								}
								args := execution.Words(b)
								if widePointer {
									args = execution.Words(uint64(b))
								}
								lo, hi, e := code.CallPair(args...)
								pin.Unpin()
								total++
								if e != nil || !want.Matches(uint64(lo)|uint64(hi)<<32, 0) || left[2] != right[2] {
									bad++
									t.Errorf("input=%x result=%x:%x want=%x store=%x wantstore=%x error=%v", v, hi, lo, want.Lo, right[2], left[2], e)
								}
							}
						})
					}
				}
			}
		}
	}
	t.Logf("FP memory differential: %d wrong / %d", bad, total)
}

func TestFPDataMemoryLabelEdge(t *testing.T) {
	requireForeign(t)
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	ptrbits := uint8(unsafe.Sizeof(uintptr(0)) * 8)
	ptr := pb.Param(entry, abi.Word{Bits: ptrbits})
	x := pb.Append(entry, ir.Instruction{Op: ir.OpLoad32, Bits: 32, A: ptr, Aligned: true})
	y := pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: 32, A: x, B: x})
	join := pb.NewBlock(ir.Scalar(32), ir.Scalar(32))
	pb.Jump(entry, join, x, y)
	a, b := pb.BlockParam(join, 0), pb.BlockParam(join, 1)
	z := pb.Append(join, ir.Instruction{Op: ir.OpXor, Bits: 32, A: a, B: b})
	pb.Return(join, z)
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	total, bad := 0, 0
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		c, err := tpl.Bind(nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, bits := range []uint32{0, 1, 0x80000000, 0x3f800000, 0xbf800000, 0x007fffff} {
			var v uint32 = bits
			var pin runtime.Pinner
			pin.Pin(&v)
			addr := uintptr(unsafe.Pointer(&v))
			want, err := irinterp.Run(p, []uint64{uint64(addr)}, nil)
			if err != nil {
				t.Fatal(err)
			}
			lo, hi, err := c.CallPair(execution.Words(addr)...)
			pin.Unpin()
			total++
			if err != nil || !want.Matches(uint64(lo)|uint64(hi)<<32, 0) {
				bad++
				t.Errorf("tier%d input%x got%x:%x want%x err%v", tier, bits, hi, lo, want.Lo, err)
			}
		}
		c.Close()
	}
	t.Logf("FP loaded value label edge: %d wrong / %d", bad, total)
}

// fpLoadListing matches a load into an FP register in each target's listing.
var fpLoadListing = map[string]*regexp.Regexp{
	"amd64":   regexp.MustCompile(`movs[sd] xmm[0-9]+, [dq]word ptr \[`),
	"386":     regexp.MustCompile(`movs[sd] xmm[0-9]+, [dq]word ptr \[`),
	"arm64":   regexp.MustCompile(`ldu?r [SD][0-9]+, \[`),
	"riscv64": regexp.MustCompile(`fl[wd] f[0-9]+, `),
	"loong64": regexp.MustCompile(`fldx?\.[sd] f[0-9]+, `),
	"ppc64le": regexp.MustCompile(`lf[sd]x? f[0-9]+, `),
}

// The same loaded bits feed FP arithmetic and a direct store. The sentinel
// checks both the FP register representation and the exact store width.
func TestFPDataMemoryExactBits(t *testing.T) {
	requireForeign(t)
	compile.WithSSAPipeline(t) // SSA pipeline until the baseline engine has FP data loads and stores on amd64, loong64 and ppc64le (TODO.md)
	total, bad := 0, 0
	for _, width := range []uint8{32, 64} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			pb := ir.NewProgramBuilder()
			entry := pb.Entry()
			ptrbits := uint8(unsafe.Sizeof(uintptr(0)) * 8)
			ptr := pb.Param(entry, abi.Word{Bits: ptrbits})
			off := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: ptrbits, Imm: 16})
			dst := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: ptrbits, A: ptr, B: off})
			load, store := ir.OpLoad32, ir.OpStore32
			if width == 64 {
				load, store = ir.OpLoad64, ir.OpStore64
			}
			x := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: ptr, Aligned: width == 32})
			// Two FP consumers outnumber the store, so the optimized tier
			// loads x into an FP register and stores from it.
			sum := pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: width, A: x, B: x})
			y := pb.Append(entry, ir.Instruction{Op: ir.OpFSub, Bits: width, A: sum, B: x})
			pb.Append(entry, ir.Instruction{Op: store, Bits: width, A: dst, B: x, Aligned: width == 32})
			pb.Return(entry, y)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			if listing, _ := u.Listing(); tier == compile.TierOptimized && !fpLoadListing[runtime.GOARCH].MatchString(listing) {
				t.Fatalf("width%d: no FP load in the optimized listing\n%s", width, listing)
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			c, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			patterns := []uint64{0, 1, 0x007fffff, 0x80000000, 0x3f800000, 0x7fc12345, 0x7f812345}
			mask := uint64(0xffffffff)
			if width == 64 {
				patterns = []uint64{0, 1, 0x000fffffffffffff, 0x8000000000000000, 0x3ff0000000000000, 0x7ff8123456789abc, 0x7ff0123456789abc}
				mask = ^uint64(0)
			}
			for _, x := range patterns {
				var memory [4]uint64
				memory[0] = x
				memory[2] = 0xfeedface01234567
				var pin runtime.Pinner
				pin.Pin(&memory)
				_, _, err := c.CallPair(execution.Words(uintptr(unsafe.Pointer(&memory[0])))...)
				pin.Unpin()
				want := (uint64(0xfeedface01234567) &^ mask) | (x & mask)
				total++
				if err != nil || memory[2] != want {
					bad++
					t.Errorf("width%d tier%d bits%x stored%x want%x err%v", width, tier, x, memory[2], want, err)
				}
			}
			c.Close()
		}
	}
	t.Logf("FP memory exact store: %d wrong / %d", bad, total)
}

func TestFPDataMemoryAddressModes(t *testing.T) {
	requireForeign(t)
	type addressCase struct {
		name   string
		offset int64
		scale  uint64
	}
	cases := []addressCase{{"minus32769", -32769, 0}, {"minus32768", -32768, 0}, {"minus2049", -2049, 0}, {"minus2048", -2048, 0}, {"minus257", -257, 0}, {"minus256", -256, 0}, {"minus8", -8, 0}, {"zero", 0, 0}, {"plus8", 8, 0}, {"plus248", 248, 0}, {"plus255", 255, 0}, {"plus256", 256, 0}, {"plus257", 257, 0}, {"plus2040", 2040, 0}, {"plus2047", 2047, 0}, {"plus2048", 2048, 0}, {"plus16376", 16376, 0}, {"plus16380", 16380, 0}, {"plus16384", 16384, 0}, {"plus32760", 32760, 0}, {"plus32767", 32767, 0}, {"plus32768", 32768, 0}, {"index1", 0, 1}, {"index2", 0, 2}, {"index4", 0, 4}, {"index8", 0, 8}}
	total, bad := 0, 0
	for _, width := range []uint8{32, 64} {
		for _, ac := range cases {
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				for _, hard := range []bool{false, true} {
					adjust := (ac.offset%8 + 8) % 8
					pb := ir.NewProgramBuilder()
					entry := pb.Entry()
					ptrbits := uint8(unsafe.Sizeof(uintptr(0)) * 8)
					base := pb.Param(entry, abi.Word{Bits: ptrbits})
					idx := pb.Param(entry, abi.Word{Bits: ptrbits})
					address := base
					if ac.scale != 0 {
						address = pb.Append(entry, ir.Instruction{Op: ir.OpAddScaled, Bits: ptrbits, A: base, B: idx, Imm: ac.scale})
					} else if ac.offset != 0 {
						v := uint64(ac.offset)
						if ptrbits == 32 {
							v = uint64(uint32(ac.offset))
						}
						c := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: ptrbits, Imm: v})
						address = pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: ptrbits, A: base, B: c})
					}
					off := pb.Append(entry, ir.Instruction{Op: ir.OpConst, Bits: ptrbits, Imm: uint64(40960 + adjust)})
					dst := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: ptrbits, A: base, B: off})
					load, store := ir.OpLoad32, ir.OpStore32
					if width == 64 {
						load, store = ir.OpLoad64, ir.OpStore64
					}
					x := pb.Append(entry, ir.Instruction{Op: load, Bits: width, A: address, Aligned: width == 32})
					y := pb.Append(entry, ir.Instruction{Op: ir.OpFAdd, Bits: width, A: x, B: x})
					pb.Append(entry, ir.Instruction{Op: store, Bits: width, A: dst, B: x, Aligned: width == 32})
					pb.Return(entry, y)
					p, err := pb.Seal()
					if err != nil {
						t.Fatal(err)
					}
					tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Harden: hard, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
					if err != nil {
						if hard && errors.Is(err, compile.ErrUnsupported) && (tg.Architecture() == "riscv64" || tg.Architecture() == "loong64") {
							continue
						}
						t.Fatalf("%s width%d tier%d hard%v: %v", ac.name, width, tier, hard, err)
					}
					tpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					c, err := tpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					for _, v := range []uint64{1, 0x3f800000} {
						if width == 64 && v != 1 {
							v = 0x3ff0000000000000
						}
						left, right := make([]uint64, 16384), make([]uint64, 16384)
						src := int64(8192*8) - adjust + ac.offset
						if ac.scale != 0 {
							src += int64(8 * ac.scale)
						}
						left[src/8], right[src/8] = v, v
						left[8192+5120], right[8192+5120] = 0xfeedface01234567, 0xfeedface01234567
						var pin runtime.Pinner
						pin.Pin(&left[0])
						pin.Pin(&right[0])
						a := uintptr(unsafe.Pointer(&left[8192])) - uintptr(adjust)
						b := uintptr(unsafe.Pointer(&right[8192])) - uintptr(adjust)
						want, e := irinterp.Run(p, []uint64{uint64(a), 8}, nil)
						if e != nil {
							pin.Unpin()
							t.Fatal(e)
						}
						lo, hi, e := c.CallPair(execution.Words(b, uintptr(8))...)
						pin.Unpin()
						total++
						if e != nil || !want.Matches(uint64(lo)|uint64(hi)<<32, 0) || left[8192+5120] != right[8192+5120] {
							bad++
							t.Errorf("%s width%d tier%d hard%v input%x got%x:%x want%x store%x want%x err%v", ac.name, width, tier, hard, v, hi, lo, want.Lo, right[8192+5120], left[8192+5120], e)
						}
					}
					c.Close()
				}
			}
		}
	}
	t.Logf("FP memory address modes: %d wrong / %d", bad, total)
}

func TestFPDataMemoryAcrossCall(t *testing.T) {
	requireForeign(t)
	calleeBuilder := ir.NewProgramBuilder()
	ce := calleeBuilder.Entry()
	zero := calleeBuilder.Append(ce, ir.Instruction{Op: ir.OpConst, Bits: 32, Imm: 0})
	calleeBuilder.Return(ce, zero)
	callee, err := calleeBuilder.Seal()
	if err != nil {
		t.Fatal(err)
	}
	target, err := compile.NewTarget(compile.TargetSpec{})
	if err != nil {
		t.Fatal(err)
	}
	cu, err := compile.Lower(target, callee, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}, AssumePointerFree: true})
	if err != nil {
		t.Fatal(err)
	}
	ct, err := cu.Template()
	if err != nil {
		t.Fatal(err)
	}
	cc, err := ct.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	addr, err := cc.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	total, bad := 0, 0
	for _, width := range []uint8{32, 64} {
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			pb := ir.NewProgramBuilder()
			e := pb.Entry()
			ptrbits := uint8(unsafe.Sizeof(uintptr(0)) * 8)
			ptr := pb.Param(e, abi.Word{Bits: ptrbits})
			target := pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: uint64(addr)})
			load := ir.OpLoad32
			if width == 64 {
				load = ir.OpLoad64
			}
			x := pb.Append(e, ir.Instruction{Op: load, Bits: width, A: ptr, Aligned: width == 32})
			pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: 32, Args: []int{target}})
			y := pb.Append(e, ir.Instruction{Op: ir.OpFAdd, Bits: width, A: x, B: x})
			pb.Return(e, y)
			p, err := pb.Seal()
			if err != nil {
				t.Fatal(err)
			}
			tg, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatal(err)
			}
			tp, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tp.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			patterns := []uint64{0, 1, 0x80000000, 0x3f800000, 0x7fc12345, 0x7f812345}
			if width == 64 {
				patterns = []uint64{0, 1, 0x8000000000000000, 0x3ff0000000000000, 0x7ff8123456789abc, 0x7ff0123456789abc}
			}
			for _, v := range patterns {
				var memory [1]uint64
				memory[0] = v
				var pin runtime.Pinner
				pin.Pin(&memory)
				ptr := uintptr(unsafe.Pointer(&memory[0]))
				want, e := irinterp.Run(p, []uint64{uint64(ptr)}, &irinterp.Options{Call: func(irinterp.Call) (uint64, error) { return 0, nil }})
				if e != nil {
					pin.Unpin()
					t.Fatal(e)
				}
				lo, hi, e := code.CallPair(execution.Words(ptr)...)
				pin.Unpin()
				total++
				if e != nil || !want.Matches(resultWord(lo, hi), 0) {
					bad++
					t.Errorf("width%d tier%d input%x got%x:%x want%x err%v", width, tier, v, hi, lo, want.Lo, e)
				}
			}
			code.Close()
		}
	}
	t.Logf("FP loaded value across call: %d wrong / %d", bad, total)
}
