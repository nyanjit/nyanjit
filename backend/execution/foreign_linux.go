//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

// purego is linked for its internal/fakecgo, which sets runtime.iscgo and
// provides the runtime's cgo hooks in CGO_ENABLED=0 builds (with cgo,
// runtime/cgo does); runtime.cgocall, which every C call and callback needs,
// throws without them.
import _ "github.com/ebitengine/purego"

func foreignSupported() bool { return true }
