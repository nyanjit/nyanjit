//go:build darwin && arm64

package compile_test

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile/testdata/dlprobe"
)

// dlOpen, dlSym and dlClose stand in for the Linux helpers (dl_linux_test.go)
// on darwin, where libSystem holds the C and math libraries: every name
// opens RTLD_DEFAULT, and dlsym searches every loaded image.
func dlOpen(string) (uintptr, error) { return dlprobe.Default, nil }

func dlSym(handle uintptr, name string) (uintptr, error) {
	cname := append([]byte(name), 0)
	address := execution.CallForeign(dlprobe.Dlsym, execution.Words(handle, &cname[0]))
	if address == 0 {
		return 0, fmt.Errorf("dlsym %s: not found", name)
	}
	return address, nil
}

func dlClose(uintptr) {}
