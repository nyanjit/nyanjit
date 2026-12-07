package compile

// go386Offsets returns the byte offsets of a 386 Go ABI0 frame's words, as
// abi lays them out (abi.ClassifyEntry, abi.PreflightCall): the arguments
// of widths params from 0, each at its natural alignment of at most 4, so
// adjacent 8- and 16-bit words share a stack word; the results of widths
// results from the next 4-byte boundary, one result at the start of the
// 8-byte slot a generated entry writes whole, several each at its natural
// alignment; and the 4-byte aligned end of the frame. It appends to args
// and res.
func go386Offsets(params, results []uint8, args, res []int) ([]int, []int, int) {
	at := 0
	place := func(bits uint8) int {
		size := max(1, int(bits)/8)
		align := min(size, 4)
		at = (at + align - 1) &^ (align - 1)
		off := at
		at += size
		return off
	}
	for _, bits := range params {
		args = append(args, place(bits))
	}
	at = (at + 3) &^ 3
	switch len(results) {
	case 0:
	case 1:
		res = append(res, at)
		at += 8
	default:
		for _, bits := range results {
			res = append(res, place(bits))
		}
	}
	return args, res, (at + 3) &^ 3
}

// go386SharedWord reports whether the narrow word at offset off of width
// bits, among words at offsets offs of widths widths, shares its 4-byte
// stack word with another word, so it cannot be read or written as a whole
// word.
func go386SharedWord(off int, bits uint8, offs []int, widths []uint8) bool {
	if bits >= 32 {
		return false
	}
	if off%4 != 0 {
		return true
	}
	for k, o := range offs {
		if o != off && o/4 == off/4 {
			return true
		}
		_ = widths[k]
	}
	return false
}
