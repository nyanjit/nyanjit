//go:build !nyanjit_no_goregister && linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64) && !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package goregister

// splitPrologues reports that this Go release has no verified split
// prologue protocol (split_go127.go): Splittable frames are unsupported.
const splitPrologues = false
