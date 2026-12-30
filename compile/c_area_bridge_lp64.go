//go:build (linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)) || (darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package compile

import (
	"reflect"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/execution"
)

// cCallAreaBridgeAddress returns the area bridge's Go ABI entry
// (stack_bridge.go).
func cCallAreaBridgeAddress() uintptr { return cCallAreaBridgeEntry }

var cCallAreaBridgeEntry = reflect.ValueOf(cCallAreaBridge).Pointer()

// cCallAreaBridge makes the C call whose record follows the areas at
// region, with the areas copied (stack_bridge.go). region is a typed
// pointer so that the runtime adjusts it whenever it moves the stack.
func cCallAreaBridge(region unsafe.Pointer, layout uintptr) uintptr {
	var c areaCall
	var words [16]uintptr
	callee, n := c.enter(region, uint64(layout), words[:])
	result := execution.CallForeign(callee, words[:n])
	c.leave(region)
	return result
}
