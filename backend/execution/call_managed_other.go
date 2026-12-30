//go:build (!linux && !(darwin && arm64)) || (!arm64 && !amd64 && !riscv64 && !loong64)

package execution

import "github.com/nyanjit/nyanjit/backend/abi"

// callManagedEntry enters Go-managed code through the ordinary trampolines,
// which already follow Go's frame convention on these targets and hold its
// split prologue's spill area: ppc64le's frames keep 64 bytes above the
// fixed frame, and 386 passes no argument in registers.
func callManagedEntry(pair bool, flavor abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr, words int) (uintptr, uintptr) {
	if pair {
		return callPair(address, args, workspace)
	}
	return callWithABIArity(flavor, address, args, workspace, words)
}
