//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)) && go1.26 && !go1.28

package compile

import "github.com/nyanjit/nyanjit/backend/goregister"

// morestackAddress returns the entry of runtime.morestack_noctxt in this
// process. The split prologue's protocol (split_prologue.go) is verified for
// Go 1.26 and 1.27 on the six targets; goregister registers Splittable frames for the
// same releases (backend/goregister/split_on.go), and the go1.N
// constraints here and in split_off.go change with its.
func morestackAddress() (uintptr, error) {
	return goregister.RuntimeEntry("runtime.morestack_noctxt")
}
