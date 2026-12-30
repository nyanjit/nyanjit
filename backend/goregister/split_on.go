//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)) && go1.26 && !go1.28 && !nyanjit_no_split_prologue

package goregister

// splitPrologues reports that Splittable frames register: the split
// prologue's protocol (g.stackguard0's offset, Go's 800-byte nosplit
// allowance, runtime.morestack_noctxt's link convention and the spill area)
// is verified for Go 1.26 and 1.27 (verifiedLayout). To support another
// release, check those against its runtime and widen this file's go1.N
// constraints and the negated ones of split_off.go together.
const splitPrologues = true
