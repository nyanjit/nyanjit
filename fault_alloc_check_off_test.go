//go:build !nyanjit_alloc_check

package nyanjit

// faultAllocationCheck: the allocation-check build, whose engine splits
// vector accesses.
const faultAllocationCheck = false
