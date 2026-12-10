//go:build go1.26 && !go1.28 && !nyanjit_no_split_prologue

package execution

// splitPrologues reports that compile gives Go-managed functions split
// prologues in this build (compile/split_on.go): their Codes become
// CallGo targets and are entered through the managed trampolines with
// spill areas. The go1.N constraints here, in compile and in goregister
// change together.
const splitPrologues = true
