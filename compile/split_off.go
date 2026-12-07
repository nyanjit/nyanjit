//go:build !(!nyanjit_no_goregister && linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64) && go1.27 && !go1.28)

package compile

// morestackAddress reports that this build has no verified split prologue
// protocol (split_go127.go).
func morestackAddress() (uintptr, error) { return 0, ErrUnsupported }
