package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	targetamd64 "github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestAMD64CachedMaskMatchesCPUFacts(t *testing.T) {
	for _, bmi2 := range []bool{false, true} {
		request := abi.CPUProfile{Level: "x86-64-v1"}
		if bmi2 {
			request.Extensions = []string{"bmi2"}
		}
		profile, err := request.Resolved("amd64")
		if err != nil {
			t.Fatal(err)
		}
		mask := amd64FlagMask(bmi2)
		for opcode := range 256 {
			for _, bits := range []uint8{0, 8, 16, 32, 64} {
				for _, arithmetic := range []ir.Opcode{ir.OpAdd, ir.OpSub, ir.OpMul, ir.OpShiftLeft, ir.OpShiftRight, ir.OpShiftRightArithmetic, ir.OpRotateLeft, ir.OpRotateRight} {
					for _, immediate := range []uint64{0, 1, 31, 32, 63, 64} {
						for _, preserve := range []bool{false, true} {
							i := physicalInsn{Op: machine.Opcode(opcode), Arithmetic: arithmetic, Bits: bits, Imm: immediate, PreserveFlags: preserve, A: 0, B: 1, C: 2}
							if got, want := mask(i), targetamd64.FlagFactsWithCPU(i, profile).Modified; got != want {
								t.Fatalf("BMI2 %v %+v: mask %v, facts %v", bmi2, i, got, want)
							}
						}
					}
				}
			}
		}
	}
}
