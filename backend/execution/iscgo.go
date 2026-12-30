//go:build ((cgo || nyanjit_no_fakecgo) && linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (cgo && darwin && arm64)

package execution

import _ "unsafe"

//go:linkname runtimeIsCgo runtime.iscgo
var runtimeIsCgo bool
