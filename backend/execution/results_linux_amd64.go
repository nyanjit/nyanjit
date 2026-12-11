//go:build linux && amd64

package execution

//go:noescape
func callGoResults(block *multiCall, workspace uintptr)

//go:noescape
func callGoResultsManaged(block *multiCall, workspace uintptr)

// enterResults enters a Go entry of several results, with a spill area for
// the split prologue of Go-managed code.
func enterResults(managed bool, block *multiCall, workspace uintptr) {
	if managed && splitPrologues {
		callGoResultsManaged(block, workspace)
		return
	}
	callGoResults(block, workspace)
}
