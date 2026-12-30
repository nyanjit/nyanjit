//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"math/rand"
	"runtime"
	"testing"
	"testing/cryptotest"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// The declared known-callee contract preserves the platform's otherwise
// volatile scratch registers. Their live SSA values must survive the caller's
// argument permutation too. The leaf below independently satisfies that
// contract: STR reads its arguments, and only X0 is written by its hash.
func TestScenarioKnownCallCycle(t *testing.T) {
	requireForeign(t)

	if runtime.GOARCH != "arm64" {
		t.Skip("ARM64 known-callee shuffle regression; portable scenarios run separately")
	}
	cryptotest.SetGlobalRandom(t, 1)
	oracle := scenarioOracle(t)
	buffer := newScenarioTraceBuffer()
	leaf, err := execution.NewCode(scenarioARMContractLeaf(), execution.CodeOptions{ABI: abi.C}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer leaf.Close()
	address, err := leaf.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	effect, err := compile.PreflightCall(abi.CallSpec{Architecture: "arm64", Kind: abi.FunctionCall, ABI: abi.C, Signature: knownCallSignature})
	if err != nil {
		t.Fatal(err)
	}
	effect.ClobberedRegisters = []string{"X0"}
	effect.ClobberedFPRegisters = nil
	effect.FlagsClobbered = false
	effect.MayReadMemory, effect.MayWriteMemory = false, true
	first, last := scenarioSeedRange("SCENARIO_KNOWN_SEEDS", 0, 17)
	programs, units, executions, calls := 0, 0, 0, 0
	for _, pressure := range [][2]int{{12, 16}, {20, 24}} {
		for seed := first; seed < last; seed++ {
			program, err := scenarioKnownCallProgram(seed, pressure[0], pressure[1], effect)
			if err != nil {
				t.Fatal(err)
			}
			programs++
			for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
				for _, hard := range []bool{false, true} {
					cryptotest.SetGlobalRandom(t, uint64(seed)^uint64(pressure[0])<<32^uint64(pressure[1])<<16^uint64(tier)<<8^1)
					target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Harden: hard, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
					if err != nil {
						t.Fatalf("pressure%v seed%d tier%d hard%v Lower: %v", pressure, seed, tier, hard, err)
					}
					template, err := unit.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := template.Bind(execution.Symbols{"scenario.known": uint64(address)})
					if err != nil {
						t.Fatal(err)
					}
					units++
					for i, tail := range [][5]uint64{{31, 47, 59, 67, 1}, {83, 79, 73, 71, 1}} {
						input := []uint64{uint64(buffer.ptr), tail[0], tail[1], tail[2], tail[3], tail[4]}
						var expected []scenarioCall
						buffer.reset()
						want, err := irinterp.Run(program, input, &irinterp.Options{MaxSteps: 100000, Symbols: map[string]uint64{"scenario.known": uint64(address)}, Call: func(call irinterp.Call) (uint64, error) {
							if call.Op != ir.OpCallC || call.Target != uint64(address) || len(call.Args) != 8 {
								return 0, fmt.Errorf("unexpected known call: %+v", call)
							}
							expected = append(expected, scenarioCall{Target: 1, Args: append([]uint64(nil), call.Args...)})
							binary.LittleEndian.PutUint32(buffer.data, 1)
							hash := call.Args[0]
							for j, arg := range call.Args[1:] {
								hash = bits.RotateLeft64(hash^arg, -(14 + j))
							}
							return hash, nil
						}})
						if err != nil {
							code.Close()
							t.Fatal(err)
						}
						buffer.reset()
						lo, hi, err := code.CallPair(execution.Words(buffer.ptr, uint32(tail[0]), uint32(tail[1]), uint32(tail[2]), uint32(tail[3]), uint32(tail[4]))...)
						runtime.KeepAlive(buffer)
						actual, traceErr := buffer.entries()
						if traceErr == nil {
							traceErr = compareScenarioTrace(expected, actual)
						}
						executions++
						calls += len(expected)
						if err != nil || oracle != "result" && traceErr != nil || oracle != "trace" && !want.Matches(uint64(lo), uint64(hi)) {
							code.Close()
							t.Fatalf("pressure%v seed%d tier%d hard%v input%d: got%x:%x want%v call%v trace%v", pressure, seed, tier, hard, i, hi, lo, want, err, traceErr)
						}
					}
					code.Close()
				}
			}
		}
	}
	t.Logf("known-callee programs%d units%d executions%d calls%d", programs, units, executions, calls)
}

