package arm64

// The AAPCS64 frame record: a frame whose record (FP, then LR) is at its
// bottom, so that X29 points at it, as the platform ABI lays out C frames.
// FrameEnter keeps Go's layout instead (LR at 0(SP), FP below SP at
// -8(SP)), which the Go runtime's unwinder requires.

// validRecordFrame reports whether frame takes the record forms: 16-byte
// aligned, from 16 bytes to the 1 MiB frame bound.
func validRecordFrame(frame int) bool {
	return frame >= 16 && frame <= 1<<20 && frame%16 == 0
}

// smallRecordFrame reports whether the pre-indexed STP and post-indexed LDP
// reach frame; larger frames move SP in 4080-byte steps, as FrameEnter does.
func smallRecordFrame(frame int) bool { return frame <= 496 }

// FrameRecordEnterSize returns the encoded size of FrameRecordEnter(frame),
// or 0 if frame takes no record form.
func FrameRecordEnterSize(frame int) int {
	if !validRecordFrame(frame) {
		return 0
	}
	if smallRecordFrame(frame) {
		return 8
	}
	if frame > probeInterval {
		return 2*AdjustSize(frame) + 8
	}
	return AdjustSize(frame) + 8
}

// probeInterval is the largest distance between stack probes: one 4 KiB
// page, the smallest guard a thread stack has.
const probeInterval = 4096

// appendProbedSteps appends SUB Xd, Xn, #step for each 4080 bytes of
// frame, n being d after the first step (31 is SP), with STR XZR, [Xd]
// after each step but the last when frame is above 4096 bytes.
func appendProbedSteps(words []uint32, d, n uint32, frame int) []uint32 {
	for amount := frame; amount > 0; n = d {
		step := min(amount, 4080)
		words = append(words, 0xD1000000|uint32(step)<<10|n<<5|d)
		amount -= step
		if frame > probeInterval && amount > 0 {
			words = append(words, 0xF900001F|d<<5) // STR XZR, [Xd]
		}
	}
	return words
}

// FrameRecordLeaveSize returns the encoded size of FrameRecordLeave(frame),
// or 0 if frame takes no record form. TailCallRecord adds 4 bytes.
func FrameRecordLeaveSize(frame int) int {
	if !validRecordFrame(frame) {
		return 0
	}
	if smallRecordFrame(frame) {
		return 4
	}
	return AdjustSize(frame) + 4
}

// FrameRecordEnter opens a frame of frameBytes (16-byte aligned, 16 bytes to
// 1 MiB) with the AAPCS64 frame record at its bottom. Up to 496 bytes:
// STP X29, X30, [SP, #-frameBytes]! then MOV X29, SP, which stores the
// record as SP moves. Up to 4096 bytes: SUB SP, SP, #step for each 4080
// bytes, then STP X29, X30, [SP] and MOV X29, SP, so the record is never
// below SP, where a signal frame or a callee's frame could overwrite it.
// Above 4096 bytes, the frame is built in X17 and probed: SUB X17, SP,
// #4080, then SUB X17, X17, #step for each further 4080 bytes, with
// STR XZR, [X17] after each step but the last, then ADD SP, X17, #0, STP
// and MOV X29, SP. A frame larger than a guard page then touches the
// guard before anything below it, and SP moves once, within 4080 bytes of
// the last probe. FP is at 0(SP) and LR at 8(SP), the address of spill
// slot 0, which the caller leaves unused.
func (e *ByteAssembler) FrameRecordEnter(frameBytes int) {
	if !e.require(validRecordFrame(frameBytes)) {
		return
	}
	if frameBytes > probeInterval {
		e.words = appendProbedSteps(e.words, 17, 31, frameBytes)
		e.words = append(e.words,
			0x9100023F, // ADD SP, X17, #0
			0xA9007BFD, // STP X29, X30, [SP]
			0x910003FD, // MOV X29, SP
		)
		return
	}
	if !smallRecordFrame(frameBytes) {
		e.words = appendSPAdjust(e.words, frameBytes, true)
		e.words = append(e.words,
			0xA9007BFD, // STP X29, X30, [SP]
			0x910003FD, // MOV X29, SP
		)
		return
	}
	e.words = append(e.words,
		0xA9800000|(uint32(-frameBytes/8)&0x7f)<<15|30<<10|31<<5|29, // STP X29, X30, [SP, #-frameBytes]!
		0x910003FD, // MOV X29, SP
	)
}

