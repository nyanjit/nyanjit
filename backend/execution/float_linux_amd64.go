//go:build linux && amd64

package execution

import "github.com/moriyoshi/nyanjit/backend/abi"

func callFloat(block *floatCall, workspace uintptr)
func callGoFloat(block *floatCall, workspace uintptr)
func callFloatManaged(block *floatCall, workspace uintptr)
func callGoFloatManaged(block *floatCall, workspace uintptr)
func floatForeignEntry() uintptr

var floatForeignAddress = floatForeignEntry()

// enterFloat chooses the integer register order of the entry's convention,
// and for Go-managed code a trampoline with a spill area; all load
// XMM0–XMM7.
func enterFloat(_ *floatPlan, managed bool, flavor abi.Flavor, block *floatCall, workspace uintptr) {
	if managed && splitPrologues {
		if flavor == abi.Go {
			callGoFloatManaged(block, workspace)
			return
		}
		callFloatManaged(block, workspace)
		return
	}
	if flavor == abi.Go {
		callGoFloat(block, workspace)
		return
	}
	callFloat(block, workspace)
}
