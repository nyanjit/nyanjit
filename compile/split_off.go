//go:build !(!nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)) && go1.26 && !go1.28)

package compile

// morestackAddress reports that this build has no verified split prologue
// protocol (split_on.go).
func morestackAddress() (uintptr, error) { return 0, ErrUnsupported }
