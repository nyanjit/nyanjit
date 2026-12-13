//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

import "fmt"

func foreignSupported() bool { return runtimeIsCgo }

func foreignUnavailable() error {
	return fmt.Errorf("no C-call runtime (CGO_ENABLED=0 with nyanjit_no_fakecgo and no other provider): %w", ErrUnsupported)
}
