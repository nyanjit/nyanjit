//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package goregister

import (
	"bytes"
	"encoding/binary"
)

// splitCheck is a decoded stack check: the largest frame it covers (Imm, or
// 128 for the form that compares SP itself), its length in bytes and the
// targets of its branches to the slow path, as offsets in the code.
type splitCheck struct {
	covers, length int
	targets        []int
}

// splitCheckCovers decodes the stack check a Splittable function's code
// begins with (machine.OpStackCheck, as each target's FORMS.md lists it) and
// returns the largest frame it covers. ok is false when code does not begin
// with a complete stack check of architecture's forms, or a branch of it
// does not reach past the check into code, where its slow path lies.
func splitCheckCovers(architecture string, code []byte) (covers int, ok bool) {
	check, ok := decodeSplitCheck(architecture, code)
	if !ok {
		return 0, false
	}
	for _, target := range check.targets {
		if target <= check.length || target >= len(code) {
			return 0, false
		}
	}
	return check.covers, true
}

func decodeSplitCheck(architecture string, code []byte) (splitCheck, bool) {
	switch architecture {
	case "amd64":
		return x86SplitCheck(code, nil, []byte{0x49, 0x3b, 0x66, 0x10, 0x0f, 0x86},
			[]byte{0x4c, 0x8d, 0x9c, 0x24}, []byte{0x4d, 0x3b, 0x5e, 0x10, 0x0f, 0x86},
			[]byte{0x49, 0x89, 0xe3, 0x49, 0x81, 0xeb})
	case "386":
		return x86SplitCheck(code, []byte{0x65, 0x8b, 0x0d, 0, 0, 0, 0, 0x8b, 0x49, 0xfc}, []byte{0x3b, 0x61, 0x08, 0x0f, 0x86},
			[]byte{0x8d, 0x84, 0x24}, []byte{0x3b, 0x41, 0x08, 0x0f, 0x86},
			[]byte{0x89, 0xe0, 0x2d})
	}
	words := make([]uint32, min(len(code)/4, 9))
	for i := range words {
		words[i] = binary.LittleEndian.Uint32(code[4*i:])
	}
	match := func(want ...uint32) bool {
		if len(words) < len(want) {
			return false
		}
		for i, w := range want {
			if w != 0 && words[i] != w {
				return false
			}
		}
		return true
	}
	// done returns the check of n words whose branches to the slow path
	// are the words at branches, with offsets decoded by offset.
	done := func(covers, n int, offset func(uint32) int, branches ...int) (splitCheck, bool) {
		check := splitCheck{covers: covers, length: 4 * n}
		for _, i := range branches {
			check.targets = append(check.targets, 4*i+offset(words[i]))
		}
		return check, true
	}
	sext := func(v uint32, bits uint) int { return int(int32(v<<(32-bits)) >> (32 - bits)) }
	switch architecture {
	case "arm64":
		const guard, bls, blo, conditionMask = 0xf9400b90, 0x54000009, 0x54000003, 0xff00001f
		offset := func(w uint32) int { return 4 * sext(w>>5&0x7ffff, 19) }
		switch {
		case match(guard, 0xeb3063ff) && len(words) > 2 && words[2]&conditionMask == bls:
			return done(128, 3, offset, 2)
		case match(guard, 0, 0xeb10023f) && words[1]&0xffc003ff == 0xd10003f1 && len(words) > 3 && words[3]&conditionMask == bls:
			return done(int(words[1]>>10&0xfff)+128, 4, offset, 3)
		case match(guard, 0, 0, 0xeb3163f1, 0, 0xeb10023f) && words[1]&0xffe0001f == 0xd2800011 && words[2]&0xffe0001f == 0xf2a00011 &&
			words[4]&conditionMask == blo && len(words) > 6 && words[6]&conditionMask == bls:
			return done(int(words[1]>>5&0xffff|words[2]>>5&0xffff<<16)+128, 7, offset, 4, 6)
		}
	case "riscv64":
		const guard, skip6to2, skip6to7, skip2to7 = 0x010db303, 0x00236463, 0x00736463, 0x00716463
		jump := func(i int) bool { return len(words) > i && words[i]&0xfff == 0x06f }
		offset := func(w uint32) int {
			return sext(w>>31<<20|w>>21&0x3ff<<1|w>>20&1<<11|w>>12&0xff<<12, 21)
		}
		switch {
		case match(guard, skip6to2) && jump(2):
			return done(128, 3, offset, 2)
		case match(guard, 0, skip6to7) && words[1]&0xfffff == 0x10393 && jump(3):
			return done(int(-(int32(words[1])>>20))+128, 4, offset, 3)
		case match(guard, 0, 0, 0x407103b3, skip2to7, skip6to7) && words[1]&0xfff == 0x3b7 && words[2]&0xfffff == 0x38393 && jump(6):
			return done(int(int32(words[1])>>12<<12+int32(words[2])>>20)+128, 7, offset, 6)
		}
	case "loong64":
		const guard, sltuGuardSP, sltuGuardX = 0x28c042cc, 0x00128d8c, 0x0012b58c
		branch := func(i int, op uint32) bool { return len(words) > i && words[i]>>26 == op && words[i]>>5&31 == 12 }
		offset := func(w uint32) int { return 4 * sext(w&31<<16|w>>10&0xffff, 21) }
		switch {
		case match(guard, sltuGuardSP) && branch(2, 0x10):
			return done(128, 3, offset, 2)
		case match(guard, 0, sltuGuardX) && words[1]&0xffc003ff == 0x02c0006d && branch(3, 0x10):
			return done(int(-(int32(words[1]<<10)>>20))+128, 4, offset, 3)
		case match(0, 0, 0x0011b46d, 0x0012b46c, 0, guard, sltuGuardX) && words[0]&0xfe00001f == 0x1400000d &&
			words[1]&0xffc003ff == 0x038001ad && branch(4, 0x11) && branch(7, 0x10):
			return done(int(int32(words[0]<<7)>>12<<12|int32(words[1]>>10&0xfff))+128, 8, offset, 4, 7)
		}
	case "ppc64le":
		const guard, cmpGuardSP, cmpGuardX, skip = 0xe97e0010, 0x7c2b0840, 0x7c2b6040, 0x41800008
		jump := func(i int) bool { return len(words) > i && words[i]>>26 == 18 && words[i]&3 == 0 }
		offset := func(w uint32) int { return sext(w&0x03fffffc, 26) }
		switch {
		case match(guard, cmpGuardSP, skip) && jump(3):
			return done(128, 4, offset, 3)
		case match(guard, 0, cmpGuardX, skip) && words[1]&0xffff0000 == 0x39810000 && jump(4):
			return done(int(-int16(words[1]))+128, 5, offset, 4)
		case match(0, 0, 0x7c216040, 0x41800014, 0x7d8c0850, guard, cmpGuardX, skip) && words[0]&0xffff0000 == 0x3d800000 &&
			words[1]&0xffff0000 == 0x618c0000 && jump(8):
			return done(int(words[0]&0xffff<<16|words[1]&0xffff)+128, 9, offset, 8)
		}
	}
	return splitCheck{}, false
}

