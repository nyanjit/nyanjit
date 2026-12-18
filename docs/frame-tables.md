# Frame tables

`(*compile.Unit).FrameTable()` describes how to find the caller at every instruction boundary of a unit's code, in the terms of DWARF call frame information (CFI): the canonical frame address (CFA), the stack pointer's value just before the call that entered the code, and where the return address and the callee-saved registers the code changes hold their caller's values. A front end that writes ELF objects or executables, such as an AOT compiler, turns the table into `.eh_frame` CIE and FDE records, so that `backtrace()`, `_Unwind_Backtrace`, C++ exceptions, gdb and `perf --call-graph=dwarf` unwind through generated code.

## The table

```go
type FrameTable struct {
	CodeBytes    int        // the instructions; the literal pool and tables after them are data
	ReturnColumn uint16     // the CIE's return address column
	Rows         []FrameRow // in order; the first at 0, each until the next
}

type FrameRow struct {
	Offset      int
	Undefined   bool        // the caller cannot be found: DW_CFA_undefined of ReturnColumn
	CFARegister uint16      // the CFA is CFARegister + CFAOffset
	CFAOffset   int
	Saved       []FrameSave // by increasing Register: the caller's value at CFA+Offset
}

type FrameSave struct {
	Register uint16
	Offset   int
}
```

- **Full states.** Every row is a complete state, not a change, and consecutive rows differ. A register not in `Saved` holds its caller's value; until the return column is listed, the register that holds the return address at entry still holds it. On amd64 and 386 the return address is in memory from the entry on, so it is always listed (at CFA-8 and CFA-4).
- **Every boundary.** Rows are exact at every instruction boundary, not only at call sites, so they serve signal-handler backtraces and sampling profilers as well as synchronous unwinding.
- **Offsets.** Offsets are bytes from the start of the code `Template.Bytes` and `LinkAt` return. Linking patches relocation fields only, so the offsets are final once `Lower` returns. Hardening's randomized entry (`Func.Harden`) places the whole body at `Bind`; offsets within it do not change.
- **Registers.** Registers are the DWARF numbers of each target's psABI:

| target | CFA register | return column | callee-saved registers the table can list |
|---|---|---|---|
| amd64 | 7 (RSP), CFA = RSP+8 at entry | 16 (RIP), at CFA-8 | RBX 3, RBP 6, R12-R15 12-15 |
| 386 | 4 (ESP), CFA = ESP+4 at entry | 8 (EIP), at CFA-4 | EBX 3, EBP 5, ESI 6, EDI 7 |
| arm64 | 31 (SP) | 30 (X30) | X19-X29 19-29, D8-D15 72-79 |
| riscv64 | 2 (SP) | 1 (RA) | S0/S1 8, 9; S2-S11 18-27; FS0/FS1 40, 41; FS2-FS11 50-59 |
| loong64 | 3 (SP) | 1 (RA) | FP 22, S0-S8 23-31, FS0-FS7 56-63 |
| ppc64le | 1 (R1) | 65 (LR) | R14-R31 14-31, F14-F31 46-63, V20-V31 97-108, CR2-CR4 70-72 |

## Coverage

- **Both tiers, both pipelines.** Units of the baseline engine (both tiers) and of the SSA pipeline (TierOptimized vector programs, programs the engine refuses, and TierOptimized Streams) on all six targets, and Streams through `Stream.Unit` at either tier.
- **Frame shapes.** Small and large frames, with the stack probes of frames above 4096 bytes; the arm64 AAPCS64 frame record of C frames, including the form built in X17; Go's layout of Go-ABI frames; ppc64le ELFv2 frames, with LR in the caller's frame and the saves of a checkpointing function; the riscv64 and loong64 RA saves, and loong64's leaf frames that keep RA in R1; the 386 pushes.
- **Control flow.** Every epilogue (early returns, inlined epilogues, tail calls), the stubs and slow paths after the epilogue, checkpoints and `Resume`, and the write-barrier slow path.
- **Errors.** `FrameTable` returns `ErrUnsupported` for a `ContextGoManaged` unit, whose frames the Go runtime unwinds with the table `Bind` registers, and for a unit without a platform stack (`abi.StackNoUse`) that keeps callee-saved registers in its workspace, which no CFA offset can locate: on 386 every such unit, whose shifts and divisions borrow EBX, ESI and EDI. A nil Unit returns `ErrInvalidFunction`. `Emitter.Emit` returns bytes, not a Unit, and has no table.

## The rows at the tricky spots

