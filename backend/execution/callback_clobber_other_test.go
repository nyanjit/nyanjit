//go:build linux && (amd64 || arm64 || 386 || riscv64 || loong64)

package execution

var clobberVectorsCode []byte
