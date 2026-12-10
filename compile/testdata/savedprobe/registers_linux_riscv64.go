package savedprobe

// The psABI preserves s0–s11 (X8, X9, X18–X27) and fs0–fs11 (F8, F9,
// F18–F27). X27 is g.
var Registers = [...]Register{
	{Name: "X8"}, {Name: "X9"}, {Name: "X18"}, {Name: "X19"}, {Name: "X20"}, {Name: "X21"},
	{Name: "X22"}, {Name: "X23"}, {Name: "X24"}, {Name: "X25"}, {Name: "X26"},
	{Name: "F8", Float: true}, {Name: "F9", Float: true}, {Name: "F18", Float: true}, {Name: "F19", Float: true},
	{Name: "F20", Float: true}, {Name: "F21", Float: true}, {Name: "F22", Float: true}, {Name: "F23", Float: true},
	{Name: "F24", Float: true}, {Name: "F25", Float: true}, {Name: "F26", Float: true}, {Name: "F27", Float: true},
	{Name: "SP", Recorded: true, Fixed: true},
	{Name: "X27", Recorded: true},
	{Name: "X3", Recorded: true, Fixed: true},
	{Name: "X4", Recorded: true, Fixed: true},
}

const slots = 31
