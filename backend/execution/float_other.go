//go:build !linux || (!amd64 && !arm64 && !386 && !riscv64 && !ppc64le && !loong64)

package execution

import "github.com/nyanjit/nyanjit/backend/abi"

// No float-passing boundary exists here. NewCode rejects such entries
// first: on darwin/arm64 by hostEntryError, elsewhere because the host has
// no native execution.
func enterFloat(*floatPlan, bool, abi.Flavor, *floatCall, uintptr) { panic(ErrUnsupported) }
func enterForeignFloat(*floatCall)                                 { panic(ErrUnsupported) }
