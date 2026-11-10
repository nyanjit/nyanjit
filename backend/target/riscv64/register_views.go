package riscv64

type registerField uint8

const (
	gp registerField = iota
	fp
	registerFieldCount
)

type registerView struct {
	file, index uint8
	name        spellingSpan
	valid       bool
}

var registerViews = func() (t [registerFieldCount][32]registerView) {
	families := [...]int{spellingX, spellingF}
	for f := gp; f < registerFieldCount; f++ {
		for n := range 32 {
			v := registerView{index: uint8(n), name: registerSpellings[families[f]+n], valid: true}
			if f != gp {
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
