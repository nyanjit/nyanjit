package compile

import "github.com/nyanjit/nyanjit/backend/abi"

// FrameTable describes, at every instruction boundary of a unit's code, how
// to find the caller: the canonical frame address (CFA), the stack pointer's
// value just before the call that entered the code, and where the return
// address and the callee-saved registers the code changes hold the caller's
// values, as ELF .eh_frame describes them. Offsets are bytes from the start
// of the code Template.Bytes and LinkAt return; linking never moves code.
// Registers are the DWARF register numbers of the target's psABI
// (docs/frame-tables.md lists them).
type FrameTable struct {
	// CodeBytes is the length of the instructions. The literal pool and
	// embedded tables follow them and are data.
	CodeBytes int
	// ReturnColumn is the register holding the return address at entry, the
	// CIE's return address column: 16 on amd64, 8 on 386, 30 on arm64, 1 on
	// riscv64 and loong64, 65 (LR) on ppc64le.
	ReturnColumn uint16
	// Rows cover the code in order: the first is at offset 0, and each
	// holds from its Offset to the next row's, the last to CodeBytes.
	// Consecutive rows differ.
	Rows []FrameRow
}

// FrameRow is the frame state over one range of a FrameTable's code.
type FrameRow struct {
	Offset int
	// Undefined marks code where the caller cannot be found, such as the
	// jump that ends a Resume after the stack pointer has moved to the resumed
	// stack. An unwinder must stop there (DW_CFA_undefined of the
	// ReturnColumn). The other fields are then zero.
	Undefined bool
	// The CFA is the value of CFARegister plus CFAOffset.
	CFARegister uint16
	CFAOffset   int
	// Saved lists, by increasing Register, the registers whose caller
	// values are in memory at CFA+Offset. A register not listed holds its
	// caller's value; until the ReturnColumn is listed it holds the return
	// address. On amd64 and 386 it is always listed.
	Saved []FrameSave
}

// FrameSave places a register's caller value at CFA+Offset.
type FrameSave struct {
	Register uint16
	Offset   int
}

// FrameTable returns the unit's frame table, exact at every instruction
// boundary, not only at calls. Each call returns a new copy. It returns
// ErrUnsupported for a ContextGoManaged unit, whose frames the Go runtime
// unwinds with the table Bind registers, and for a unit without a platform
// stack (abi.StackNoUse) that keeps callee-saved registers in its
// workspace, which no CFA offset locates; ErrInvalidFunction for a nil Unit.
func (u *Unit) FrameTable() (FrameTable, error) {
	if u == nil {
		return FrameTable{}, ErrInvalidFunction
	}
	if u.boundary == boundaryManaged {
		return FrameTable{}, ErrUnsupported
	}
	arch := targetArchitecture(u.options)
	if u.baseline != nil {
		arch = u.baseline.architecture
	}
	if arch == "ebpf" {
		return FrameTable{}, unsupportedf("a frame table on ebpf, whose frames are the VM's")
	}
	if arch == "wasm" {
		return FrameTable{}, unsupportedf("a frame table on wasm, whose frames are the engine's")
	}
	if u.options.Stack != abi.StackPlatform && arch == "386" {
		// Without a frame, 386 code borrows EBX, ESI and EDI around
		// shifts and divisions, keeping their values in the workspace.
		return FrameTable{}, unsupportedf("a frame table for a 386 function without a platform stack, which keeps callee-saved registers in its workspace")
	}
	if u.baseline != nil {
		return u.baseline.frameTable()
	}
	if u.optimizedUnit == nil {
		return FrameTable{}, ErrInvalidFunction
	}
	return u.ssaFrameTable()
}
