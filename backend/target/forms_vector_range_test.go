package target_test

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
)

// TestDocumentedFormsRejectUpperVectors renumbers every vector operand of
// each documented form that assembles into the upper half of the vector
// file, VectorRegister(32..63), and checks that the target rejects it:
// only ppc64 has those registers (V0-V31, VSR32-63), and no form documented
// here takes them.
func TestDocumentedFormsRejectUpperVectors(t *testing.T) {
	for _, target := range formTargets(t) {
		t.Run(target.dir, func(t *testing.T) {
			path := target.dir + "/FORMS.md"
			rows, err := readForms(path)
			if err != nil {
				t.Fatal(err)
			}
			tried := 0
			for _, row := range rows {
				if row.lse || row.cpu != nil || row.ppcLevel != 0 {
					continue
				}
				if _, err := strconv.Atoi(row.bytes); err != nil {
					continue
				}
				ins, err := parseForm(row.opcode, row.example)
				if err != nil {
					t.Fatal(err)
				}
				operands := []*backend.Register{&ins.A, &ins.B, &ins.C, &ins.D, &ins.HighA, &ins.HighB, &ins.HighC}
				for _, r := range operands {
					if !backend.IsVectorRegister(*r) || backend.VectorNumber(*r) >= 32 {
						continue
					}
					saved := *r
					*r = backend.VectorRegister(backend.VectorNumber(saved) + 32)
					code, err := target.assemble(ins)
					where := fmt.Sprintf("%s:%d `%s`", path, row.line, row.example)
					if err == nil {
						t.Errorf("%s: assembled %d bytes with an operand in VectorRegister(%d)", where, len(code), backend.VectorNumber(*r))
					}
					*r = saved
					tried++
				}
			}
			t.Logf("%s: %d vector operands renumbered", target.dir, tried)
		})
	}
}
