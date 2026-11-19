package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	targetarm64 "github.com/moriyoshi/nyanjit/backend/target/arm64"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestARM64ScalarLiteralForms(t *testing.T) {
	cases := []struct {
		name  string
		bits  uint8
		value uint64
		ops   []machine.Opcode
		pool  bool
	}{
		{"zero32", 32, 0, []machine.Opcode{machine.OpVector}, false},
		{"zero64", 64, 0, []machine.Opcode{machine.OpVector}, false},
		{"negative-zero32", 32, 0x80000000, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"movz32", 32, 0x437f0000, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"movz64", 64, 0x406fe00000000000, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"one64", 64, 0x3ff0000000000000, []machine.Opcode{machine.OpConst}, false},
		{"half32", 32, 0x3f000000, []machine.Opcode{machine.OpConst}, false},
		{"minus31", 32, 0xc1f80000, []machine.Opcode{machine.OpConst}, false},
		{"movn32", 32, 0xffff1234, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"movn64", 64, 0xffffffffffff1234, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"two32", 32, 0x12345678, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"two64", 64, 0x123456789abcdef0, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"nan", 64, 0x7ff8123456789abc, []machine.Opcode{machine.OpLiteralLoad}, true},
		{"subnormal32", 32, 1, []machine.Opcode{machine.OpLiteralLoad}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := new(physicalEmitter)
			initARM64MachineEmitter(e, uncheckedTarget(TargetSpec{Architecture: "arm64"}).options(Func{}))
			e.literalValue(backend.VectorRegister(3), tc.bits, tc.value)
			got := e.machineStream().Instructions()
			if len(got) != len(tc.ops) || e.hasLiteral != tc.pool {
				t.Fatalf("got %v pool=%v", got, e.hasLiteral)
			}
			for i, op := range tc.ops {
				if got[i].Op != op {
					t.Fatalf("operation %d: %+v", i, got)
				}
				if targetarm64.ModifiedFlags(got[i]) != 0 {
					t.Fatalf("literal modifies flags: %+v", got[i])
				}
			}
			if tc.value == 0 && got[0].Arithmetic != ir.OpVZero {
				t.Fatalf("zero: %+v", got)
			}
			if got[0].Op == machine.OpConst && (got[0].A != backend.VectorRegister(3) || got[0].Bits != tc.bits || got[0].Imm != tc.value) {
				t.Fatalf("FP constant: %+v", got[0])
			}
			if tc.pool && len(got[0].Data) != int(tc.bits)/8 {
				t.Fatalf("lost pool literal: %+v", got[0])
			}
		})
	}
	e := new(physicalEmitter)
	initARM64MachineEmitter(e, uncheckedTarget(TargetSpec{Architecture: "arm64"}).options(Func{}))
	e.harden = true
	e.literalValue(backend.VectorRegister(3), 32, 0x3f800000)
	if !e.hasLiteral || e.machineStream().Instructions()[0].Op != machine.OpLiteralLoad {
		t.Fatal("hardened literal was changed")
	}
}

func TestFPImmediateSelectionTargetGuard(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "riscv64", "loong64", "ppc64le"} {
		t.Run(arch, func(t *testing.T) {
			options := uncheckedTarget(TargetSpec{Architecture: arch}).options(Func{})
			e := newMachineEmitter(options).(*physicalEmitter)
			if e.arm64ScalarLiterals {
				t.Fatalf("%s enabled arm64 literal selection", arch)
			}
			e.literalValue(backend.VectorRegister(3), 32, 0x3f800000)
			got := e.machineStream().Instructions()
			if !e.hasLiteral || len(got) != 1 || got[0].Op != machine.OpLiteralLoad {
				t.Fatalf("%s: %+v pool=%v", arch, got, e.hasLiteral)
			}
		})
	}
}
