//go:build linux && loong64

package execution

import "github.com/moriyoshi/nyanjit/backend/abi"

func callFloat(block *floatCall, workspace uintptr)
func callFloatManaged(block *floatCall, workspace uintptr)
func floatForeignEntry() uintptr

var floatForeignAddress = floatForeignEntry()

// enterFloat uses one trampoline per entry kind: the first eight integer and FP argument
// registers coincide for C and Go ABIInternal.
func enterFloat(_ *floatPlan, managed bool, _ abi.Flavor, block *floatCall, workspace uintptr) {
	if managed && splitPrologues {
		callFloatManaged(block, workspace)
		return
	}
	callFloat(block, workspace)
}
