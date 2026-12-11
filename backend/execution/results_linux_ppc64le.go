//go:build linux && ppc64le

package execution

//go:noescape
func callResults(block *multiCall, workspace uintptr)

// enterResults enters a Go entry of several results: ppc64le's frames keep
// the spill area of a split prologue, so one trampoline serves Go-managed
// code too.
func enterResults(_ bool, block *multiCall, workspace uintptr) {
	callResults(block, workspace)
}
