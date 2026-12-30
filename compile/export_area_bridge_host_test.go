//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile

// Area bridge buffer events (c_area_bridge.go), for tests.
const (
	AreaFresh    = int(areaFresh)
	AreaPooled   = int(areaPooled)
	AreaReturned = int(areaReturned)
)

// SetAreaBridgeHook observes the area bridge's buffers for the rest of t.
// Tests that use it must not run in parallel.
func SetAreaBridgeHook(t interface{ Cleanup(func()) }, hook func(event int, buffer []byte)) {
	old := areaBridgeHook
	areaBridgeHook = func(event areaBridgeEvent, buffer []byte) { hook(int(event), buffer) }
	t.Cleanup(func() { areaBridgeHook = old })
}
