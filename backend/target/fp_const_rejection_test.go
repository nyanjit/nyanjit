package target_test

import (
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"testing"
)

func TestFPConstTargetForms(t *testing.T) {
	for _, target := range formTargets(t) {
		t.Run(target.dir, func(t *testing.T) {
			for _, tc := range []struct {
				bits  uint8
				value uint64
			}{{32, 0x3f800000}, {64, 0x3ff0000000000000}} {
				ins := machine.Instruction{Op: machine.OpConst, A: backend.VectorRegister(0), Bits: tc.bits, Imm: tc.value}
				data, err := target.assemble(ins)
				size := target.size(ins)
				if target.dir == "arm64" {
					if err != nil || len(data) != 4 || size != 4 {
						t.Fatalf("%d: size=%d bytes=%x err=%v", tc.bits, size, data, err)
					}
				} else if err == nil || size != 0 {
					t.Fatalf("%s %d: rejected form size=%d bytes=%x err=%v", target.dir, tc.bits, size, data, err)
				}
			}
		})
	}
}
