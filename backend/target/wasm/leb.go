package wasm

// paddedSize is the size of a relocated LEB128 field: five bytes, which
// hold any 32-bit value.
const paddedSize = 5

func appendULEB(b []byte, v uint64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v == 0 {
			return append(b, c)
		}
		b = append(b, c|0x80)
	}
}

func appendSLEB(b []byte, v int64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v == 0 && c&0x40 == 0 || v == -1 && c&0x40 != 0 {
			return append(b, c)
		}
		b = append(b, c|0x80)
	}
}

// putPaddedULEB writes v as a five-byte LEB128 u32 at b[0:5].
func putPaddedULEB(b []byte, v uint32) {
	for i := range paddedSize {
		c := byte(v>>(7*i)) & 0x7f
		if i < paddedSize-1 {
			c |= 0x80
		}
		b[i] = c
	}
}

// putPaddedSLEB writes v as a five-byte LEB128 s32 at b[0:5].
func putPaddedSLEB(b []byte, v int32) {
	for i := range paddedSize {
		c := byte(v>>(7*i)) & 0x7f
		if i < paddedSize-1 {
			c |= 0x80
		}
		b[i] = c
	}
}

// appendPadded appends a five-byte LEB128 zero, the field a relocation
// patches.
func appendPadded(b []byte) []byte { return append(b, 0x80, 0x80, 0x80, 0x80, 0) }

// padded reports whether b starts with a five-byte LEB128 field.
func padded(b []byte) bool {
	if len(b) < paddedSize {
		return false
	}
	for i := range paddedSize - 1 {
		if b[i]&0x80 == 0 {
			return false
		}
	}
	return b[paddedSize-1]&0x80 == 0
}

// readULEB decodes a LEB128 u32 at b[at:], returning it and the offset
// after it.
func readULEB(b []byte, at int) (uint32, int, bool) {
	var v uint64
	for shift := 0; shift < 35; shift += 7 {
		if at >= len(b) {
			return 0, 0, false
		}
		c := b[at]
		at++
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			if v > 0xffffffff {
				return 0, 0, false
			}
			return uint32(v), at, true
		}
	}
	return 0, 0, false
}
