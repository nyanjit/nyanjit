//go:build !(go1.27 && !go1.28 && !nyanjit_no_split_prologue)

package builder

// compileMultiResults reports that this build keeps Go boundaries at one
// result word (compile's multipleGoResults).
const compileMultiResults = false
