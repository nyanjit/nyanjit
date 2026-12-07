package compile_test

import "syscall"

// mmapFixedShared maps size bytes of file descriptor fd, shared and
// writable, at address, replacing what is mapped there.
func mmapFixedShared(address uintptr, size int, fd int) error {
	_, _, errno := syscall.Syscall6(syscall.SYS_MMAP2, address, uintptr(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED|syscall.MAP_FIXED, uintptr(fd), 0)
	if errno != 0 {
		return errno
	}
	return nil
}