func scenarioKnownCallProgram(seed int64, variables, liveCount int, effect abi.CallEffect) (*ir.SealedProgram, error) {
	b := n.NewBuilder()
	ctx, y, z := b.ParamNative(), b.ParamBits(32), b.ParamBits(32)
	u, v := b.ParamBits(32), b.ParamBits(32)
	b.ParamBits(32)
	inputs := []n.Value{b.CastNative(y), b.CastNative(z), b.CastNative(u), b.CastNative(v)}
	vars := make([]n.Var, 0, variables)
	for i := 0; i < variables; i++ {
		vars = append(vars, b.Var(b.Add(inputs[i%4], b.ConstNative(uint64(i+1)))))
	}
	head, done := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.CompareImmediate(b.Load32(ctx), ir.BranchNotEqual, 0), done)
	live := make([]n.Value, liveCount)
	for i := range live {
		live[i] = b.Add(b.Mul(b.Get(vars[i%variables]), b.ConstNative(uint64(3+2*i))), b.ConstNative(uint64(17+19*i)))
	}
	materialized := b.Get(vars[0])
	for _, value := range live {
		materialized = b.Xor(materialized, value)
	}
	b.Set(vars[0], materialized)
	order := rand.New(rand.NewSource(seed)).Perm(len(live))
	args := []n.Value{ctx}
	for i := 0; i < 5; i++ {
		args = append(args, live[order[i]])
	}
	args = append(args, b.ConstNative(8), b.ConstNative(1))
	result := b.CallWithEffect(b.Symbol("scenario.known"), effect, args...)[0]
	// Keep every snapshot needed in this block after the shuffle, rather than
	// merely exporting its pre-call value to a successor's storage.
	for _, value := range live {
		result = b.Xor(result, value)
	}
	b.Set(vars[0], b.Add(result, b.Get(vars[0])))
	for i, variable := range vars {
		b.Set(variable, b.Add(b.Get(variable), b.ConstNative(uint64(i+1))))
	}
	b.Jump(head)
	b.Bind(done)
	sum := b.Get(vars[0])
	for _, variable := range vars[1:] {
		sum = b.Add(sum, b.Get(variable))
	}
	b.Return(b.CastUnsigned(sum, 32))
	return b.Finish()
}

func scenarioARMContractLeaf() []byte {
	words := []uint32{0xf9000007, 0xf9000407, 0xf9000806} // count1, target1, argc8
	for r := 0; r < 8; r++ {
		words = append(words, 0xf9000000|uint32(3+r)<<10|uint32(r)) // STR Xr,[X0,#24+8*r]
	}
	for r := 1; r < 8; r++ {
		words = append(words, 0xca000000|uint32(r)<<16, 0x93c00000|uint32(13+r)<<10) // EOR; ROR X0
	}
	words = append(words, 0xd65f03c0) // RET
	code := make([]byte, 4*len(words))
	for i, word := range words {
		binary.LittleEndian.PutUint32(code[i*4:], word)
	}
	return code
}

// knownCallSignature is the known callee's eight native words and its
// native result.
var knownCallSignature = func() abi.Signature {
	sig := abi.Signature{Params: make([]abi.Word, 8), Results: []abi.Word{{Bits: abi.NativeWidth}}}
	for i := range sig.Params {
		sig.Params[i] = abi.Word{Bits: abi.NativeWidth}
	}
	return sig
}()
