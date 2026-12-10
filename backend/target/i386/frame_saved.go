package i386

import (
	"math/bits"
	"strconv"
	"strings"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// Frames that save a set of the callee-saved registers. OpFrameEnter,
// OpFrameLeave and OpTailCall push and pop all four of EBX, ESI, EDI and
// EBP, the layout GoFrame describes to the Go runtime; the saved-set forms
// push only the registers a frame writes.

// savedOrder is the order a saved-set frame pushes its registers in, the
// order of OpFrameEnter's pushes.
var savedOrder = [4]backend.Register{3, 6, 7, 5}

// savedBits maps EBX, ESI, EDI and EBP to their bits in a saved mask, in
// savedOrder; other general registers map to 0.
var savedBits = [8]uint8{3: 1, 6: 2, 7: 4, 5: 8}

// savedPushes and savedPops hold the PUSH and POP bytes of each saved mask,
// from the low byte: PUSH in savedOrder, POP in the reverse order.
var savedPushes, savedPops = func() (push, pop [16]uint32) {
	for mask := range push {
		n := 0
		for k, r := range savedOrder {
			if mask&(1<<k) != 0 {
				push[mask] |= uint32(0x50|byte(r)) << (8 * n)
				pop[mask] = pop[mask]<<8 | uint32(0x58|byte(r))
				n++
			}
		}
	}
	return push, pop
}()

// appendSaved appends the n bytes of word (savedPushes or savedPops).
func appendSaved(code []byte, word uint32, n int) []byte {
	end := len(code) + n
	return append32(code, word)[:end]
}

// savedMask returns the registers of saved as bits of savedOrder, or false
// when saved holds a register other than EBX, ESI, EDI and EBP, or one twice.
func savedMask(saved *backend.RegisterSet) (uint8, bool) {
	if saved.Len() > len(savedOrder) {
		return 0, false
	}
	var regs [len(savedOrder)]backend.Register
	var mask uint8
	for _, r := range saved.AppendTo(regs[:0]) {
		if r >= backend.Register(len(savedBits)) {
			return 0, false
		}
		bit := savedBits[r]
		if bit == 0 || mask&bit != 0 {
			return 0, false
		}
		mask |= bit
	}
	return mask, true
}

// FrameBytesSaved is FrameBytesForCallArea for a frame that pushes only the
// registers in saved (EBX, ESI, EDI or EBP, each at most once): their words,
// the spill slots rounded up to 16 bytes, and with calls the call area and
// the padding that aligns ESP to 16 bytes before CALL. With all four it
// equals FrameBytesForCallArea. It returns 0 for an invalid set.
func FrameBytesSaved(slots int, hasCall bool, callArea int, saved backend.RegisterSet) int {
	mask, ok := savedMask(&saved)
	if !ok {
		return 0
	}
	n := bits.OnesCount8(mask)
	if hasCall {
		return ((4 + 4*n + slots*4 + callArea + 15) &^ 15) - 4
	}
	return 4*n + (slots*4+15)&^15
}

// savedProbes is the number of probes a saved-set frame stores below its
// pushes for an ESP adjustment of rest bytes: none up to 4096 bytes, then
// one per 4096 bytes, the last at the bottom.
func savedProbes(rest int) int {
	if rest <= probeInterval {
		return 0
	}
	return (rest + probeInterval - 1) / probeInterval
}

// savedProbeDepth is the depth below the pushes of the probe-th probe.
func savedProbeDepth(rest, probe int) int { return min((probe+1)*probeInterval, rest) }

// validSavedFrame reports whether frame holds the n pushes and is within the
// 1 MiB frame bound.
func validSavedFrame(frame, n int) bool { return frame >= 4*n && frame <= 1<<20 }

// FrameEnterSaved is FrameEnterArea for a frame that saves only the
// registers in saved, which must be EBX, ESI, EDI or EBP, each at most once.
// It pushes them in the order EBX, ESI, EDI, EBP, whatever the set's order,
// then, when frame-4·len is above 4096 bytes, probes the stack below the
// pushes as FrameEnterArea does, and subtracts frame-4·len from ESP, which it
// omits when that is 0. frame (at least 4·len, at most 1 MiB) includes the
// pushes; callArea sets the slot base as for FrameEnterArea.
func (e *ByteAssembler) FrameEnterSaved(frame, callArea int, saved backend.RegisterSet) {
	mask, ok := savedMask(&saved)
	e.frameEnterSaved(frame, callArea, mask, ok)
}

func (e *ByteAssembler) frameEnterSaved(frame, callArea int, mask uint8, ok bool) {
	n := bits.OnesCount8(mask)
	if !e.require(ok && validSavedFrame(frame, n) && callArea >= 0) {
		return
	}
	e.frame = frame
	e.callArea = callArea
	e.code = appendSaved(e.code, savedPushes[mask], n)
	rest := frame - 4*n
	for probe := range savedProbes(rest) {
		e.code = append32(append(e.code, 0x89, 0xA4, 0x24), uint32(-savedProbeDepth(rest, probe))) // MOV [ESP+disp32], ESP
	}
	if rest != 0 {
		e.code = appendImmediate(e.code, groupSub, 4, uint32(rest))
	}
}

// FrameLeaveSaved leaves a frame opened by FrameEnterSaved with the same
// frame and set: ADD ESP, frame-4·len (omitted when 0), then the pops in the
// reverse order.
func (e *ByteAssembler) FrameLeaveSaved(frame int, saved backend.RegisterSet) {
	mask, ok := savedMask(&saved)
	e.frameLeaveSaved(frame, mask, ok)
}

func (e *ByteAssembler) frameLeaveSaved(frame int, mask uint8, ok bool) {
	n := bits.OnesCount8(mask)
	if !e.require(ok && validSavedFrame(frame, n)) {
		return
	}
	if rest := frame - 4*n; rest != 0 {
		e.code = appendImmediate(e.code, groupAdd, 4, uint32(rest))
	}
	e.code = appendSaved(e.code, savedPops[mask], n)
}

// validTailCallSaved is validTailCall for a frame that pushes n registers:
// without a frame (Imm 0) nothing is saved and nothing copied.
func validTailCallSaved(i machine.Instruction, n int) bool {
	return validInstructionRegisters(i) && i.Disp <= 64 &&
		(i.Imm == 0 && i.Disp == 0 && n == 0 || i.Imm != 0 && validSavedFrame(int(i.Imm), n))
}

// TailCallSaved is TailCall for a frame opened by FrameEnterSaved: it copies
// the Disp argument words, leaves the frame of Imm bytes as FrameLeaveSaved
// does (Imm 0: no frame, saved must be empty) and jumps through EAX.
func (e *ByteAssembler) TailCallSaved(i machine.Instruction, saved backend.RegisterSet) error {
	mask, ok := savedMask(&saved)
	return e.tailCallSaved(i, mask, ok)
}

func (e *ByteAssembler) tailCallSaved(i machine.Instruction, mask uint8, ok bool) error {
	if !e.require(ok && validTailCallSaved(i, bits.OnesCount8(mask))) {
		return e.err
	}
	for k := 0; k < int(i.Disp); k++ {
		e.code = appendBase(e.code, 0x8b, 1, 4, uint64(4*k))
		e.code = appendBase(e.code, 0x89, 1, 4, i.Imm+4+uint64(4*k))
	}
	if i.Imm != 0 {
		e.frameLeaveSaved(int(i.Imm), mask, true)
	}
	e.code = append(e.code, 0xff, 0xe0) // jmp EAX
	return nil
}

// savedLine appends the pushes (or, with pop, the pops) of mask to line.
func savedLine(line []string, mask uint8, pop bool) []string {
	for j := range savedOrder {
		k, verb := j, "push "
		if pop {
			k, verb = len(savedOrder)-1-j, "pop "
		}
		if mask&(1<<k) != 0 {
			line = append(line, verb+name(savedOrder[k]))
		}
	}
	return line
}

func (e *TextAssembler) FrameEnterSaved(frame, callArea int, saved backend.RegisterSet) {
	mask, ok := savedMask(&saved)
	n := bits.OnesCount8(mask)
	if !e.require(ok && validSavedFrame(frame, n) && callArea >= 0) {
		return
	}
	rest := frame - 4*n
	line := savedLine(nil, mask, false)
	if probes := savedProbes(rest); probes != 0 {
		if len(line) != 0 {
			e.record("%s", strings.Join(line, "; "))
		}
		for probe := range probes {
			e.record("mov dword ptr [ESP - %d], ESP", savedProbeDepth(rest, probe))
		}
		line = line[:0]
	}
	if rest != 0 {
		line = append(line, "sub ESP, "+strconv.Itoa(rest))
	}
	if len(line) != 0 {
		e.record("%s", strings.Join(line, "; "))
	}
	e.ByteAssembler.frameEnterSaved(frame, callArea, mask, ok)
}

func (e *TextAssembler) FrameLeaveSaved(frame int, saved backend.RegisterSet) {
	mask, ok := savedMask(&saved)
	if !e.require(ok && validSavedFrame(frame, bits.OnesCount8(mask))) {
		return
	}
	e.recordLeaveSaved(frame, mask)
	e.ByteAssembler.frameLeaveSaved(frame, mask, ok)
}

// recordLeaveSaved records FrameLeaveSaved's line, if it has one.
func (e *TextAssembler) recordLeaveSaved(frame int, mask uint8) {
	var line []string
	if rest := frame - 4*bits.OnesCount8(mask); rest != 0 {
		line = append(line, "add ESP, "+strconv.Itoa(rest))
	}
	if line = savedLine(line, mask, true); len(line) != 0 {
		e.record("%s", strings.Join(line, "; "))
	}
}

func (e *TextAssembler) TailCallSaved(i machine.Instruction, saved backend.RegisterSet) error {
	mask, ok := savedMask(&saved)
	if !e.require(ok && validTailCallSaved(i, bits.OnesCount8(mask))) {
		return e.err
	}
	for k := 0; k < int(i.Disp); k++ {
		e.record("mov ECX, dword ptr [ESP + %d]; mov dword ptr [ESP + %d], ECX", 4*k, i.Imm+4+uint64(4*k))
	}
	if i.Imm != 0 {
		e.recordLeaveSaved(int(i.Imm), mask)
	}
	e.record("jmp EAX")
	return e.ByteAssembler.tailCallSaved(i, mask, ok)
}
