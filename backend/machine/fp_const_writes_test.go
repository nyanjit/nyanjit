package machine

import (
	"github.com/moriyoshi/nyanjit/backend"
	"slices"
	"testing"
)

func TestARM64FPImmediateWrites(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, r := range []backend.Register{3, backend.VectorRegister(3)} {
			got := FloatWrites(Instruction{Op: OpConst, A: r, Bits: 64, Imm: 0x3ff0000000000000}, arch)
			want := []backend.Register(nil)
			if backend.IsVectorRegister(r) {
				want = []backend.Register{r}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s %d: got %v want %v", arch, r, got, want)
			}
		}
	}
}
