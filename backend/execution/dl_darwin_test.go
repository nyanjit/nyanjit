//go:build darwin && arm64

package execution

import (
	"fmt"
	"unsafe"
)

// dlFind finds a libSystem function for the callback tests with
// dlsym(RTLD_DEFAULT, name).
func dlFind(name string) (uintptr, error) {
	cname := append([]byte(name), 0)
	r, _, _ := syscallSyscall(dlsymTrampoline, uintptr(unsafe.Pointer(&cname[0])), 0, 0)
	if r == 0 {
		return 0, fmt.Errorf("dlsym %s: not found", name)
	}
	return r, nil
}
