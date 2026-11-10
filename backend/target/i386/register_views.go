package i386

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

type registerField uint8

const (
	gp64 registerField = iota
	gp32
	gp16
	gp8
	gp8rex
	xmmField
	x87st
	registerFieldCount
)

// gp8 addresses the four low bytes; the remaining byte codes are overlays.
const lowByteRegisters = 4

type registerView struct {
	file, index, offset uint8
	name                spellingSpan
	valid               bool
}

var registerViews = func() (t [registerFieldCount][8]registerView) {
	names64 := registerSpellings[spellingGP64:]
	names32 := registerSpellings[spellingGP32:]
	names16 := registerSpellings[spellingGP16:]
	bytes := registerSpellings[spellingGP8:]
	for f := gp64; f < registerFieldCount; f++ {
		for n := range 8 {
			v := registerView{index: uint8(n), valid: n < 8}
			switch f {
			case gp64:
				v.valid = false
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
				v.valid = false
			case xmmField:
				v.file = 1
				v.name = registerSpellings[spellingXMM+n]
			case x87st:
				v.file = 2
				v.name = registerSpellings[spellingST+n]
				v.valid = n < 8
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
	if n >= 8 {
		return ""
	}
	return registerViews[f][n].name.text()
}

func registerNamesFor(f registerField) (names [8]string) {
	for n := range names {
		names[n] = registerViews[f][n].name.text()
	}
	return
}
func byteNeedsREX(n uint8) bool {
	return validRegister(gp8rex, uint32(n)) && !validRegister(gp8, uint32(n))
}

var overlaidGP8 = fmt.Errorf("%w: overlaid register in gp8 field (codes 4-7 select high bytes)", machine.ErrInvalidInstruction)

func (e *ByteAssembler) requireByte(n uint32) bool {
	if n >= 4 && n < 8 && e.err == nil {
		e.err = overlaidGP8
	}
	return e.require(validRegister(gp8, n))
}
