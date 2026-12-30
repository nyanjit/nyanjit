//go:build linux || darwin

package execution

//go:noescape
func callResults(block *multiCall, workspace uintptr)

//go:noescape
func callResultsManaged(block *multiCall, workspace uintptr)

//go:noescape
func callResultsManagedSplit(block *multiCall, workspace uintptr)

// enterResults enters a Go entry of several results as callManagedEntry
// enters Go-managed code.
func enterResults(managed bool, block *multiCall, workspace uintptr) {
	switch {
	case managed && splitPrologues:
		callResultsManagedSplit(block, workspace)
	case managed:
		callResultsManaged(block, workspace)
	default:
		callResults(block, workspace)
	}
}
