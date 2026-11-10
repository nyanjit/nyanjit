package main

import (
	"math"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/compile"
)

func referenceKernel(name string, input uint64, bits uint8) uint64 {
	mask := ^uint64(0)
	if bits == 32 {
		mask = math.MaxUint32
	}
	input &= mask
	switch name {
	case "tiny":
		return (input + 4) & mask
	case "chain100", "chain1000":
		count := 100
		if name == "chain1000" {
			count = 1000
		}
		x := input
		for i := range count {
			x = x * 3 & mask
			x ^= x >> 5
			x = (x + uint64(i)) & mask
		}
		return x
	case "loop":
		sum := uint64(0)
		for i := uint64(0); i < input; i++ {
			sum = (sum + ((i * i & mask) ^ (i >> 3))) & mask
		}
		return sum
	case "pressure":
		var a [16]uint64
		for i := range a {
			a[i] = uint64(i + 1)
		}
		for i := uint64(0); i < input; i++ {
			for k := range a {
				a[k] = (a[k] + (a[(k+1)%len(a)] ^ i)) & mask
			}
		}
		sum := uint64(0)
		for _, v := range a {
			sum ^= v
		}
		return sum
	case "collatz":
		total := uint64(0)
		for x := uint64(1); x <= input; x++ {
			for y := x; y != 1; total++ {
				if y&1 == 0 {
					y >>= 1
				} else {
					y = (y*3 + 1) & mask
				}
			}
		}
		return total & mask
	case "fp":
		count := uint64(0)
		for i := uint64(0); i < input; i++ {
			x := float64(i) * 0.001
			y := coefficients[0]
			for _, c := range coefficients[1:] {
				product := float64(y * x)
				y = product + c
			}
			if !math.IsNaN(y) && y > 0.5 {
				count++
			}
		}
		return count
	}
	panic(name)
}

func TestIntegerKernelWidths(t *testing.T) {
	original := wordBits
	defer func() { wordBits = original }()
	for _, bits := range []uint8{32, 64} {
		wordBits = bits
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, k := range kernels {
				b := n.NewBuilder()
				k.build(b)
				program, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				// The 32-bit variants must also lower as 386 scalar values, including
				// loop counters and the integer state of the binary64 polynomial.
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: "386", Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := compile.Lower(target, program, compile.Func{ABI: abi.C}); err != nil {
					t.Fatalf("%s/%d/tier%d/386: %v", k.name, bits, tier, err)
				}
				code, err := n.Compile(program, compile.TargetSpec{Tier: tier}, compile.Func{ABI: abi.C})
				if err != nil {
					t.Fatal(err)
				}
				inputs := []uint64{0, 1, 7, 99}
				if k.name == "tiny" || k.name == "chain100" || k.name == "chain1000" {
					inputs = append(inputs, 1<<31, 1<<32-1, ^uint64(0))
				}
				for _, arg := range inputs {
					args := execution.Words(arg)
					if bits == 32 {
						args = execution.Words(uint32(arg))
					}
					lo, hi, err := code.CallPair(args...)
					if err != nil {
						t.Fatal(err)
					}
					got := execution.Wide(lo, hi)
					if bits == 32 {
						got = uint64(uint32(lo))
					}
					if want := referenceKernel(k.name, arg, bits); got != want {
						t.Errorf("%s/%d/tier%d(%d)=%d, want %d", k.name, bits, tier, arg, got, want)
					}
				}
				if err := code.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestCollatz32TrajectoryFits(t *testing.T) {
	peak := uint64(0)
	for x := uint64(1); x <= 10_000; x++ {
		for y := x; y != 1; {
			peak = max(peak, y)
			if y > math.MaxUint32 {
				t.Fatalf("trajectory from %d exceeds uint32: %d", x, y)
			}
			if y&1 == 0 {
				y >>= 1
			} else {
				y = y*3 + 1
			}
		}
	}
	t.Logf("Collatz32 peak: %d; steps: %d", peak, referenceKernel("collatz", 10_000, 32))
}
