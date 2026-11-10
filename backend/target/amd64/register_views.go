package amd64

type registerField uint8

const (
	gp64 registerField = iota
	gp32
	gp16
	gp8
	gp8rex
	xmm
	registerFieldCount
)

// gp8 addresses the four low bytes; the remaining byte codes are overlays.
const lowByteRegisters = 4

type registerView struct {
	file, index, offset uint8
	name                spellingSpan
	valid               bool
}

var registerViews = func() (t [registerFieldCount][16]registerView) {
	names64 := registerSpellings[spellingGP64:]
	names32 := registerSpellings[spellingGP32:]
	names16 := registerSpellings[spellingGP16:]
	bytes := registerSpellings[spellingGP8:]
	for f := gp64; f < registerFieldCount; f++ {
		for n := range 16 {
			v := registerView{index: uint8(n), valid: n < 16}
			switch f {
			case gp64:
				v.name = names64[n]
			case gp32:
				v.name = names32[n]
			case gp16:
				v.name = names16[n]
			case gp8:
				v.name = bytes[n]
				v.valid = n < lowByteRegisters
				if n >= 4 && n < 8 {
					v.name = registerSpellings[spellingHigh8+n-4]
					v.index = uint8(n - 4)
					v.offset = 8
				}
			case gp8rex:
				v.name = bytes[n]
				v.valid = n < 16
			case xmm:
				v.file = 1
				v.name = registerSpellings[spellingXMM+n]
			}
			t[f][n] = v
		}
	}
	return
}()

func validRegister(f registerField, n uint32) bool {
	if f == gp8 {
		return n < lowByteRegisters
	}
	return n < uint32(len(registerViews[f])) && registerViews[f][n].valid
}
func registerName(f registerField, n uint32) string {
	if n >= 16 {
		return ""
	}
	return registerViews[f][n].name.text()
}

func registerNamesFor(f registerField) (names [16]string) {
	for n := range names {
		names[n] = registerViews[f][n].name.text()
	}
	return
}
func byteNeedsREX(n uint8) bool {
	return n >= lowByteRegisters && n < uint8(len(registerViews[gp8rex]))
}
