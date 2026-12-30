//go:build !(linux && (386 || amd64 || arm64 || riscv64 || ppc64le || loong64)) && !(darwin && arm64)

package foreign

const wrapSupported = false

func wrapCode(ForeignFunc) ([]byte, int, error) { return nil, 0, nil }
