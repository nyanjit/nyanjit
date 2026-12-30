package compile_test

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// ebpfCompareConditions are every branch condition.
var ebpfCompareConditions = []ir.BranchCondition{
	ir.BranchEqual, ir.BranchNotEqual, ir.BranchLess, ir.BranchGreaterEqual, ir.BranchLessEqual,
	ir.BranchGreater, ir.BranchBelow, ir.BranchAboveEqual, ir.BranchBelowEqual, ir.BranchAbove,
}

// ebpfCompareConstants are the constants TestEBPFCompareImmediates compares
// with: both sides of the engine's old -4095..4095 range, of a jump's 32-bit
// immediate (0x7fffffff, 0x80000000) and of 32 bits, and negative ones,
// which go through R9 (rbpf zero-extends a 64-bit jump's negative
// immediate).
var ebpfCompareConstants = []int64{0, 1, 0x7f, 0x80, 0xff, -0x80, 4095, 4096, 0x7fff, 0x8000, 0xffff, -0x8000, -4095, -4096, -1, -9, 0x12345, 0x7fffffff, 0x80000000,
	-0x7fffffff, -0x80000000, -0x80000001, 0xffffffff, 0x100000000, 0x123456789, -0x123456789}

// ebpfCompareShape is a function of one parameter that branches on (or
// computes) a compare with a constant.
type ebpfCompareShape struct {
	name  string
	build func(b *n.Builder, x n.Value, bits uint8, cond ir.BranchCondition, c int64)
}

var ebpfCompareShapes = []ebpfCompareShape{
	// The IR's immediate compare: a branch on CompareImmediate.
	{"immediate", func(b *n.Builder, x n.Value, _ uint8, cond ir.BranchCondition, c int64) {
		taken := b.NewLabel()
		b.Branch(b.CompareImmediate(x, cond, c), taken)
		b.Return(b.ConstBits(64, 2))
		b.Bind(taken)
		b.Return(b.ConstBits(64, 1))
	}},
	// A branch on a compare with a constant Value.
	{"constant", func(b *n.Builder, x n.Value, bits uint8, cond ir.BranchCondition, c int64) {
		taken := b.NewLabel()
		b.Branch(b.Compare(x, cond, b.ConstBits(bits, uint64(c))), taken)
		b.Return(b.ConstBits(64, 2))
		b.Bind(taken)
		b.Return(b.ConstBits(64, 1))
	}},
	// The compare as a value.
	{"value", func(b *n.Builder, x n.Value, bits uint8, cond ir.BranchCondition, c int64) {
		b.Return(b.CastUnsigned(b.CompareValue(x, cond, b.ConstBits(bits, uint64(c))), 64))
	}},
}

// ebpfCompareOperands are the operands tried against constant c at bits:
// c and its neighbours, and the edges of each width.
func ebpfCompareOperands(bits uint8, c int64) []uint64 {
	mask := ^uint64(0) >> (64 - bits)
	var out []uint64
	for _, v := range []uint64{uint64(c), uint64(c) - 1, uint64(c) + 1, 0, 1, ^uint64(0), 0x7f, 0x80, 0x7fff, 0x8000,
		0x7fffffff, 0x80000000, 0xffffffff, 0x100000000, 1<<63 - 1, 1 << 63} {
		out = append(out, v&mask)
	}
	return out
}

// ebpfSlotStarts returns the offsets at which code's instructions start
// (lddw takes two slots).
func ebpfSlotStarts(code []byte) []int {
	var starts []int
	for i := 0; i+8 <= len(code); i += 8 {
		starts = append(starts, i)
		if code[i] == 0x18 {
			i += 8
		}
	}
	return starts
}

// ebpfListingMatches reports an error unless the listing's addresses are
// exactly the starts of the encoded instructions: the sizes the engine
// planned are the encoder's.
func ebpfListingMatches(u *compile.Unit, code []byte) error {
	listing, err := u.Listing()
	if err != nil {
		return err
	}
	var addresses []int
	for _, line := range strings.Split(listing, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		a, err := strconv.ParseUint(f[0], 16, 32)
		if err != nil || len(f[0]) != 4 {
			continue // a label or a note
		}
		addresses = append(addresses, int(a))
	}
	if starts := ebpfSlotStarts(code); fmt.Sprint(addresses) != fmt.Sprint(starts) {
		return fmt.Errorf("listing addresses %v, encoded instructions at %v\n%s", addresses, starts, listing)
	}
	return nil
}

