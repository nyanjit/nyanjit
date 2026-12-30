//go:build !(linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) && !(darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package compile

import "fmt"

func cCallBridgeAddress(int) uintptr { return 0 }

// cBridgeUnavailable is why a Go-managed C call has no gateway here: no
// runtime.cgocall to make it with, as on darwin built with
// nyanjit_no_fakecgo and without cgo, whose libSystem call path has no
// callbacks, or no native execution at all.
var cBridgeUnavailable = fmt.Errorf("Go-managed C calls without a cgo runtime: %w", ErrUnsupported)