- **Prologues.** A row follows each instruction that moves SP. Stack probes store below SP without moving it, so the CFA rule changes only at the one SP move that follows them: on amd64 and 386 the `SUB` after the probes, on riscv64 and loong64 the `ADDI` from the probe register, on ppc64le the `STDU` or `STDUX`. On arm64 a frame record of up to 496 bytes is one `STP` with writeback (CFA, FP and LR in one row); up to 4096 bytes SP moves in `SUB` steps, a row each, and FP and LR are listed after the `STP`; above 4096 bytes the frame is built and probed in X17, the row changes at `MOV SP, X17`, and FP and LR are listed after the `STP`. The 386 frame pushes the callee-saved registers it saves first, a row each: those of EBX, ESI, EDI and EBP the function writes (all four in code with the Go ABI or Go calls), with no `SUB` when the pushes are the whole frame. On amd64 each callee-saved store adds its save at the byte offset immediately after the store, so an unwinder can distinguish every partial prologue. Other targets list the stores after the frame opens together in one row after the last store.
- **Epilogues.** A save stays listed through its reload, since slot and register agree, and is dropped when SP rises past its slot. On ppc64le LR's save is in the caller's frame and stays listed until the return. After a return or a tail call's jump, the next row restates the body's state: code after an inlined epilogue, the stubs and the slow paths run with the frame open.
- **386 `OpLocalAddress`.** `CALL` to the next instruction pushes, and `POP` takes the address back: one row with the CFA four bytes further from ESP, one row back.
- **`Resume`.** From the instruction that loses the caller (the move of SP to the resumed stack, or an earlier zeroing of a frame pointer or link register the frame did not save) through the jump, the row is `Undefined`; the trap after the jump runs with the frame intact. A `Checkpoint`'s landing runs with SP as it was at the checkpoint, so it needs no row of its own; on arm64 it sets X29 to SP again, the value the frame record gave it.
- **Direct arm64 tail branches.** The caller's stack and saved registers are restored before the branch. Its symbol index has no effect on the CFA. At the branch the CFA is SP+0 and no registers remain saved in memory.
- **ppc64le.** A checkpointing function with calls saves CR2-CR4 in one CR word and V20-V31 in its frame; the table lists CR2, CR3 and CR4 at that word, as GCC and Clang do, and the vector registers at their quadwords. VRSAVE, which it saves too, is not described, as neither compiler describes it. R2 (the TOC pointer) is not described either: a caller restores it from the ELFv2 TOC slot after each call, which unwinders know. ppc64le forms code addresses with `BCL`, which writes LR: the baseline engine's address of the table embedded in `ContextExternal` code (inline sine and cosine) and its jump tables, and the SSA pipeline's literal loads, literal addresses and jump tables. In a function without a frame, which has not saved LR, LR waits in R11, R12 or R0 for the two to four instructions from the `BCL` to the `MTLR` that restores it; a `FrameSave` cannot place a register in another register, so those rows are `Undefined`.
- **arm64 Go-ABI frames.** Go's layout saves FP below SP, and the table says so (FP at CFA-frame-8); such frames are for Go's own unwinder, and a native callee may overwrite that word.

## Building `.eh_frame`

One CIE per target and one FDE per unit, covering `[0, CodeBytes)`:

- **CIE:** version 1, augmentation `"zR"`, code alignment factor 1, data alignment factor -8 (-4 on 386), the return column above, and FDE pointers encoded `DW_EH_PE_pcrel | DW_EH_PE_sdata4`. Its initial instructions state `Rows[0]`: `DW_CFA_def_cfa` (CFA register, offset), and on amd64 and 386 `DW_CFA_offset` of the return column at CFA-8 or CFA-4.
- **FDE:** `pc_begin` is the unit's address (a PC-relative relocation in an object file), `pc_range` is `CodeBytes`. For each row after the first, `DW_CFA_advance_loc` to its offset, then the differences from the previous row: `DW_CFA_def_cfa_offset` (or `def_cfa`) when the CFA changed, `DW_CFA_offset_extended_sf` for a save added or moved, `DW_CFA_restore_extended` for a save removed.
- **Undefined rows:** emit `DW_CFA_undefined` of the return column, and restate the next row's whole state after it: its CFA, every save, and `DW_CFA_restore_extended` of the return column when it is not saved there.
- **Several units per function.** When a front end splits one source function into several units, each unit gets its own FDE.

Writing an FDE this way is what `compile/frame_table_libgcc_linux_test.go` does (with `NYANJIT_FRAME_LIBGCC=1`); it checks the result with libgcc's `_Unwind_Backtrace` and glibc's `backtrace()` on all six targets. Of the two, only `_Unwind_Backtrace` reads the tables everywhere: glibc's `backtrace()` walks the back chain on ppc64le, and on 386 falls back to the EBP chain where libgcc stops.

## What is not described

The literal pool and embedded tables after `CodeBytes` are data. The table does not describe the frames of Go-managed units, nor code outside the unit, such as a front end's own adapters, which describe themselves. VRSAVE on ppc64le and the floating-point control state are not restored by unwinding.