// FrameRecordLeave closes such a frame: LDP X29, X30, [SP], #frameBytes, or
// above 496 bytes LDP X29, X30, [SP] then ADD SP, SP, #step for each 4080
// bytes.
func (e *ByteAssembler) FrameRecordLeave(frameBytes int) {
	if !e.require(validRecordFrame(frameBytes)) {
		return
	}
	if !smallRecordFrame(frameBytes) {
		e.words = append(e.words, 0xA9407BFD) // LDP X29, X30, [SP]
		e.words = appendSPAdjust(e.words, frameBytes, false)
		return
	}
	e.words = append(e.words, 0xA8C00000|uint32(frameBytes/8)<<15|30<<10|31<<5|29)
}

// TailCallRecord closes such a frame as FrameRecordLeave does, then
// jumps to the C call target: BR X16.
func (e *ByteAssembler) TailCallRecord(frameBytes int) {
	if !e.require(validRecordFrame(frameBytes)) {
		return
	}
	e.FrameRecordLeave(frameBytes)
	e.words = append(e.words, 0xD61F0200) // BR X16
}

func (e *TextAssembler) FrameRecordEnter(frameBytes int) {
	if !e.valid(func(enc *ByteAssembler) { enc.FrameRecordEnter(frameBytes) }) {
		return
	}
	if frameBytes > probeInterval {
		e.probedSteps("SP", frameBytes)
		e.line("mov SP, X17")
		e.line("stp X29, X30, [SP]")
		e.line("mov X29, SP")
		return
	}
	if !smallRecordFrame(frameBytes) {
		e.spSteps("sub", frameBytes)
		e.line("stp X29, X30, [SP]")
		e.line("mov X29, SP")
		return
	}
	e.line("stp X29, X30, [SP, #-%d]!", frameBytes)
	e.line("mov X29, SP")
}

func (e *TextAssembler) FrameRecordLeave(frameBytes int) {
	if !e.valid(func(enc *ByteAssembler) { enc.FrameRecordLeave(frameBytes) }) {
		return
	}
	e.leaveRecord(frameBytes)
}

func (e *TextAssembler) TailCallRecord(frameBytes int) {
	if !e.valid(func(enc *ByteAssembler) { enc.TailCallRecord(frameBytes) }) {
		return
	}
	e.leaveRecord(frameBytes)
	e.line("br X16")
}

func (e *TextAssembler) leaveRecord(frameBytes int) {
	if !smallRecordFrame(frameBytes) {
		e.line("ldp X29, X30, [SP]")
		e.spSteps("add", frameBytes)
		return
	}
	e.line("ldp X29, X30, [SP], #%d", frameBytes)
}

// probedSteps writes sub X17, from, #step for each 4080 bytes of frame,
// from being X17 after the first step, with the stack probes
// appendProbedSteps encodes.
func (e *TextAssembler) probedSteps(from string, frame int) {
	for amount := frame; amount > 0; from = "X17" {
		step := min(amount, 4080)
		e.line("sub X17, %s, #%d", from, step)
		amount -= step
		if frame > probeInterval && amount > 0 {
			e.line("str XZR, [X17]")
		}
	}
}

// spSteps writes op SP, SP, #step for each 4080 bytes of amount, as
// appendSPAdjust encodes them.
func (e *TextAssembler) spSteps(op string, amount int) {
	for amount > 0 {
		step := min(amount, 4080)
		e.line("%s SP, SP, #%d", op, step)
		amount -= step
	}
}
