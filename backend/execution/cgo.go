//go:build cgo && ((linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package execution

import _ "runtime/cgo"
