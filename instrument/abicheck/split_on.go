//go:build go1.26 && !go1.28 && !nyanjit_no_split_prologue

package abicheck

// Match compile's split-prologue build gate for Go-managed templates.
const splitPrologues = true
