//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile_test

import (
	"runtime"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

// Shared by managed execution tests and lowering-only contract tests. Keep
// these function descriptions available when runtime registration is disabled.
func managedFuncs() map[string]compile.Func {
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}
	if runtime.GOARCH == "386" {
		stack.BytesAvailable = 240
	}
	cStack := stack
	if runtime.GOARCH == "ppc64le" && compile.SplitPrologues {
		// A ppc64le C entry that calls saves every nonvolatile register,
		// which takes over 640 bytes; its split prologue allows the frame.
		cStack.BytesAvailable = 4096
	}
	return map[string]compile.Func{
		"C":  {ABI: abi.C, Context: compile.ContextGoManaged, Stack: cStack, AssumePointerFree: true},
		"Go": {ABI: abi.Go, Context: compile.ContextGoManaged, Stack: stack, AssumePointerFree: true},
	}
}
