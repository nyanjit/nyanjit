//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)) && !(go1.26 && !go1.28 && !nyanjit_no_split_prologue)

package goregister

// splitPrologues reports that this Go release has no verified split
// prologue protocol (split_on.go): Splittable frames are unsupported.
const splitPrologues = false
