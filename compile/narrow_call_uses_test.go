package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestNarrowCallSelectedUses(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		target := newMachineTarget(uncheckedTarget(TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		for _, kind := range []ir.Opcode{ir.OpCallC, ir.OpCallGo, ir.OpSyscall} {
			for _, width := range []uint8{8, 16, 32} {
				for _, use := range []string{"dead", "return", "wide", "store", "add", "zero-add", "export", "and", "or", "xor", "shift-left", "shift-right"} {
					ops := []instruction{{Op: ir.OpConst, Bits: 64, Imm: 1}, {Op: kind, Bits: width, Args: []int{0}}, {Op: ir.OpConst, Bits: width, Imm: 1}}
					result := 2
					var exports []int
					switch use {
					case "return":
						result = 1
					case "wide":
						ops = append(ops, instruction{Op: ir.OpCastUnsigned, Bits: 64, A: 1})
						result = 3
					case "store":
						ops = append(ops, instruction{Op: ir.OpStore8, Bits: 8, A: 0, B: 1})
					case "add":
						ops = append(ops, instruction{Op: ir.OpAdd, Bits: width, A: 1, B: 2})
						result = 3
					case "export":
						exports = []int{1}
					case "and", "or", "xor", "shift-left", "shift-right":
						op := map[string]ir.Opcode{"and": ir.OpAnd, "or": ir.OpOr, "xor": ir.OpXor, "shift-left": ir.OpShiftLeft, "shift-right": ir.OpShiftRight}[use]
						testOp := instruction{Op: op, Bits: width, A: 1, B: 1}
						if use == "shift-left" || use == "shift-right" {
							testOp.B, testOp.Imm = 0, 1
						}
						ops = append(ops, testOp)
						result = 3
					case "zero-add":
						ops[2].Imm = 0
						ops = append(ops, instruction{Op: ir.OpAdd, Bits: width, A: 1, B: 2})
						result = 3
					}
					p, err := selectProgramExports(ops, nil, 0, result, exports, target)
					if err != nil {
						t.Errorf("%s/%v/%d/%s: %v", arch, kind, width, use, err)
						continue
					}
					call, narrow := false, false
					for _, in := range p.Instructions {
						if in.Op == machine.SelectedCallC || in.Op == machine.SelectedCallGo || in.Op == machine.SelectedSyscall {
							call = true
						}
						if in.Op == machine.SelectedNarrow && in.Dst == 1 {
							narrow = true
						}
					}
					want := width < target.RegisterBits() && use != "dead" && use != "store"
					if use == "add" {
						want = false
					}
					if !call || narrow != want {
						t.Errorf("%s/%v/%d/%s call=%t narrow=%t want=%t", arch, kind, width, use, call, narrow, want)
					}
				}
			}
		}
	}
}

func TestNarrowCallCompareSelectDoesNotWiden(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		target := newMachineTarget(uncheckedTarget(TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		ops := []instruction{{Op: ir.OpConst, Bits: 64, Imm: 1}, {Op: ir.OpCallC, Bits: 32, Args: []int{0}}, {Op: ir.OpConst, Bits: 32, Imm: 7}, {Op: ir.OpCompare, Bits: 32, A: 1, B: 2, Imm: uint64(ir.BranchEqual)}, {Op: ir.OpConst, Bits: 32, Imm: 1}, {Op: ir.OpSelect, Bits: 32, A: 3, B: 4, C: 2}}
		p, err := selectProgram(ops, nil, 0, 5, target)
		if err != nil {
			t.Errorf("%s: %v", arch, err)
			continue
		}
		var narrow, fused bool
		for _, i := range p.Instructions {
			if i.Op == machine.SelectedNarrow && i.Dst == 1 {
				narrow = true
			}
			if i.Op == machine.SelectedSelect && i.A == 1 {
				fused = true
			}
		}
		mayUseRaw := target.RegisterBits() > 32 && (arch == "arm64" || arch == "amd64" || arch == "ppc64le")
		if mayUseRaw && (!narrow || !fused) {
			t.Errorf("%s: fusable compare narrow=%v fused=%v", arch, narrow, fused)
		}
		if !mayUseRaw && target.RegisterBits() > 32 && !narrow {
			t.Errorf("%s: wide compare lacks normalization", arch)
		}
	}
}

func TestFloatCallDoesNotDisableCompareSelectFusion(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "ppc64le"} {
		target := newMachineTarget(uncheckedTarget(TargetSpec{Architecture: arch}).options(Func{ABI: abi.C}))
		ops := []instruction{{Op: ir.OpConst, Bits: 64, Imm: 1}, {Op: ir.OpCallC, Bits: 32, Signature: &abi.Signature{Results: []abi.Word{{Kind: abi.WordFloat, Bits: 32}}}, Args: []int{0}}, {Op: ir.OpConst, Bits: 32, Imm: 7}, {Op: ir.OpCompare, Bits: 32, A: 1, B: 2, Imm: uint64(ir.BranchEqual)}, {Op: ir.OpConst, Bits: 32, Imm: 1}, {Op: ir.OpSelect, Bits: 32, A: 3, B: 4, C: 2}}
		p, err := selectProgram(ops, nil, 0, 5, target)
		if err != nil {
			t.Errorf("%s: %v", arch, err)
			continue
		}
		fused := false
		for _, i := range p.Instructions {
			if i.Op == machine.SelectedSelect && i.A == 1 {
				fused = true
			}
		}
		if !fused {
			t.Errorf("%s: float call prevented ordinary compare/select fusion", arch)
		}
	}
}
