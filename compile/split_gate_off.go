//go:build !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package compile

// splitPrologues reports that Go-managed functions have no split prologue
// in this build (split_gate_go127.go).
const splitPrologues = false
