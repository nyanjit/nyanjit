package savedprobe

// The System V ABI preserves RBX, RBP and R12–R15. R14 is g.
var Registers = [...]Register{
	{Name: "RBX"}, {Name: "RBP"}, {Name: "R12"}, {Name: "R13"}, {Name: "R15"},
	{Name: "SP", Recorded: true, Fixed: true},
	{Name: "R14", Recorded: true},
}

const slots = 9
