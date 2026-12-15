package intrinsic

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

func TestScalarNative(t *testing.T) {
	for _, arch := range []string{"386", "amd64", "arm64", "loong64", "ppc64le", "riscv64"} {
		cpu, err := (abi.CPUProfile{}).Resolved(arch)
		if err != nil {
			t.Fatal(err)
		}
		for id := FSin; id <= FHypot; id++ {
			if id.Native(cpu) {
				t.Fatal(arch, id)
			}
		}
	}
}

func TestScalarSelectors(t *testing.T) {
	x := abi.ValueType{Kind: abi.ScalarKind, Lanes: 1, LaneBits: 32}
	y := x
	y.LaneBits = 64
	seen := map[ID]bool{}
	check := func(id ID, bits uint8, args ...abi.ValueType) {
		t.Helper()
		r, ok := id.Result(args...)
		if !ok || r.LaneBits != bits || seen[id] || id == 0 {
			t.Fatalf("unexpected %s result %v", id, r)
		}
		seen[id] = true
		if _, ok := (id | 1<<63).Result(args...); ok {
			t.Fatal(id)
		}
		if _, ok := id.Result(args[:len(args)-1]...); ok {
			t.Fatal(id)
		}
	}
	check(FNeg, 32, x)
	check(FAbs, 64, y)
	check(FCopySign, 32, x, x)
}
