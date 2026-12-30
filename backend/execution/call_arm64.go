//go:build linux || darwin

package execution

import (
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

func entry(mem []byte) uintptr { return uintptr(unsafe.Pointer(&mem[0])) }

//go:noescape
func call(address uintptr, args *ArgumentWords, workspace uintptr) uintptr

//go:noescape
func callPair(address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr)
func callWithABI(_ abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr) {
	return call(address, args, workspace), 0
}
func callWithABIArity(flavor abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr, _ int) (uintptr, uintptr) {
	return callWithABI(flavor, address, args, workspace)
}

//go:noescape
func callManaged(address uintptr, args *ArgumentWords, workspace uintptr) uintptr

//go:noescape
func callPairManaged(address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr)

//go:noescape
func callManagedSplit(address uintptr, args *ArgumentWords, workspace uintptr) uintptr

//go:noescape
func callPairManagedSplit(address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr)

// callManagedEntry enters Go-managed code without the gap unmanaged code
// needs, so its frame record is the one Go's stack copy adjusts, and with a
// spill area for its split prologue where it has one.
func callManagedEntry(pair bool, _ abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr, _ int) (uintptr, uintptr) {
	if splitPrologues {
		if pair {
			return callPairManagedSplit(address, args, workspace)
		}
		return callManagedSplit(address, args, workspace), 0
	}
	if pair {
		return callPairManaged(address, args, workspace)
	}
	return callManaged(address, args, workspace), 0
}
