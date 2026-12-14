package compile

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/builder"
)

// All current link-register targets save the link in their platform frame.
// Exercise the allocator fallback separately by modeling a frame that does
// not save it. Inspect physical instructions before target encoding.
func TestCallLinkPreservation(t *testing.T) {
	for _, arch := range []string{"arm64", "loong64", "ppc64le", "riscv64"} {
		for _, mode := range []string{"workspace", "frame", "per-call"} {
			t.Run(arch+"/"+mode, func(t *testing.T) {
				stack := abi.StackPlatform
				if mode == "workspace" {
					stack = abi.StackNoUse
				}
				opts := mustTarget(t, TargetSpec{Architecture: arch}).options(Func{
					ABI: abi.C, Context: ContextExternal,
					Stack: StackPolicy{Practice: stack, BytesAvailable: 4096},
				})
				target := newMachineTarget(opts)
				e := newMachineEmitter(opts).(*physicalEmitter)
				if mode == "per-call" {
					e.linkInFrame = false
				}
				b := builder.NewBuilder()
				callee, x := must(b.Param()), must(b.Param())
				x = must(b.CallC(callee, x))
				mustDo(b.Return(must(b.CallC(callee, x))))
				input, err := inputFromProgram(codegenFinish(t, b), opts)
				if err != nil {
					t.Fatal(err)
				}
				p, err := selectProgram(input.code, input.leaves, input.arity, input.result, target)
				if err != nil {
					t.Fatal(err)
				}
				body, _, _, err := allocateAndEmit(p, target, e)
				if mode == "workspace" {
					if !errors.Is(err, ErrStackRequired) || len(e.machineStream().Instructions()) != 0 {
						t.Fatalf("workspace call must fail before emission, got %v", err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				calls, slot := 0, -1
				called := false
				for _, op := range body.code.decoded() {
					ins := op.ins
					switch ins.Op {
					case pSaveLink:
						if mode != "per-call" || slot >= 0 || ins.Slot < 0 {
							t.Fatalf("unexpected link save at %d", op.pc)
						}
						slot = ins.Slot
					case pCallC:
						if called || (slot >= 0) != (mode == "per-call") {
							t.Fatalf("wrong link state at call at %d", op.pc)
						}
						calls++
						called = slot >= 0
					case pRestoreLink:
						if !called || ins.Slot != slot {
							t.Fatalf("unmatched restore at %d", op.pc)
						}
						slot, called = -1, false
					}
				}
				if calls != 2 || slot >= 0 {
					t.Fatalf("calls=%d, pending link slot=%d", calls, slot)
				}
			})
		}
	}
}
