package compile_test

import "runtime"

// nativeHost reports whether this host runs generated code: Linux, and
// darwin on arm64 (the rule of compile's host gate).
func nativeHost() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "darwin" && runtime.GOARCH == "arm64"
}