// ebpfCompareForms checks the compare forms in code: no 64-bit jump takes a
// negative immediate, which rbpf zero-extends for the equality and unsigned
// conditions. On the engine a 64-bit or 32-bit branch on a constant of 0 to
// 0x7fffffff is one jump with that immediate and no constant in R9, and any
// other constant reaches the jump in R9.
func ebpfCompareForms(code []byte, engine, branch bool, bits uint8, c int64) error {
	var immediates []int64
	r9 := false
	for _, i := range ebpfSlotStarts(code) {
		opc, dst := code[i], code[i+1]&15
		imm := int64(int32(binary.LittleEndian.Uint32(code[i+4:])))
		switch {
		case (opc == 0x18 || opc == 0xb7 || opc == 0xb4) && dst == 9:
			r9 = true
		case opc&7 == 5 && opc&0x08 == 0 && opc&0xf0 != 0 && opc&0xf0 != 0x80 && opc&0xf0 != 0x90:
			if imm < 0 {
				return fmt.Errorf("a 64-bit jump with the negative immediate %d (opcode %#x at %#x)", imm, opc, i)
			}
			immediates = append(immediates, imm)
		}
	}
	if !engine || !branch || bits < 32 {
		return nil
	}
	value := uint64(c) & (^uint64(0) >> (64 - bits))
	if value <= 0x7fffffff {
		found := false
		for _, imm := range immediates {
			found = found || uint64(imm) == value
		}
		if !found || r9 {
			return fmt.Errorf("constant %#x: jump immediates %v, R9 loaded %t; want the constant in the jump", value, immediates, r9)
		}
	} else if !r9 {
		return fmt.Errorf("constant %#x: not in R9", value)
	}
	return nil
}

// TestEBPFCompareImmediates compares a parameter with constants inside and
// outside eBPF's immediates, at every width, condition and path, with and
// without a region, in the interpreter against irinterp. The listing must
// match the encoded instructions (a mis-sized compare fails Lower or
// shifts the listing), and the compare forms must be the ones rbpf reads as
// the RFC does.
func TestEBPFCompareImmediates(t *testing.T) {
	memory := make([]byte, 1<<16+8)
	for _, region := range []uint8{0, 16} {
		for _, base := range ebpfPaths {
			path := base.with(region)
			for _, shape := range ebpfCompareShapes {
				t.Run(fmt.Sprintf("region%d/%s/%s", region, path.name, shape.name), func(t *testing.T) {
					path.begin(t)
					target := path.target(t)
					failures, programs, runs := 0, 0, 0
					fail := func(format string, args ...any) {
						if failures++; failures <= 4 {
							t.Errorf(format, args...)
						}
					}
					for _, bits := range []uint8{8, 16, 32, 64} {
						for _, cond := range ebpfCompareConditions {
							for _, c := range ebpfCompareConstants {
								if bits < 64 && (c >= 1<<bits || c < -(1<<(bits-1))) {
									continue
								}
								// CompareImmediate takes a narrow signed
								// condition's immediate within the width.
								if shape.name == "immediate" && bits < 64 && cond >= ir.BranchLess && cond <= ir.BranchGreater && c >= 1<<(bits-1) {
									continue
								}
								b := n.NewBuilder()
								shape.build(b, b.ParamBits(bits), bits, cond, c)
								p, err := b.Finish()
								if err != nil {
									t.Fatal(err)
								}
								name := fmt.Sprintf("%d-bit %v %#x", bits, cond, c)
								programs++
								u, err := compile.Lower(target, p, ebpfFuncOptions())
								if err != nil {
									fail("%s: %v", name, err)
									continue
								}
								if engine := compile.EngineUnit(u); engine == path.ssa {
									fail("%s: lowered on the engine %t", name, engine)
									continue
								}
								code := ebpfLink(t, []ebpfFunc{{"entry", p}}, []*compile.Unit{u})
								if err := ebpfListingMatches(u, code); err != nil {
									fail("%s: %v", name, err)
								}
								if err := ebpfCompareForms(code, !path.ssa, shape.name != "value", bits, c); err != nil {
									fail("%s: %v", name, err)
								}
								for _, x := range ebpfCompareOperands(bits, c) {
									want, err := irinterp.Run(p, []uint64{x}, nil)
									if err != nil {
										t.Fatal(err)
									}
									runs++
									var got uint64
									if region != 0 {
										got, err = ebpfRegionRun(code, memory, x)
									} else {
										got, err = runVM(code, 0, [5]uint64{x}, nil, 1<<16)
									}
									if err != nil || got != want.Lo {
										fail("%s, x %#x: got %#x (%v), want %#x", name, x, got, err, want.Lo)
									}
								}
							}
						}
					}
					if failures > 0 {
						t.Errorf("%d failures in all", failures)
					}
					t.Logf("%d functions, %d runs", programs, runs)
				})
			}
		}
	}
}
