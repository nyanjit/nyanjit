//go:build !(linux && (amd64 || arm64 || riscv64 || ppc64le || loong64)) && !(darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package compile

func cCallAreaBridgeAddress() uintptr { return 0 }
