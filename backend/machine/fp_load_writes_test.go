package machine

import (
	"github.com/moriyoshi/nyanjit/backend"
	"testing"
)

func TestFloatWritesMemoryLoad(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, opcode := range []Opcode{OpLoad32, OpLoad64, OpLoadOffset, OpLoadAddress} {
			for _, r := range []backend.Register{backend.Register(3), backend.VectorRegister(3)} {
				got := FloatWrites(Instruction{Op: opcode, A: r}, arch)
				if backend.IsVectorRegister(r) {
					if len(got) != 1 || got[0] != r {
						t.Errorf("%s %v FP: got %v", arch, opcode, got)
					}
				} else if len(got) != 0 {
					t.Errorf("%s %v GP: got %v", arch, opcode, got)
				}
			}
		}
	}
}
