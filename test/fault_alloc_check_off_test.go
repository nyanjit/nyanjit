//go:build !nyanjit_alloc_check

package test

// faultAllocationCheck: the allocation-check build, whose engine splits
// vector accesses.
const faultAllocationCheck = false
