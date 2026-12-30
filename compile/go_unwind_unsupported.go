//go:build (!linux || (!arm64 && !amd64 && !386 && !riscv64 && !ppc64le && !loong64)) && !(darwin && arm64)

package compile

func goUnwindFromProgram(physicalProgram, int) (goUnwindInfo, error) {
	return goUnwindInfo{}, ErrUnsupported
}

func goUnwindFor(string, physicalProgram, int) (goUnwindInfo, error) {
	return goUnwindInfo{}, ErrUnsupported
}
