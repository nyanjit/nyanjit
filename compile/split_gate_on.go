//go:build go1.26 && !go1.28 && !nyanjit_no_split_prologue

package compile

// splitPrologues reports that Go-managed functions get split prologues
// (split_prologue.go). The protocol is verified for Go 1.26 and 1.27; on other
// releases, and with the nyanjit_no_split_prologue tag, Go-managed functions
// keep the behaviour they had without it: no stack check, frames within the
// nosplit allowance (640 bytes, 240 on 386), and no generated CallGo targets.
// The go1.N constraints here, in backend/execution and in
// backend/goregister change together.
const splitPrologues = true

// multipleGoResults reports whether Go-ABI boundaries may have several result
// words: Go's register assignment of results (ABIInternal) is verified for
// the releases that have split prologues, and the same gate keeps other
// releases, and the nyanjit_no_split_prologue tag, at one result word.
const multipleGoResults = true
