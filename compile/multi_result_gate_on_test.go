//go:build go1.27 && !go1.28 && !nyanjit_no_split_prologue

package compile_test

import "github.com/moriyoshi/nyanjit/compile"

// Several Go-ABI result words beyond the registers are a backend limit in
// a build that returns several (compile's multipleGoResults).
var (
	mrGateError = compile.ErrBackendLimit
	mrGateText  = "8 result words in a Go-ABI function on amd64"
)
