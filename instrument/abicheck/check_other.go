//go:build !((linux && (386 || amd64 || arm64 || ppc64le || riscv64 || loong64)) || (darwin && arm64))

package abicheck

import "github.com/nyanjit/nyanjit/backend/execution"

func checkPreserved(*execution.Template, []uintptr) (Result, error) { return Result{}, ErrUnsupported }
