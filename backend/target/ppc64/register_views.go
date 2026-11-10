package ppc64

import (
	"fmt"

	"github.com/moriyoshi/nyanjit/backend/machine"
)

type registerField uint8

const (
	gpr registerField = iota
	raZero
	fpr
	vsr
	vr
	registerFieldCount
)

type registerView struct {
	file, index uint8
	name        spellingSpan
	valid       bool
}

var registerViews = func() (t [registerFieldCount][64]registerView) {
	for f := gpr; f < registerFieldCount; f++ {
		for n := range 64 {
			v := registerView{index: uint8(n), valid: n < 32}
			family := spellingR
			switch f {
			case raZero:
				v.valid = n > 0 && n < 32
			case fpr:
				v.file = 1
				family = spellingF
			case vsr:
				v.file = 1
				family = spellingVS
				v.valid = true
			case vr:
				v.file = 1
				v.index = uint8(n + 32)
				family = spellingV
			}
			v.name = registerSpellings[family+n]
			t[f][n] = v
		}
	}
	return
}()

func validRegister(field registerField, n uint32) bool {
	return n < 64 && registerViews[field][n].valid
}
func registerName(field registerField, n uint32) string {
	if n >= 64 {
		return ""
	}
	return registerViews[field][n].name.text()
}

var overlaidRAZero = fmt.Errorf("%w: overlaid register r0 in raZero field", machine.ErrInvalidInstruction)

func requireRA(n uint32) error {
	if n == 0 {
		return overlaidRAZero
	}
	if !validRegister(raZero, n) {
		return machine.ErrUnsupportedOperation
	}
	return nil
}
