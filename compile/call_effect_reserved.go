package compile

import (
	"fmt"

	"github.com/nyanjit/nyanjit/ir"
)

// reservedClobber is a register a call's effect may not clobber, and its
// role.
type reservedClobber struct {
	name, role string
}

// reservedClobbers are, per target, the registers a call's effect may not
// clobber, in any context: the stack pointer and the thread and global
// pointers, which no C function may change; g and the frame pointer, which
// Go code, the runtime's C-call gateway and unwinders rely on; and the
// registers lowering reserves (the workspace register, loong64's R29 and
// R30, ppc64le's R31), which no allocation bank saves.
var reservedClobbers = map[string][]reservedClobber{
	"amd64": {{"RSP", "the stack pointer"}, {"RBP", "the frame pointer"}, {"R14", "g"}},
	"386":   {{"ESP", "the stack pointer"}, {"EBP", "the workspace register"}},
	"arm64": {{"SP", "the stack pointer"}, {"X28", "g"}, {"X29", "the frame pointer"}},
	"riscv64": {{"X2", "the stack pointer"}, {"X3", "the global pointer"}, {"X4", "the thread pointer"},
		{"X8", "the frame pointer"}, {"X9", "the workspace register"}, {"X27", "g"}},
	"loong64": {{"R3", "the stack pointer"}, {"R2", "the thread pointer"}, {"R22", "the frame pointer and g"},
		{"R23", "the workspace register"}, {"R29", "a register lowering reserves"}, {"R30", "a register lowering reserves"}},
	"ppc64le": {{"R1", "the stack pointer"}, {"R13", "the thread pointer"}, {"R29", "the workspace register"},
		{"R30", "g"}, {"R31", "a register lowering reserves"}},
}

// checkCallEffectClobbers returns ErrInvalidFunction when call ins at
// value index clobbers, by its effect, a register of reservedClobbers.
func checkCallEffectClobbers(options compileOptions, index int, ins *ir.Instruction) error {
	if ins.Effect == nil || ins.Op != ir.OpCallC && ins.Op != ir.OpCallGo {
		return nil
	}
	architecture := targetArchitecture(options)
	for _, name := range ins.Effect.ClobberedRegisters {
		for _, r := range reservedClobbers[architecture] {
			if r.name == name {
				return fmt.Errorf("%s at value %d: its effect clobbers %s (%s on %s), which a call may not change: %w", ins.Op, index, name, r.role, architecture, ErrInvalidFunction)
			}
		}
	}
	return nil
}
