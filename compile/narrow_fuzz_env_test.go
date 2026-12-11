//go:build linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)

package compile_test

import "os"

func getenv(name string) string { return os.Getenv(name) }
