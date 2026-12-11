//go:build linux && loong64

package execution

//go:noescape
func callResults(block *multiCall, workspace uintptr)

//go:noescape
func callResultsManaged(block *multiCall, workspace uintptr)

// enterResults enters a Go entry of several results, with a spill area for
// the split prologue of Go-managed code.
func enterResults(managed bool, block *multiCall, workspace uintptr) {
	if managed && splitPrologues {
		callResultsManaged(block, workspace)
		return
	}
	callResults(block, workspace)
}
