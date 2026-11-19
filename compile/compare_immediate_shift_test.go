package compile

import "testing"

func TestARM64ShiftedCompareTargetAndRange(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tc := range []struct {
			value int64
			ok    bool
		}{
			{4096, true}, {8192, true}, {4095 << 12, true}, {-4096, true}, {-(4095 << 12), true},
			{4097, false}, {6144, false}, {-6144, false}, {0x800800, false}, {0x1001000, false},
			{4096 << 12, false}, {-(4096 << 12), false}, {-1 << 63, false},
		} {
			want := arch == "arm64" && tc.ok
			if got := arm64ShiftedCompare(arch, tc.value); got != want {
				t.Errorf("%s %d: got %v want %v", arch, tc.value, got, want)
			}
		}
	}
}
