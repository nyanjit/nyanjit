//go:build !linux || (!amd64 && !arm64 && !riscv64 && !ppc64le && !loong64)

package compile

func cCallAreaBridgeAddress() uintptr { return 0 }
