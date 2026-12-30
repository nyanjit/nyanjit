//go:build !linux || (!amd64 && !arm64 && !386 && !riscv64 && !ppc64le && !loong64)

package execution

// No boundary for Go entries of several results exists here. NewCode
// rejects such entries first: on darwin/arm64 by hostEntryError, elsewhere
// because the host has no native execution.
func enterResults(bool, *multiCall, uintptr) { panic(ErrUnsupported) }
