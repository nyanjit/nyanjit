package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"testing"
)

func TestStrideFactors(t *testing.T) {
	for i := uint64(0); i < 65536; i++ {
		power, low, sub := arm64Stride(i)
		if power == 0 {
			continue
		}
		got := (power + 1) * low
		if sub {
			got = (power - 1) * low
		}
		if got != i || power&(power-1) != 0 || low&(low-1) != 0 || low == 0 {
			t.Fatal(i, power, low, sub)
		}
	}
	for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
		m := (arm64BaselineArch{}).model(compileOptions{Stack: stack})
		if m.allocatable&regBit(arm64X16) != 0 {
			t.Fatal("X16 allocatable")
		}
	}
}
