//go:build linux && amd64

package execution

import (
	"syscall"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// makeExecutable seals mem read-only and executable after its first n bytes
// were written.
func makeExecutable(mem []byte, _ int) error {
	return syscall.Mprotect(mem, syscall.PROT_READ|syscall.PROT_EXEC)
}

func entry(mem []byte) uintptr { return uintptr(unsafe.Pointer(&mem[0])) }

//go:noescape
func call(address uintptr, args *ArgumentWords, workspace uintptr) uintptr

//go:noescape
func callPair(address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr)

//go:noescape
func callGo(address uintptr, args *ArgumentWords, workspace uintptr) uintptr
func callWithABI(flavor abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr) {
	if flavor == abi.Go {
		return callGo(address, args, workspace), 0
	}
	return call(address, args, workspace), 0
}
func callWithABIArity(flavor abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr, _ int) (uintptr, uintptr) {
	return callWithABI(flavor, address, args, workspace)
}

//go:noescape
func callGoManaged(address uintptr, args *ArgumentWords, workspace uintptr) uintptr

//go:noescape
func callManaged(address uintptr, args *ArgumentWords, workspace uintptr) (uintptr, uintptr)

// callManagedEntry enters Go-managed code through the trampolines with a
// spill area for its split prologue.
func callManagedEntry(pair bool, flavor abi.Flavor, address uintptr, args *ArgumentWords, workspace uintptr, words int) (uintptr, uintptr) {
	if !splitPrologues {
		// The trampolines of code without split prologues.
		if pair {
			return callPair(address, args, workspace)
		}
		return callWithABIArity(flavor, address, args, workspace, words)
	}
	if flavor == abi.Go {
		return callGoManaged(address, args, workspace), 0
	}
	lo, hi := callManaged(address, args, workspace)
	if !pair {
		hi = 0
	}
	return lo, hi
}
