package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestGoTargetCastUsesTargetWidth checks that the CallGo target proof keeps
// a target through a cast to the target's pointer width, not the host's: a
// 32-bit cast keeps a 386 address and truncates a 64-bit one. Before the
// fix, the host's word size decided this, so a 64-bit host refused a 386
// function's cast target and a 386 host accepted a truncated 64-bit one.
func TestGoTargetCastUsesTargetWidth(t *testing.T) {
	sealed, err := ir.Seal(&ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpConst, Bits: 64, Imm: 0x1234},
		{Op: ir.OpCastUnsigned, Bits: 32, A: 0},
		{Op: ir.OpCallGo, Bits: 32, Args: []int{1}},
	}, Result: 2})
	if err != nil {
		t.Fatal(err)
	}
	f := Func{ABI: abi.Go, Context: ContextGoManaged, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}, AssumePointerFree: true}
	for _, ssa := range []bool{false, true} {
		t.Run(map[bool]string{false: "engine", true: "ssa"}[ssa], func(t *testing.T) {
			if ssa {
				WithSSAPipeline(t)
			}
			for _, arch := range []string{"386", "amd64", "arm64", "riscv64", "loong64", "ppc64le"} {
				keeps := arch == "386"
				target, err := NewTarget(TargetSpec{Architecture: arch})
				if err != nil {
					t.Fatal(err)
				}
				u, err := Lower(target, sealed, f)
				if err != nil {
					t.Fatalf("%s: %v", arch, err)
				}
				var targets []execution.GoCallTarget
				if u.baseline != nil {
					targets, err = u.baseline.managed.targets, u.baseline.managed.err
				} else {
					targets, _, err = callableGoTargets(u.input, targetPointerBits(u.options))
				}
				if keeps != (err == nil) {
					t.Errorf("%s: the proof returned %v", arch, err)
				}
				if keeps && (len(targets) != 1 || targets[0] != (execution.GoCallTarget{Address: 0x1234})) {
					t.Errorf("%s: targets %+v", arch, targets)
				}
			}
		})
	}
}
