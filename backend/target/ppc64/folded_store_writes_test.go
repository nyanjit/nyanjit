package ppc64_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
)

func TestFoldedNarrowStoreImplicitWrites(t *testing.T) {
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint8{8, 16, 32} {
		for _, indexed := range []bool{false, true} {
			for _, scaled := range []bool{false, true} {
				if scaled && (!indexed || width == 8) {
					continue
				}
				t.Run(fmt.Sprintf("width%d/index%t/scaled%t", width, indexed, scaled), func(t *testing.T) {
					ins := machine.Instruction{Op: machine.OpStoreOffset, A: 4, B: 9, Bits: width, Disp: 8}
					if indexed {
						ins = machine.Instruction{Op: machine.OpStoreAddress, A: 4, B: 5, C: 9, Bits: width, Imm: 1}
						if scaled {
							ins.Imm = uint64(width / 8)
						}
					}
					got := emitter.ImplicitWrites(ins)
					if slices.Contains(got, backend.Register(9)) {
						t.Errorf("store value register reported as clobbered: %v", got)
					}
					if scaled && !slices.Contains(got, backend.Register(11)) {
						t.Errorf("missing scaled address scratch register: %v", got)
					}
				})
			}
		}
	}
}
