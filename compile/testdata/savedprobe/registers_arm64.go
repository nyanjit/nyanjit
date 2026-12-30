//go:build linux || darwin

package savedprobe

// AAPCS64 preserves X19–X29 and the low halves of V8–V15. X28 is g.
var Registers = [...]Register{
	{Name: "X19"}, {Name: "X20"}, {Name: "X21"}, {Name: "X22"}, {Name: "X23"},
	{Name: "X24"}, {Name: "X25"}, {Name: "X26"}, {Name: "X27"}, {Name: "X29"},
	{Name: "V8", Float: true}, {Name: "V9", Float: true}, {Name: "V10", Float: true}, {Name: "V11", Float: true},
	{Name: "V12", Float: true}, {Name: "V13", Float: true}, {Name: "V14", Float: true}, {Name: "V15", Float: true},
	{Name: "SP", Recorded: true, Fixed: true},
	{Name: "X28", Recorded: true},
}

const slots = 22