// x86SplitCheck decodes an amd64 or 386 stack check: an optional g load
// (prefix), then the small form (small and a JBE), the medium one (an
// address of SP-x with a disp32, then compare and JBE), or the large one (SP
// less an imm32, a JB, then compare and JBE). Each branch has a rel32.
func x86SplitCheck(code, prefix, small, mediumLoad, compare, largeSub []byte) (splitCheck, bool) {
	if !bytes.HasPrefix(code, prefix) {
		return splitCheck{}, false
	}
	at := len(prefix)
	rest := func() []byte { return code[at:] }
	var check splitCheck
	// branch reads the rel32 of a branch whose opcode bytes end at at.
	branch := func() bool {
		if len(code) < at+4 {
			return false
		}
		at += 4
		check.targets = append(check.targets, at+int(int32(binary.LittleEndian.Uint32(code[at-4:]))))
		return true
	}
	imm32 := func() (int32, bool) {
		if len(code) < at+4 {
			return 0, false
		}
		at += 4
		return int32(binary.LittleEndian.Uint32(code[at-4:])), true
	}
	switch {
	case bytes.HasPrefix(rest(), small):
		at += len(small)
		check.covers = 128
	case bytes.HasPrefix(rest(), mediumLoad):
		at += len(mediumLoad)
		x, ok := imm32()
		if !ok || !bytes.HasPrefix(rest(), compare) {
			return splitCheck{}, false
		}
		at += len(compare)
		check.covers = int(-x) + 128
	case bytes.HasPrefix(rest(), largeSub):
		at += len(largeSub)
		x, ok := imm32()
		if !ok || !bytes.HasPrefix(rest(), []byte{0x0f, 0x82}) {
			return splitCheck{}, false
		}
		at += 2
		if !branch() || !bytes.HasPrefix(rest(), compare) {
			return splitCheck{}, false
		}
		at += len(compare)
		check.covers = int(x) + 128
	default:
		return splitCheck{}, false
	}
	if !branch() {
		return splitCheck{}, false
	}
	check.length = at
	return check, true
}
