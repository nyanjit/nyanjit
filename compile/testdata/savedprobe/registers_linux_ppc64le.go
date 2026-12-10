package savedprobe

// ELFv2 preserves R14–R31 and F14–F31 and keeps the TOC pointer R2 and
// thread pointer R13. R30 is g.
var Registers = [...]Register{
	{Name: "R14"}, {Name: "R15"}, {Name: "R16"}, {Name: "R17"}, {Name: "R18"}, {Name: "R19"},
	{Name: "R20"}, {Name: "R21"}, {Name: "R22"}, {Name: "R23"}, {Name: "R24"}, {Name: "R25"},
	{Name: "R26"}, {Name: "R27"}, {Name: "R28"}, {Name: "R29"}, {Name: "R31"},
	{Name: "F14", Float: true}, {Name: "F15", Float: true}, {Name: "F16", Float: true}, {Name: "F17", Float: true},
	{Name: "F18", Float: true}, {Name: "F19", Float: true}, {Name: "F20", Float: true}, {Name: "F21", Float: true},
	{Name: "F22", Float: true}, {Name: "F23", Float: true}, {Name: "F24", Float: true}, {Name: "F25", Float: true},
	{Name: "F26", Float: true}, {Name: "F27", Float: true}, {Name: "F28", Float: true}, {Name: "F29", Float: true},
	{Name: "F30", Float: true}, {Name: "F31", Float: true},
	{Name: "SP", Recorded: true, Fixed: true},
	{Name: "R2", Recorded: true, Fixed: true},
	{Name: "R13", Recorded: true, Fixed: true},
	{Name: "R30", Recorded: true},
}

const slots = 43
