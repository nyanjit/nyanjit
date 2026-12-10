package savedprobe

// cdecl preserves EBX, ESI, EDI and EBP.
var Registers = [...]Register{
	{Name: "EBX"}, {Name: "ESI"}, {Name: "EDI"}, {Name: "EBP"},
	{Name: "SP", Recorded: true, Fixed: true},
	{Name: "g", Recorded: true, Fixed: true},
}

const slots = 8
