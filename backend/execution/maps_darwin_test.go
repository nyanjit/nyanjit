//go:build darwin && arm64

package execution

import (
	"testing"
	"unsafe"
)

// vmRegionBasicInfo64 is vm_region_basic_info_data_64_t, which packs its
// 64-bit offset at 4-byte alignment.
type vmRegionBasicInfo64 struct {
	protection     int32
	maxProtection  int32
	inheritance    uint32
	shared         int32
	reserved       int32
	offset         [8]byte
	behavior       int32
	userWiredCount uint16
	_              [2]byte
}

const (
	vmRegionBasicInfo64Flavor = 9 // VM_REGION_BASIC_INFO_64
	vmRegionBasicInfo64Count  = 9 // VM_REGION_BASIC_INFO_COUNT_64, in 32-bit words
	vmProtRead                = 1
	vmProtWrite               = 2
	vmProtExecute             = 4
)

// readMaps lists the process's regions with mach_vm_region, which on
// darwin takes the place of /proc/self/maps. A region's permissions are
// given in /proc/self/maps's form, with "p" for its sharing.
func readMaps(t testing.TB) []mapsRange {
	t.Helper()
	var ranges []mapsRange
	for address := uint64(1); ; {
		var size uint64
		var info vmRegionBasicInfo64
		count := uint32(vmRegionBasicInfo64Count)
		var object uint32
		args := machVMRegionArgs{address: &address, size: &size, flavor: vmRegionBasicInfo64Flavor, info: unsafe.Pointer(&info), count: &count, object: &object}
		// KERN_INVALID_ADDRESS once no region lies at or above address.
		if kr, _, _ := syscallSyscall(machVMRegionTrampoline, uintptr(unsafe.Pointer(&args)), 0, 0); int32(kr) != 0 {
			break
		}
		perms := []byte("---p")
		if info.protection&vmProtRead != 0 {
			perms[0] = 'r'
		}
		if info.protection&vmProtWrite != 0 {
			perms[1] = 'w'
		}
		if info.protection&vmProtExecute != 0 {
			perms[2] = 'x'
		}
		ranges = append(ranges, mapsRange{address, address + size, string(perms)})
		if address+size <= address {
			break
		}
		address += size
	}
	if len(ranges) == 0 {
		t.Fatal("mach_vm_region found no region")
	}
	return ranges
}
