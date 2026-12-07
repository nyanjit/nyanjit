//go:build !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package compile

// splitPrologues reports that Go-managed functions have no split prologue
// in this build (split_gate_go127.go).
const splitPrologues = false

// multipleGoResults reports whether Go-ABI boundaries may have several result
// words: Go's register assignment of results (ABIInternal) is verified for
// the releases that have split prologues, and the same gate keeps other
// releases, and the nyanjit_no_split_prologue tag, at one result word.
const multipleGoResults = false
