package savedprobe

// The psABI preserves R22–R31 (fp and s0–s8) and F24–F31. R22 is g.
var Registers = [...]Register{
	{Name: "R23"}, {Name: "R24"}, {Name: "R25"}, {Name: "R26"}, {Name: "R27"},
	{Name: "R28"}, {Name: "R29"}, {Name: "R30"}, {Name: "R31"},
	{Name: "F24", Float: true}, {Name: "F25", Float: true}, {Name: "F26", Float: true}, {Name: "F27", Float: true},
	{Name: "F28", Float: true}, {Name: "F29", Float: true}, {Name: "F30", Float: true}, {Name: "F31", Float: true},
	{Name: "SP", Recorded: true, Fixed: true},
	{Name: "R22", Recorded: true},
}

const slots = 21
