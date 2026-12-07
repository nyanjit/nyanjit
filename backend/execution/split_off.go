//go:build !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package execution

// splitPrologues reports that Go-managed functions have no split prologue
// in this build (split_go127.go): their Codes keep the pre-split behaviour.
const splitPrologues = false
