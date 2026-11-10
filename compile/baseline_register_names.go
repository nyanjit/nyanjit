package compile

// Shared names keep baseline report construction free of per-register strings.
// RISC-V uses X31 as an ordinary register. ARM never allocates number 31
// (SP/XZR), so its report path cannot read this shared table's X31 entry.
var baselineXNames = [32]string{
	"X0", "X1", "X2", "X3", "X4", "X5", "X6", "X7",
	"X8", "X9", "X10", "X11", "X12", "X13", "X14", "X15",
	"X16", "X17", "X18", "X19", "X20", "X21", "X22", "X23",
	"X24", "X25", "X26", "X27", "X28", "X29", "X30", "X31",
}
var baselineRNames = [32]string{
	"R0", "R1", "R2", "R3", "R4", "R5", "R6", "R7",
	"R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15",
	"R16", "R17", "R18", "R19", "R20", "R21", "R22", "R23",
	"R24", "R25", "R26", "R27", "R28", "R29", "R30", "R31",
}
var baselineFNames = [32]string{
	"F0", "F1", "F2", "F3", "F4", "F5", "F6", "F7",
	"F8", "F9", "F10", "F11", "F12", "F13", "F14", "F15",
	"F16", "F17", "F18", "F19", "F20", "F21", "F22", "F23",
	"F24", "F25", "F26", "F27", "F28", "F29", "F30", "F31",
}
var baselineVNames = [32]string{
	"V0", "V1", "V2", "V3", "V4", "V5", "V6", "V7",
	"V8", "V9", "V10", "V11", "V12", "V13", "V14", "V15",
	"V16", "V17", "V18", "V19", "V20", "V21", "V22", "V23",
	"V24", "V25", "V26", "V27", "V28", "V29", "V30", "V31",
}
