//go:build (linux && (386 || amd64 || arm64 || ppc64le || riscv64 || loong64)) || (darwin && arm64)

// Package savedprobe calls a C function from an assembly caller that seeds
// every register the C ABI preserves with a sentinel and reads them back
// after the call. Unlike instrument/abicheck, the callee may call out and
// build a frame of a few KiB: the caller runs on the goroutine stack, which
// the test grows beforehand.
package savedprobe

// Register is one register of a target's file. A seeded register occupies
// one slot: its sentinel goes in and its value after the call comes out. A
// recorded register (SP, g and fixed pointers, which cannot hold a
// sentinel) occupies two: its values before and after the call. Seeded
// registers precede recorded ones, in the assembly caller's slot order.
type Register struct {
	Name     string
	Float    bool
	Recorded bool
	// Fixed marks a register no C function may write (SP, the TOC, the
	// thread and global pointers).
	Fixed bool
}

// File is the memory the assembly caller reads and writes.
type File [slots]uintptr

// Call calls the C function entry(arg) with every seeded register of
// Registers loaded from regs, stores their values after the call back into
// regs, records the others before and after, and returns the result word.
func Call(entry, arg uintptr, regs *File) uintptr

// Seeds returns a register file with a distinct sentinel in every seeded
// slot.
func Seeds() File {
	var file File
	for slot, reg := range Registers {
		if reg.Recorded {
			break
		}
		s := uint64(slot+1) * 0x0101_0101_0101
		if ^uintptr(0)>>32 == 0 {
			file[slot] = uintptr(0xa500_0000 | s&0xff_ffff)
		} else {
			file[slot] = uintptr(0xa5a5<<48 | s)
		}
	}
	return file
}

// Changed lists the registers whose values differ after the call: a
// seeded one that no longer holds its sentinel, a recorded one whose values
// before and after differ.
func Changed(seed, got *File) []string {
	var names []string
	slot := 0
	for _, reg := range Registers {
		changed := got[slot] != seed[slot]
		slot++
		if reg.Recorded {
			changed = got[slot-1] != got[slot]
			slot++
		}
		if changed {
			names = append(names, reg.Name)
		}
	}
	return names
}
