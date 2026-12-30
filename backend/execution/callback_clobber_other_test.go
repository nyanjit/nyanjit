//go:build (linux && (amd64 || arm64 || 386 || riscv64 || loong64)) || (darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package execution

var clobberVectorsCode []byte
