package compile

import "os"

// The Builder fixtures live in compile_test. Keep their opt-in out of
// public APIs, production binaries and the shared target cache.
func init() {
	testARM64SelectReturn = func(e *baselineEngine) {
		if os.Getenv("NYANJIT_TEST_ARM64_SELECT_RETURN") == "1" {
			e.arm64SelectReturn()
		}
	}
}
