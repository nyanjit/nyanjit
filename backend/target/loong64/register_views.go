package loong64

type registerField uint8

const (
	fieldGP registerField = iota
	fieldFP
	fieldVR
	fieldXR
	registerFieldCount
)

type registerView struct {
	file, index uint8
	name        spellingSpan
	valid       bool
}

var registerViews = func() (t [registerFieldCount][32]registerView) {
	families := [...]int{spellingR, spellingF, spellingVR, spellingXR}
	for f := fieldGP; f < registerFieldCount; f++ {
		for n := range 32 {
			v := registerView{index: uint8(n), name: registerSpellings[families[f]+n], valid: true}
			if f != fieldGP {
				v.file = 1
			} else if n == 0 {
				v.file = 2
			}
			t[f][n] = v
		}
	}
	return
}()

func validRegister(f registerField, n uint32) bool { return n < 32 && registerViews[f][n].valid }
func registerName(f registerField, n uint32) string {
	if n >= 32 {
		return ""
	}
	return registerViews[f][n].name.text()
}

// registerSpelling fits in a byte, so retaining it in an interface uses Go's
// scalar boxes rather than allocating a box for a string on every operand.
// The upper bits select the field and the low five bits hold its number.
// GP is field zero. References are constructed after operand validation;
// names are resolved only by plannedText.String, never on the byte path.
type registerSpelling uint8

func (r registerSpelling) name() string {
	f := registerField(r >> 5)
	if f >= registerFieldCount {
		return ""
	}
	return registerName(f, uint32(r&31))
}
