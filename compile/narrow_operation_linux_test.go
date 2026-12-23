package compile_test

import (
	"fmt"
	"strconv"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// The whole 64-bit result is checked: the high half of the cast must be
// zero, whatever the 64-bit operation left there.
func TestNarrowOperationRun(t *testing.T) {
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	inputs := [][2]uint64{{0, 0}, {1, 2}, {0xffffffff, 1}, {0x8000000000000000, 0x7fffffffffffffff}, {0x123456789abcdef0, 0xfedcba9876543210}, {0xffffffff00000001, 0x00000001ffffffff}}
	const k = 0xfffffffe00000003
	for _, o := range narrowOperations {
		for _, kind := range []string{"", "other", "constant", "low", "block", "var"} {
			t.Run(fmt.Sprintf("%v/%s", o, kind), func(t *testing.T) {
				var p *ir.SealedProgram
				var err error
				if kind == "block" || kind == "var" {
					p = narrowOperationBuilt(t, o, kind)
				} else if p, err = ir.Seal(narrowOperationProgram(o, kind)); err != nil {
					t.Fatal(err)
				}
				for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
					code, err := n.Compile(p, compile.TargetSpec{Tier: tier}, f)
					if err != nil {
						t.Fatal(err)
					}
					for _, in := range inputs {
						x, y := in[0], in[1]
						if kind == "constant" {
							y = k
						}
						v := narrowOperationModel(o, x, y)
						want := uint64(uint32(v))
						switch kind {
						case "other":
							want += v >> 32 * 3
						case "low":
							want = uint64(uint32(2 * v))
						case "var":
							want = uint64(uint32(narrowOperationModel(o, want, y)))
						}
						got, err := narrowOperationCall(code, kind == "constant", x, y)
						if err != nil || got != want {
							t.Fatalf("tier %v %#x, %#x: got %#x (%v), want %#x", tier, x, y, got, err, want)
						}
					}
					code.Close()
				}
			})
		}
	}
}

// narrowOperationModel is o of x and y at 64 bits.
func narrowOperationModel(o ir.Opcode, x, y uint64) uint64 {
	switch o {
	case ir.OpAdd:
		return x + y
	case ir.OpSub:
		return x - y
	case ir.OpMul:
		return x * y
	case ir.OpAnd:
		return x & y
	case ir.OpOr:
		return x | y
	}
	return x ^ y
}

// narrowOperationCall passes x, and y unless constant, as words (pairs
// on 32-bit hosts) and joins the result's halves on 32-bit hosts.
func narrowOperationCall(code *execution.Code, constant bool, x, y uint64) (uint64, error) {
	words := execution.Words(x, y)
	if constant {
		words = execution.Words(x)
	}
	lo, hi, err := code.CallPair(words...)
	if strconv.IntSize == 32 {
		return uint64(lo) | uint64(hi)<<32, err
	}
	return uint64(lo), err
}
