package intrinsic

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

func TestCarrylessSignatures(t *testing.T) {
	if VCarrylessMul(2, 0) != 0 || VCarrylessMul(0, 65535) != 0 {
		t.Fatal("accepted invalid selector")
	}
	for s := range uint16(4) {
		id := VCarrylessMul(s&1, s>>1)
		if id != 32+ID(s) {
			t.Fatalf("selector %d has ID %d", s, id)
		}
		for n := range uint16(11) {
			v := abi.ValueType{Kind: abi.VectorKind, Lanes: n, LaneBits: 64}
			got, ok := id.Result(v, v)
			if ok != (n >= 2 && n <= 8 && n%2 == 0) || ok && got != v {
				t.Errorf("shape %v: %v %v", v, got, ok)
			}
			if _, ok := (id | 1<<63).Result(v, v); ok {
				t.Fatal("truncated ID")
			}
		}
		for arch, feature := range map[string]string{"arm64": "pmull", "amd64": "pclmulqdq", "386": "pclmulqdq"} {
			cpu, err := (abi.CPUProfile{Extensions: []string{feature}}).Resolved(arch)
			if err != nil {
				t.Fatal(err)
			}
			if !id.Native(cpu) || (id | 1<<63).Native(cpu) || id.Native(abi.ResolvedCPU{}) {
				t.Errorf("bad CPU check for %s", arch)
			}
		}
	}
}
