package main

type stackCall struct {
	target uintptr
	ints   [8]uintptr
	floats [13]uint64
	nstack uintptr
	ret    [2]uintptr
	fret   uint64
	mode   uintptr
	stack  [64]uintptr
}

func stackCaller(c *stackCall)

func main() { var c stackCall; stackCaller(&c); var r regCheck; regChecker(&r); clobberFP() }

// regCheck: sentinel values are loaded into every callee-saved register, the
// target is called with arg in the first argument register, and the
// registers are stored back to after.
type regCheck struct {
	hdr    [32]uint64 // 0 target, 1 arg, 2 result
	sent   [64]uint64
	after  [64]uint64
	vsent  [32]uint64
	vafter [32]uint64
}

func regChecker(c *regCheck)

func clobberFP()
