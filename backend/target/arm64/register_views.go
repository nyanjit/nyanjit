package arm64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

// registerField describes what an encoded operand addresses. SP and ZR are
// distinct storage even though both use number 31 in different fields.
type registerField uint8

const (
	xn registerField = iota
	xnOrSP
	xnOrZR
	sd
	vq
	registerFieldCount
)

// Number 31 overlays SP/ZR; xn contains the ordinary registers before it.
const (
	overlaidGPRegister  = 31
	ordinaryGPRegisters = overlaidGPRegister
)

type registerView struct {
	file, index uint8
	name        spellingSpan
	valid       bool
}

var registerViews = func() (t [registerFieldCount][4][32]registerView) {
	for f := xn; f < registerFieldCount; f++ {
		for w := range 4 {
			for n := range 32 {
				v := registerView{index: uint8(n), valid: true}
				switch f {
				case xn, xnOrSP, xnOrZR:
					family := spellingX
					if w == 1 {
						family = spellingW
					}
					v.name = registerSpellings[family+n]
					if n == overlaidGPRegister {
						switch f {
						case xn:
							v.valid = false
						case xnOrSP:
							v.file = 2
							v.index = 0
							v.name = registerSpellings[spellingSP]
							if w == 1 {
								v.name = registerSpellings[spellingWSP]
							}
						case xnOrZR:
							v.file = 3
							v.index = 0
							v.name = registerSpellings[spellingXZR]
							if w == 1 {
								v.name = registerSpellings[spellingWZR]
							}
						}
					}
				case sd:
					v.file = 1
					v.name = registerSpellings[spellingD+n]
					if w == 1 {
						v.name = registerSpellings[spellingS+n]
					}
				case vq:
					v.file = 1
					v.name = registerSpellings[spellingV+n]
					if w == 3 {
						v.name = registerSpellings[spellingQ+n]
					}
				}
				t[f][w][n] = v
			}
		}
	}
	return
}()

func registerWidth(width uint8) int {
	switch width {
	case 32:
		return 1
	case 64:
		return 2
	case 128:
		return 3
	}
	return 0
}
func registerName(field registerField, number uint32, width uint8) string {
	if number >= 32 {
		return ""
	}
	return registerViews[field][registerWidth(width)][number].name.text()
}

// Prefixes select a view, never construct a name on a query path.
func registerNameFor(prefix string, number uint32) string {
	switch prefix {
	case "X":
		return registerName(xnOrZR, number, 64)
	case "W":
		return registerName(xnOrZR, number, 32)
	case "S":
		return registerName(sd, number, 32)
	case "D":
		return registerName(sd, number, 64)
	case "Q":
		return registerName(vq, number, 128)
	case "V":
		return registerName(vq, number, 0)
	}
	return ""
}
func validRegister(field registerField, number uint32) bool {
	if field == xn {
		return number < ordinaryGPRegisters
	}
	return number < uint32(len(registerViews[field][0])) && registerViews[field][0][number].valid
}

// The error is shared by all strict GP fields, including the sizing validator.
// Construct it once, keeping rejected size queries allocation-free too.
var overlaidXN = fmt.Errorf("%w: overlaid register 31 in xn field", machine.ErrInvalidInstruction)

func (e *ByteAssembler) requireRegister(field registerField, r uint32) bool {
	if !validRegister(field, r) && r == overlaidGPRegister && e.err == nil {
		e.err = overlaidXN
	}
	return e.require(validRegister(field, r))
}
