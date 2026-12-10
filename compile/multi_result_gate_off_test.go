//go:build !(go1.26 && !go1.28 && !nyanjit_no_split_prologue)

package compile_test

import "github.com/nyanjit/nyanjit/compile"

// A build without several Go-ABI result words refuses them all (compile's
// multipleGoResults).
var (
	mrGateError = compile.ErrUnsupported
	mrGateText  = "several Go-ABI result words need Go 1.26 or 1.27"
)
