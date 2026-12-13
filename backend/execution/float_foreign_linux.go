//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

import "unsafe"

// enterForeignFloat runs the float-passing shim for block, a pooled heap
// block that does not move, on the system stack through the runtime's C
// call transition.
func enterForeignFloat(block *floatCall) {
	if !foreignSupported() {
		panic(foreignUnavailable())
	}
	runtimeCgocall(floatForeignAddress, unsafe.Pointer(block))
}
