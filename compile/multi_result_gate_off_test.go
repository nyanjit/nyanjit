//go:build !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package compile_test

import "github.com/moriyoshi/nyanjit/compile"

// A build without several Go-ABI result words refuses them all (compile's
// multipleGoResults).
var (
	mrGateError = compile.ErrUnsupported
	mrGateText  = "Go 1.27"
)
