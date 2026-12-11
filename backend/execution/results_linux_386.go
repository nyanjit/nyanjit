//go:build linux && 386

package execution

//go:noescape
func callGo386Results(block *multiCall, workspace uintptr)

// enterResults enters a Go entry of several results; 386 passes no argument
// in registers, so one trampoline serves Go-managed code too.
func enterResults(_ bool, block *multiCall, workspace uintptr) {
	callGo386Results(block, workspace)
}
