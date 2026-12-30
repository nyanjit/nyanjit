//go:build (linux && (arm64 || riscv64 || loong64 || ppc64le)) || (darwin && arm64)

package savedprobe

// ClobberFP overwrites every C-preserved floating-point register with
// the bits of arg and returns arg+1. Call it with the Go ABI only.
func ClobberFP(arg uintptr) uintptr
