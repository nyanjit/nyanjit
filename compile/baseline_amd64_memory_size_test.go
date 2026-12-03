package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	targetamd64 "github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestAMD64FoldedMemorySize checks amd64FoldedMemorySize against the
// encoded size of every pkMemory access, register and displacement class,
// and of the sign-extending narrow loads.
func TestAMD64FoldedMemorySize(t *testing.T) {
	a := targetamd64.NewByteAssembler(abi.StackPlatform, 0)
	ops := []ir.Opcode{ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64}
	disps := []uint64{0, 1, 127, 128, ^uint64(127), ^uint64(128), 1 << 20, ^uint64(1 << 20)}
	for _, o := range ops {
		for _, sign := range []int8{0, bSignedLoad} {
			if sign != 0 && o != ir.OpLoad8 && o != ir.OpLoad16 && o != ir.OpLoad32 {
				continue
			}
			for data := int8(0); data < 16; data++ {
				for base := int8(0); base < 16; base++ {
					for index := int8(-1); index < 16; index++ {
						if index == 4 {
							continue
						}
						for _, disp := range disps {
							p := bPhys{k: pkMemory, sub: uint8(o), a: data, b: base, c: index, d: sign, imm: disp}
							if index >= 0 {
								if disp != 0 {
									continue
								}
							} else {
								p.c = noReg
							}
							a.Reset()
							if err := baselineEncodeMemory(a, &p); err != nil || a.Err() != nil {
								t.Fatalf("%v data %d base %d index %d disp %#x: %v %v", o, data, base, index, disp, err, a.Err())
							}
							if got, want := amd64FoldedMemorySize(&p), a.AssembledSize(); got != want {
								t.Errorf("%v sign %d data %d base %d index %d disp %#x: size %d, encoded %d", o, sign, data, base, index, disp, got, want)
							}
						}
					}
				}
			}
		}
	}
}
