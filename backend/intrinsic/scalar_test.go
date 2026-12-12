package intrinsic

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/op"
)

func TestScalarNative(t *testing.T) {
	for _, arch := range []string{"386", "amd64", "arm64", "loong64", "ppc64le", "riscv64"} {
		cpu, err := (abi.CPUProfile{}).Resolved(arch)
		if err != nil {
			t.Fatal(err)
		}
		for id := FSin; id <= FProductError; id++ {
			want := id >= FAdd && id <= FSqrt || id == FProductError && arch != "386" && arch != "amd64"
			if id.Native(cpu) != want {
				t.Fatal(arch, id)
			}
		}
	}
	cpu, err := (abi.CPUProfile{Extensions: []string{"fma"}}).Resolved("amd64")
	if err != nil || !FProductError.Native(cpu) {
		t.Fatal(err)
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
	check(FConvert, 64, x)
	for _, w := range []uint8{32, 64} {
		check(FFromSigned(w), w, x)
		check(FFromUnsigned(w), w, y)
		for _, s := range []op.ConversionSemantics{op.ConversionSaturate, op.ConversionNative} {
			check(FToSigned(s, w), w, y)
			check(FToUnsigned(s, w), w, x)
		}
	}
	for c := op.FloatEqual; c <= op.FloatUnorderedEqual; c++ {
		check(FCompare(c), 64, y, y)
		if _, ok := FCompare(c).Result(x, y); ok {
			t.Fatal(c)
		}
	}
	if FCompare(255) != 0 || FToSigned(255, 32) != 0 || FToUnsigned(255, 64) != 0 || FFromUnsigned(16) != 0 || FFromSigned(0) != 0 {
		t.Fatal("accepted invalid selector")
	}
}
