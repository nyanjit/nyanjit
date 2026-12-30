//go:build (!linux && !(darwin && arm64)) || (!amd64 && !arm64 && !386 && !riscv64 && !ppc64le && !loong64)

package execution

// No Go-ABI boundary exists here; NewCode rejects such hosts first.
func enterResults(bool, *multiCall, uintptr) { panic(ErrUnsupported) }
